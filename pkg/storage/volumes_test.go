package storage

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/tsic404/kosd/api/v1beta1"
	"github.com/tsic404/kosd/pkg/controlplane"
	volumeapi "github.com/tsic404/kosd/pkg/volume"
)

// TestVolumes__PolicyAndSnapshotFactsAreProjected requires the volume item to
// carry the phase, health, policies, provider, reclaim policy and snapshot
// facts the design makes readable, with the read-only reasons that keep them
// out of this page's write path (STORAGE-AC-1, STORAGE-C-82).
func TestVolumes__PolicyAndSnapshotFactsAreProjected(t *testing.T) {
	cluster := newCluster(t)
	storedIn(t, cluster, "data", kernelResource(t, "Volume"), storedVolume("data", "local-data",
		map[string]any{
			"owner": "owner", "mobility": "cluster-movable", "capacity": "1Gi",
			"storageClass": "local", "purgeToken": "local-data",
		},
		map[string]any{
			"phase": "Bound", "health": map[string]any{"state": "Healthy"},
			"boundClaim": "local-data", "storageClass": "local",
			"provider":      map[string]any{"name": "local-path", "version": "1.0.0"},
			"reclaimPolicy": "Retain",
			"capabilities":  []any{map[string]any{"name": "storage.volume", "version": "v1"}},
		}))
	storedIn(t, cluster, "data", nativeResources["PersistentVolumeClaim"], storedClaim("data", "local-data", "pv-local"))
	stored(t, cluster, nativeResources["PersistentVolume"], storedPersistentVolume("pv-local", "local"))

	view := volumesOf(t, readingsAt(cluster))
	if len(view.Volumes) != 1 {
		t.Fatalf("volumes = %+v, want the one stored volume", view.Volumes)
	}
	volume := volumeNamed(t, view, "local-data")
	if volume.Phase != "Bound" || volume.Health != "Healthy" {
		t.Fatalf("phase/health = %q/%q, want Bound/Healthy", volume.Phase, volume.Health)
	}
	if volume.Capacity != "1Gi" || volume.BoundClaim != "local-data" {
		t.Fatalf("capacity/claim = %q/%q, want 1Gi/local-data", volume.Capacity, volume.BoundClaim)
	}
	if volume.DesiredStorageClass != "local" || volume.ActualStorageClass != "local" {
		t.Fatalf("policies = %q/%q, want the desired and the resolved local policy",
			volume.DesiredStorageClass, volume.ActualStorageClass)
	}
	if volume.Provider == nil || volume.Provider.Name != "local-path" || volume.Provider.Version != "1.0.0" {
		t.Fatalf("provider = %+v, want the recorded backend", volume.Provider)
	}
	if volume.ReclaimPolicy != "Retain" {
		t.Fatalf("reclaim policy = %q, want Retain", volume.ReclaimPolicy)
	}
	if len(volume.Snapshot.Capabilities) != 1 || volume.Snapshot.Capabilities[0].Name != "storage.volume" {
		t.Fatalf("snapshot capabilities = %+v, want the recorded set", volume.Snapshot.Capabilities)
	}
	if volume.Snapshot.Consistency != "" || volume.Snapshot.Reason == "" {
		t.Fatalf("snapshot consistency = %+v, want a stated reason instead of a made-up level", volume.Snapshot)
	}
	if len(volume.ReadOnly) == 0 {
		t.Fatal("the volume carries no read-only reasons")
	}
	if len(view.ReadOnly) != 4 {
		t.Fatalf("item read-only reasons = %+v, want phase, health, snapshot and migration", view.ReadOnly)
	}
}

// TestVolumes__SharedVolumeDowngradesSnapshotConsistency requires a shared
// read-write volume to show crash consistency even when its record claims
// otherwise (STORAGE-C-82, KOSD-C-38).
func TestVolumes__SharedVolumeDowngradesSnapshotConsistency(t *testing.T) {
	cluster := newCluster(t)
	storedIn(t, cluster, "data", kernelResource(t, "Volume"), storedVolume("data", "shared-media",
		map[string]any{"mobility": "shared-rwx", "storageClass": "network"},
		map[string]any{"phase": "Bound", "snapshotConsistency": "application-consistent"}))
	storedIn(t, cluster, "data", nativeResources["PersistentVolumeClaim"], storedClaim("data", "shared-media", "pv-shared"))
	stored(t, cluster, nativeResources["PersistentVolume"], storedPersistentVolume("pv-shared", "shared"))

	volume := volumeNamed(t, volumesOf(t, readingsAt(cluster)), "shared-media")
	if volume.Snapshot.Consistency != volumeapi.SnapshotConsistencyCrash {
		t.Fatalf("consistency = %q, want the shared volume downgraded to %q",
			volume.Snapshot.Consistency, volumeapi.SnapshotConsistencyCrash)
	}
}

// TestVolumes__RecordedSnapshotConsistencyIsShown requires a non-shared volume
// to show the consistency its record names (STORAGE-C-82).
func TestVolumes__RecordedSnapshotConsistencyIsShown(t *testing.T) {
	cluster := newCluster(t)
	storedIn(t, cluster, "data", kernelResource(t, "Volume"), storedVolume("data", "movable",
		map[string]any{"mobility": "cluster-movable", "storageClass": "network"},
		map[string]any{"phase": "Bound", "snapshotConsistency": "quiesced-consistent"}))
	storedIn(t, cluster, "data", nativeResources["PersistentVolumeClaim"], storedClaim("data", "movable", "pv-movable"))
	stored(t, cluster, nativeResources["PersistentVolume"], storedPersistentVolume("pv-movable", "local"))

	volume := volumeNamed(t, volumesOf(t, readingsAt(cluster)), "movable")
	if volume.Snapshot.Consistency != "quiesced-consistent" {
		t.Fatalf("consistency = %q, want the recorded level", volume.Snapshot.Consistency)
	}
}

// TestVolumes__UnobservedHealthReadsUnknown requires a volume with no health
// record to read Unknown rather than an empty value (KOSD-C-08).
func TestVolumes__UnobservedHealthReadsUnknown(t *testing.T) {
	cluster := newCluster(t)
	storedIn(t, cluster, "data", kernelResource(t, "Volume"), storedVolume("data", "bare",
		map[string]any{"mobility": "node-local"}, nil))

	volume := volumeNamed(t, volumesOf(t, readingsAt(cluster)), "bare")
	if volume.Health != "Unknown" {
		t.Fatalf("health = %q, want Unknown for an unobserved volume", volume.Health)
	}
	if volume.Provider != nil {
		t.Fatalf("provider = %+v, want none without a recorded backend", volume.Provider)
	}
}

// TestActualPolicy__ReadsTheClaimAndItsPersistentVolume requires the resolved
// policy to come from the persistent volume the bound claim names, which is
// where the volume controller leaves it before a migration (STORAGE-C-81,
// KOSD-C-40).
func TestActualPolicy__ReadsTheClaimAndItsPersistentVolume(t *testing.T) {
	cluster := newCluster(t)
	storedIn(t, cluster, "data", nativeResources["PersistentVolumeClaim"], storedClaim("data", "data-target", "pv-new"))
	stored(t, cluster, nativeResources["PersistentVolume"], storedPersistentVolume("pv-new", "network"))

	policy, failure := (&Readings{Dynamic: cluster, Now: func() time.Time { return clock }}).actualPolicy(
		t.Context(),
		*volumeAt("data", "data", "data-target", "local"),
	)
	if failure != nil {
		t.Fatalf("read the resolved policy: %s", failure.Message)
	}
	if policy != "network" {
		t.Fatalf("resolved policy = %q, want the policy the persistent volume declares", policy)
	}
}

// TestActualPolicy__FallsBackToTheRecordedClassWhenTheBindingIsIncomplete
// requires every incomplete binding to fall back to the class the volume
// records instead of reporting an empty policy (STORAGE-C-81).
func TestActualPolicy__FallsBackToTheRecordedClassWhenTheBindingIsIncomplete(t *testing.T) {
	for _, test := range []struct {
		name   string
		volume *v1beta1.Volume
		claims []map[string]any
		vols   []map[string]any
		want   string
	}{
		{name: "no claim", volume: volumeAt("data", "data", "data", "local"), want: "local"},
		{
			name: "claim without a persistent volume", volume: volumeAt("data", "data", "data", "local"),
			claims: []map[string]any{storedClaim("data", "data", "")}, want: "local",
		},
		{
			name: "persistent volume absent", volume: volumeAt("data", "data", "data", "local"),
			claims: []map[string]any{storedClaim("data", "data", "pv-missing")}, want: "local",
		},
		{
			name: "persistent volume without a class", volume: volumeAt("data", "data", "data", "local"),
			claims: []map[string]any{storedClaim("data", "data", "pv-bare")},
			vols:   []map[string]any{storedPersistentVolume("pv-bare", "")}, want: "local",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			cluster := newCluster(t)
			for _, claim := range test.claims {
				storedIn(t, cluster, "data", nativeResources["PersistentVolumeClaim"], claim)
			}
			for _, persistentVolume := range test.vols {
				stored(t, cluster, nativeResources["PersistentVolume"], persistentVolume)
			}
			policy, failure := readingsAt(cluster).actualPolicy(t.Context(), *test.volume)
			if failure != nil {
				t.Fatalf("read the resolved policy: %s", failure.Message)
			}
			if policy != test.want {
				t.Fatalf("resolved policy = %q, want the recorded %q", policy, test.want)
			}
		})
	}
}

// TestVolumes__UnreadableBindingFailsTheItem requires a refused claim or
// persistent volume read to fail the item instead of showing a guessed policy
// (KOSD-C-64).
func TestVolumes__UnreadableBindingFailsTheItem(t *testing.T) {
	for _, resource := range []string{"persistentvolumeclaims", "persistentvolumes"} {
		t.Run(resource, func(t *testing.T) {
			cluster := newCluster(t)
			storedIn(t, cluster, "data", kernelResource(t, "Volume"), storedVolume("data", "data",
				map[string]any{"mobility": "cluster-movable", "storageClass": "local"},
				map[string]any{"phase": "Bound", "boundClaim": "data"}))
			storedIn(t, cluster, "data", nativeResources["PersistentVolumeClaim"], storedClaim("data", "data", "pv-data"))
			stored(t, cluster, nativeResources["PersistentVolume"], storedPersistentVolume("pv-data", "local"))
			failReads(cluster, "get", resource)

			failure := failureOf(t, readingsAt(cluster), owner, ItemVolumes)
			if failure.Code != controlplane.CodeClusterUnavailable {
				t.Fatalf("failure code = %q, want %q", failure.Code, controlplane.CodeClusterUnavailable)
			}
		})
	}
}

// TestVolumes__SucceededAttemptIsHiddenAndTheRunningOneCarriesItsStage requires
// the volume projection to show a running attempt with the six-stage order and
// its rollback point, and to drop an attempt that already succeeded
// (STORAGE-C-81, KOSD-C-40).
func TestVolumes__SucceededAttemptIsHiddenAndTheRunningOneCarriesItsStage(t *testing.T) {
	cluster := newCluster(t)
	for _, name := range []string{"done", "running"} {
		storedIn(t, cluster, "data", kernelResource(t, "Volume"), storedVolume("data", name,
			map[string]any{"mobility": "cluster-movable", "storageClass": "network"},
			map[string]any{"phase": "Bound", "boundClaim": name}))
		storedIn(t, cluster, "data", nativeResources["PersistentVolumeClaim"], storedClaim("data", name, "pv-"+name))
		stored(t, cluster, nativeResources["PersistentVolume"], storedPersistentVolume("pv-"+name, "local"))
	}
	storedIn(t, cluster, "data", kernelResource(t, "VolumeMigration"),
		storedMigration("data", "done", "done", "network", "Succeeded", clock.Add(-time.Hour), nil))
	storedIn(t, cluster, "data", kernelResource(t, "VolumeMigration"),
		storedMigration("data", "running", "running", "network", "Copy", clock.Add(-time.Minute), map[string]any{
			"rollbackPoint":   "Copy",
			"windowStartedAt": clock.Add(-time.Minute).Format(time.RFC3339),
		}))

	view := volumesOf(t, readingsAt(cluster))
	if done := volumeNamed(t, view, "done"); done.Migration != nil {
		t.Fatalf("succeeded attempt = %+v, want none shown", done.Migration)
	}
	running := volumeNamed(t, view, "running").Migration
	if running == nil {
		t.Fatal("the running attempt is not shown")
	}
	if running.Phase != "Copy" || running.CurrentStage != "Copy" || running.RollbackPoint != "Copy" {
		t.Fatalf("attempt = %+v, want the Copy stage, its current stage and rollback point", running)
	}
	requireStageOrder(t, running.Stages)
	if running.Window.Duration != "30m" || running.Window.StartedAt == "" {
		t.Fatalf("window = %+v, want the allowed 30m and its start", running.Window)
	}
	if running.Failure != nil || running.Rollback != nil {
		t.Fatalf("attempt = %+v, want no failure or rollback while it runs", running)
	}
}

// TestVolumes__FailedAttemptShowsItsStageReasonAndRollback requires the same
// bound volume to stay readable before and after a rolled back attempt: the
// policies, the restored claim, the fixed stage order, the failed stage with
// its stored reason, the requested window and the cleared rollback point
// (STORAGE-AC-79, STORAGE-AC-80, STORAGE-C-81).
func TestVolumes__FailedAttemptShowsItsStageReasonAndRollback(t *testing.T) {
	cluster := newCluster(t)
	storedIn(t, cluster, "data", kernelResource(t, "Volume"), storedVolume("data", "data",
		map[string]any{"mobility": "cluster-movable", "storageClass": "network"},
		map[string]any{"phase": "Bound", "boundClaim": "data"}))
	storedIn(t, cluster, "data", nativeResources["PersistentVolumeClaim"], storedClaim("data", "data", "pv-data"))
	stored(t, cluster, nativeResources["PersistentVolume"], storedPersistentVolume("pv-data", "local"))

	// Before the attempt: the volume is bound behind its desired policy, and
	// the migration entry offers it with the downtime window the user supplies.
	readings := readingsAt(cluster)
	before := volumeNamed(t, volumesOf(t, readings), "data")
	if before.Phase != "Bound" || before.BoundClaim != "data" ||
		before.DesiredStorageClass != "network" || before.ActualStorageClass != "local" {
		t.Fatalf("volume before the attempt = %+v, want Bound behind its desired policy", before)
	}
	if before.Migration != nil {
		t.Fatalf("before the attempt = %+v, want no migration yet", before.Migration)
	}
	targets := valueOf(t, readings, owner, ItemMigration).([]migrationTargetView)
	if len(targets) != 1 || targets[0].Name != "data" ||
		targets[0].TargetStorageClass != "network" || targets[0].ActualStorageClass != "local" ||
		!targets[0].Window.IsRequired {
		t.Fatalf("migration targets = %+v, want the volume with its target policy and window", targets)
	}

	storedIn(t, cluster, "data", kernelResource(t, "VolumeMigration"),
		storedMigration("data", "data", "data", "network", "Failed", clock.Add(-time.Minute), map[string]any{
			"failure": map[string]any{"phase": "Cutover", "message": "target never bound"},
		}))

	// After the automatic rollback: the page serves the same volume with the
	// policies and the claim it started from, and the attempt keeps the failed
	// stage, its reason, the window and the restored source claim.
	after := volumeNamed(t, volumesOf(t, readings), "data")
	if after.Phase != "Bound" || after.BoundClaim != "data" ||
		after.DesiredStorageClass != "network" || after.ActualStorageClass != "local" {
		t.Fatalf("volume after the attempt = %+v, want the same bound volume behind its desired policy", after)
	}
	attempt := after.Migration
	if attempt == nil {
		t.Fatal("the failed attempt is not shown")
	}
	if attempt.Volume != "data" || attempt.TargetStorageClass != "network" || attempt.Phase != "Failed" {
		t.Fatalf("attempt = %+v, want the same volume's failed attempt at the network policy", attempt)
	}
	if attempt.Window.Duration != "30m" {
		t.Fatalf("window = %+v, want the requested 30m readable after the failure", attempt.Window)
	}
	if attempt.CurrentStage != "" {
		t.Fatalf("current stage = %q, want none on a failed attempt", attempt.CurrentStage)
	}
	requireStageOrder(t, attempt.Stages)
	if attempt.Failure == nil || attempt.Failure.Stage != "Cutover" || attempt.Failure.Reason != "target never bound" {
		t.Fatalf("failure = %+v, want the failed stage and its stored reason", attempt.Failure)
	}
	if attempt.Rollback == nil || attempt.Rollback.Outcome != RollbackRolledBack || attempt.Rollback.RestoredClaim != "data" {
		t.Fatalf("rollback = %+v, want the source claim restored", attempt.Rollback)
	}
	if attempt.RollbackPoint != "" {
		t.Fatalf("rollback point = %q, want it cleared after the rollback", attempt.RollbackPoint)
	}
}

// TestVolumes__NewestAttemptWinsAcrossAttempts requires the newest attempt of
// one volume to be shown, ordered by creation time and then by name
// (STORAGE-C-81).
func TestVolumes__NewestAttemptWinsAcrossAttempts(t *testing.T) {
	for _, test := range []struct {
		name     string
		first    map[string]any
		firstAt  time.Time
		firstNam string
		second   map[string]any
		secondAt time.Time
		secondNa string
		want     string
	}{
		{
			name: "newer creation time wins", want: "Verify",
			first:   map[string]any{"failure": map[string]any{"phase": "Copy", "message": "copy refused"}},
			firstAt: clock.Add(-time.Hour), firstNam: "attempt-z",
			second:   map[string]any{"failure": map[string]any{"phase": "Verify", "message": "extra file"}},
			secondAt: clock.Add(-time.Minute), secondNa: "attempt-a",
		},
		{
			name: "name breaks a creation tie", want: "Copy",
			first:   map[string]any{"failure": map[string]any{"phase": "Verify", "message": "extra file"}},
			firstAt: clock.Add(-time.Minute), firstNam: "attempt-b",
			second:   map[string]any{"failure": map[string]any{"phase": "Copy", "message": "copy refused"}},
			secondAt: clock.Add(-time.Minute), secondNa: "attempt-a",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			cluster := newCluster(t)
			storedIn(t, cluster, "data", kernelResource(t, "Volume"), storedVolume("data", "data",
				map[string]any{"mobility": "cluster-movable", "storageClass": "network"},
				map[string]any{"phase": "Bound", "boundClaim": "data"}))
			storedIn(t, cluster, "data", nativeResources["PersistentVolumeClaim"], storedClaim("data", "data", "pv-data"))
			stored(t, cluster, nativeResources["PersistentVolume"], storedPersistentVolume("pv-data", "local"))
			storedIn(t, cluster, "data", kernelResource(t, "VolumeMigration"),
				storedMigration("data", test.firstNam, "data", "network", "Failed", test.firstAt, test.first))
			storedIn(t, cluster, "data", kernelResource(t, "VolumeMigration"),
				storedMigration("data", test.secondNa, "data", "network", "Failed", test.secondAt, test.second))

			attempt := volumeNamed(t, volumesOf(t, readingsAt(cluster)), "data").Migration
			if attempt == nil || attempt.Failure == nil {
				t.Fatalf("attempt = %+v, want the newest failed attempt", attempt)
			}
			if attempt.Failure.Stage != test.want {
				t.Fatalf("failure stage = %q, want %q", attempt.Failure.Stage, test.want)
			}
		})
	}
}

// TestDeletionTargets__FollowTheRoleAndTheVolumeOwner requires the deletion
// entry to offer every volume to the Owner, only its own to a Member, and none
// to a Guest (STORAGE-AC-1, KOSD-C-59).
func TestDeletionTargets__FollowTheRoleAndTheVolumeOwner(t *testing.T) {
	cluster := newCluster(t)
	for name, ownerName := range map[string]string{"owner-data": "owner", "member-data": "member", "other-data": "other"} {
		storedIn(t, cluster, "data", kernelResource(t, "Volume"), storedVolume("data", name,
			map[string]any{"mobility": "cluster-movable", "storageClass": "local", "owner": ownerName},
			map[string]any{"phase": "Bound"}))
	}
	readings := readingsAt(cluster)

	targets := valueOf(t, readings, owner, ItemDeletion).([]deletionTargetView)
	if len(targets) != 3 {
		t.Fatalf("owner targets = %+v, want every stored volume", targets)
	}
	for _, target := range targets {
		if !target.RequiresConfirmation || target.Release.RequiredToken != target.Name || target.ResourceVersion == "" {
			t.Fatalf("target %+v, want a confirmation naming the volume and its resource version", target)
		}
	}

	memberTargets := valueOf(t, readings, member, ItemDeletion).([]deletionTargetView)
	if len(memberTargets) != 1 || memberTargets[0].Name != "member-data" {
		t.Fatalf("member targets = %+v, want only the volume the member owns", memberTargets)
	}

	if guestTargets := valueOf(t, readings, guest, ItemDeletion).([]deletionTargetView); len(guestTargets) != 0 {
		t.Fatalf("guest targets = %+v, want none without write permission", guestTargets)
	}
}

// TestDeletionTargets__PurgeTokenConfirmsOnlyTheMatchingName requires the
// release confirmation to reflect whether the stored purge token equals the
// volume name (STORAGE-AC-32, KOSD-C-39).
func TestDeletionTargets__PurgeTokenConfirmsOnlyTheMatchingName(t *testing.T) {
	cluster := newCluster(t)
	storedIn(t, cluster, "data", kernelResource(t, "Volume"), storedVolume("data", "confirmed",
		map[string]any{"mobility": "cluster-movable", "owner": "owner", "purgeToken": "confirmed"},
		map[string]any{"phase": "Bound"}))
	storedIn(t, cluster, "data", kernelResource(t, "Volume"), storedVolume("data", "unconfirmed",
		map[string]any{"mobility": "cluster-movable", "owner": "owner", "purgeToken": "not-the-volume-name"},
		map[string]any{"phase": "Bound"}))

	byName := map[string]deletionTargetView{}
	for _, target := range valueOf(t, readingsAt(cluster), owner, ItemDeletion).([]deletionTargetView) {
		byName[target.Name] = target
	}
	if !byName["confirmed"].Release.IsConfirmed || byName["confirmed"].Release.RequiredToken != "confirmed" {
		t.Fatalf("release = %+v, want the stored token to confirm the release", byName["confirmed"].Release)
	}
	if byName["unconfirmed"].Release.IsConfirmed {
		t.Fatalf("release = %+v, want no confirmation from a token that names another volume", byName["unconfirmed"].Release)
	}
}

// TestDeletionTargets__SkipAVolumeBeingDeleted requires a volume with a
// deletion timestamp to be absent from the deletion entry (STORAGE-C-1).
func TestDeletionTargets__SkipAVolumeBeingDeleted(t *testing.T) {
	cluster := newCluster(t)
	object := storedVolume("data", "leaving",
		map[string]any{"mobility": "cluster-movable", "owner": "owner"}, map[string]any{"phase": "Bound"})
	object["metadata"].(map[string]any)["deletionTimestamp"] = clock.Format(time.RFC3339)
	storedIn(t, cluster, "data", kernelResource(t, "Volume"), object)

	if targets := valueOf(t, readingsAt(cluster), owner, ItemDeletion).([]deletionTargetView); len(targets) != 0 {
		t.Fatalf("deletion targets = %+v, want none for a volume already being deleted", targets)
	}
}

// TestMigrationTargets__OnlyBoundVolumesBehindTheDesiredPolicy requires the
// migration entry to appear exactly for a bound volume whose desired policy
// differs from the one its binding resolved (STORAGE-AC-79, STORAGE-C-81).
func TestMigrationTargets__OnlyBoundVolumesBehindTheDesiredPolicy(t *testing.T) {
	cluster := newCluster(t)
	cases := []struct {
		name       string
		phase      string
		desired    string
		resolved   string
		isOwner    string
		isDeleting bool
	}{
		{name: "same-policy", phase: "Bound", desired: "network", resolved: "network", isOwner: "owner"},
		{name: "behind-policy", phase: "Bound", desired: "network", resolved: "local", isOwner: "owner"},
		{name: "unbound", phase: "Pending", desired: "network", resolved: "local", isOwner: "owner"},
		{name: "no resolved policy", phase: "Bound", desired: "network", resolved: "", isOwner: "owner"},
		{name: "no desired policy", phase: "Bound", desired: "", resolved: "local", isOwner: "owner"},
		{name: "member-volume", phase: "Bound", desired: "network", resolved: "local", isOwner: "member"},
		{name: "deleting", phase: "Bound", desired: "network", resolved: "local", isOwner: "owner", isDeleting: true},
	}
	for _, test := range cases {
		object := storedVolume("data", test.name,
			map[string]any{"mobility": "cluster-movable", "storageClass": test.desired, "owner": test.isOwner},
			map[string]any{"phase": test.phase})
		if test.isDeleting {
			object["metadata"].(map[string]any)["deletionTimestamp"] = clock.Format(time.RFC3339)
		}
		storedIn(t, cluster, "data", kernelResource(t, "Volume"), object)
		storedIn(t, cluster, "data", nativeResources["PersistentVolumeClaim"], storedClaim("data", test.name, "pv-"+test.name))
		stored(t, cluster, nativeResources["PersistentVolume"], storedPersistentVolume("pv-"+test.name, test.resolved))
	}
	readings := readingsAt(cluster)

	targets := valueOf(t, readings, owner, ItemMigration).([]migrationTargetView)
	// The global Owner writes every volume, so the member's volume is a target
	// for it as well.
	if len(targets) != 2 || targets[0].Name != "behind-policy" || targets[1].Name != "member-volume" {
		t.Fatalf("migration targets = %+v, want the bound volumes behind their desired policy", targets)
	}
	if targets[0].TargetStorageClass != "network" || targets[0].ActualStorageClass != "local" {
		t.Fatalf("target = %+v, want the desired and resolved policies", targets[0])
	}
	if !targets[0].Window.IsRequired {
		t.Fatalf("window = %+v, want the user-supplied downtime window", targets[0].Window)
	}

	memberTargets := valueOf(t, readings, member, ItemMigration).([]migrationTargetView)
	if len(memberTargets) != 1 || memberTargets[0].Name != "member-volume" {
		t.Fatalf("member targets = %+v, want only the volume the member owns", memberTargets)
	}

	if guestTargets := valueOf(t, readings, guest, ItemMigration).([]migrationTargetView); len(guestTargets) != 0 {
		t.Fatalf("guest targets = %+v, want none without write permission", guestTargets)
	}
}

// TestMigrationTargets__SkipAVolumeWithAnAttemptInFlight requires a volume
// whose attempt is still running to leave the migration entry, and to return
// once that attempt succeeded (STORAGE-C-81).
func TestMigrationTargets__SkipAVolumeWithAnAttemptInFlight(t *testing.T) {
	cluster := newCluster(t)
	for _, name := range []string{"running", "done"} {
		storedIn(t, cluster, "data", kernelResource(t, "Volume"), storedVolume("data", name,
			map[string]any{"mobility": "cluster-movable", "storageClass": "network", "owner": "owner"},
			map[string]any{"phase": "Bound"}))
		storedIn(t, cluster, "data", nativeResources["PersistentVolumeClaim"], storedClaim("data", name, "pv-"+name))
		stored(t, cluster, nativeResources["PersistentVolume"], storedPersistentVolume("pv-"+name, "local"))
	}
	storedIn(t, cluster, "data", kernelResource(t, "VolumeMigration"),
		storedMigration("data", "running", "running", "network", "Copy", clock.Add(-time.Minute), nil))
	storedIn(t, cluster, "data", kernelResource(t, "VolumeMigration"),
		storedMigration("data", "done", "done", "network", "Succeeded", clock.Add(-time.Hour), nil))

	targets := valueOf(t, readingsAt(cluster), owner, ItemMigration).([]migrationTargetView)
	if len(targets) != 1 || targets[0].Name != "done" {
		t.Fatalf("migration targets = %+v, want only the volume whose attempt settled", targets)
	}
}

// TestReadings__UnreadableVolumeListFailsTheItem requires a refused or
// undecodable volume list to fail the item instead of showing an empty page
// (KOSD-C-64).
func TestReadings__UnreadableVolumeListFailsTheItem(t *testing.T) {
	t.Run("refused list", func(t *testing.T) {
		cluster := newCluster(t)
		failReads(cluster, "list", "volumes")
		if failure := failureOf(t, readingsAt(cluster), owner, ItemVolumes); failure.Code != controlplane.CodeClusterUnavailable {
			t.Fatalf("failure code = %q, want %q", failure.Code, controlplane.CodeClusterUnavailable)
		}
	})
	t.Run("undecodable volume", func(t *testing.T) {
		cluster := newCluster(t)
		storedIn(t, cluster, "data", kernelResource(t, "Volume"), storedVolume("data", "broken",
			map[string]any{"mobility": "cluster-movable", "capacity": int64(12)}, nil))
		if failure := failureOf(t, readingsAt(cluster), owner, ItemVolumes); failure.Code != "internal" {
			t.Fatalf("failure code = %q, want internal for an object that cannot be decoded", failure.Code)
		}
	})
	t.Run("refused migration list", func(t *testing.T) {
		cluster := newCluster(t)
		failReads(cluster, "list", "volumemigrations")
		if failure := failureOf(t, readingsAt(cluster), owner, ItemVolumes); failure.Code != controlplane.CodeClusterUnavailable {
			t.Fatalf("failure code = %q, want %q", failure.Code, controlplane.CodeClusterUnavailable)
		}
	})
}

// volumeAt builds the typed volume a direct policy read takes.
func volumeAt(namespace, name, boundClaim, recordedClass string) *v1beta1.Volume {
	return &v1beta1.Volume{
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name},
		Status:     v1beta1.VolumeStatus{BoundClaim: boundClaim, StorageClass: recordedClass},
	}
}

// stageOrderFromDesign is the fixed six-stage order KOSD-C-40 defines. The
// acceptance case compared it element by element, so a swapped pair fails.
var stageOrderFromDesign = []string{
	"Preflight", "Quiesce", "Copy", "Verify", "Cutover", "Cleanup",
}

// requireStageOrder compares the stages the page presents with the fixed order
// KOSD-C-40 defines.
func requireStageOrder(t *testing.T, stages []string) {
	t.Helper()
	if len(stages) != len(stageOrderFromDesign) {
		t.Fatalf("stages = %v, want %v", stages, stageOrderFromDesign)
	}
	for index, want := range stageOrderFromDesign {
		if stages[index] != want {
			t.Fatalf("stage %d = %q, want %q", index, stages[index], want)
		}
	}
}
