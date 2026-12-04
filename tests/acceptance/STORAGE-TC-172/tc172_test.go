// Package storagetc172 traces one migration started from the volume entry of a
// volume whose usage cannot be measured: the usage item states that instead of
// showing zero, the volume and its policies stay readable, the Cutover failure
// and the automatic rollback stay locatable on the same volume, and the page
// offers no manual rollback, backup, snapshot, restore or drill entry
// (STORAGE-AC-80, STORAGE-C-81, STORAGE-C-82, STORAGE-C-83, STORAGE-TC-172).
package storagetc172

import (
	"context"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/tsic404/kosd/api"
	"github.com/tsic404/kosd/pkg/migration"
	"github.com/tsic404/kosd/tests/acceptance/harness"

	"github.com/tsic404/kos-storage/pkg/storage"
	"github.com/tsic404/kos-storage/tests/acceptance/page"
)

const (
	namespace     = "data"
	volumeName    = "data"
	sourceClass   = "local"
	targetClass   = "network"
	ownerName     = "owner"
	ownerPassword = "owner-password"
)

func TestVolumeEntryMigrationFailure__UnmeasurableUsageKeepsVolumeReadableAndRollbackTraceable(t *testing.T) {
	cluster := harness.Start(t)
	world := harness.StartMigrationWorld(t, cluster, namespace, volumeName, sourceClass, targetClass)
	shell, _ := page.Start(t, cluster)
	owner := shell.SignInOwner(t, ownerName, ownerPassword)

	// The user declares the policy the volume should move to; the volume now
	// meets the migration entry condition while its usage has no metric source.
	declarePolicy(t, cluster, volumeName, targetClass)

	selected := page.Read(t, shell, owner, storage.PageStorage)
	requireUnmeasurableUsage(t, selected)
	volume := volumeRecord(t, selected, volumeName)
	if harness.String(volume, "phase") != "Bound" {
		t.Fatalf("volume phase = %q, want Bound before the migration", harness.String(volume, "phase"))
	}
	if harness.String(volume, "desiredStorageClass") != targetClass {
		t.Fatalf("desired policy = %q, want %q", harness.String(volume, "desiredStorageClass"), targetClass)
	}
	if harness.String(volume, "actualStorageClass") != sourceClass {
		t.Fatalf("actual policy = %q, want %q", harness.String(volume, "actualStorageClass"), sourceClass)
	}
	target := page.Find(t, page.List(t, selected, storage.ItemMigration), volumeName)
	if harness.String(target, "targetStorageClass") != targetClass {
		t.Fatalf("migration target policy = %q, want %q", harness.String(target, "targetStorageClass"), targetClass)
	}
	if harness.String(target, "actualStorageClass") != sourceClass {
		t.Fatalf("migration actual policy = %q, want %q", harness.String(target, "actualStorageClass"), sourceClass)
	}
	if window, ok := target["window"].(map[string]any); !ok || window["isRequired"] != true {
		t.Fatalf("downtime window = %v, want the user-supplied window", target["window"])
	}

	// Submit through the entry's own request and drive the attempt into the
	// Cutover stage, where the target claim never binds and the window expires.
	world.RequestMigration(t, cluster, targetClass)
	for range 10 {
		world.Round(t)
		world.CompleteStep(t, cluster, migration.StepCopy)
		world.CompleteStep(t, cluster, migration.StepVerify)
		if world.Phase(t, cluster) == migration.PhaseCutover {
			world.Clock.Advance(31 * time.Minute)
		}
		if world.Phase(t, cluster) == migration.PhaseFailed {
			break
		}
	}
	stored := cluster.MigrationOf(t, namespace, volumeName)
	if stored.Status.Phase != migration.PhaseFailed || stored.Status.Failure == nil {
		t.Fatalf("stored migration = %+v, want a failed attempt with its failure", stored.Status)
	}
	if stored.Status.Failure.Phase != migration.PhaseCutover {
		t.Fatalf("stored failure stage = %q, want %q", stored.Status.Failure.Phase, migration.PhaseCutover)
	}

	// Re-read in the narrow window: the page still serves the same volume, its
	// policies and the attempt's outcome, with no manual recovery entry.
	recheck := page.Read(t, shell, owner, storage.PageStorage)
	requireUnmeasurableUsage(t, recheck)
	rechecked := volumeRecord(t, recheck, volumeName)
	if harness.String(rechecked, "phase") != "Bound" {
		t.Fatalf("volume phase = %q, want Bound after the automatic rollback", harness.String(rechecked, "phase"))
	}
	if harness.String(rechecked, "desiredStorageClass") != targetClass {
		t.Fatalf("desired policy = %q, want %q after the failure", harness.String(rechecked, "desiredStorageClass"), targetClass)
	}
	if harness.String(rechecked, "actualStorageClass") != sourceClass {
		t.Fatalf("actual policy = %q, want %q after the automatic rollback", harness.String(rechecked, "actualStorageClass"), sourceClass)
	}
	if harness.String(rechecked, "boundClaim") != world.SourceClaim {
		t.Fatalf("bound claim = %q, want the source claim %q after the rollback", harness.String(rechecked, "boundClaim"), world.SourceClaim)
	}
	requirePoliciesReadable(t, recheck)

	attempt, ok := rechecked["migration"].(map[string]any)
	if !ok {
		t.Fatalf("volume = %v, want the failed attempt on the same volume", rechecked)
	}
	requireSixStages(t, attempt)
	if harness.String(attempt, "targetStorageClass") != targetClass {
		t.Fatalf("migration target policy = %q, want %q after the failure", harness.String(attempt, "targetStorageClass"), targetClass)
	}
	if duration := harness.String(attempt, "window", "duration"); duration != "30m" {
		t.Fatalf("downtime window = %q, want the requested 30m readable after the failure", duration)
	}
	if harness.String(attempt, "phase") != migration.PhaseFailed {
		t.Fatalf("migration phase = %q, want %q", harness.String(attempt, "phase"), migration.PhaseFailed)
	}
	if harness.String(attempt, "currentStage") != "" {
		t.Fatalf("current stage = %q, want none on a failed attempt", harness.String(attempt, "currentStage"))
	}
	failure, ok := attempt["failure"].(map[string]any)
	if !ok {
		t.Fatalf("attempt = %v, want the failed stage and its reason", attempt)
	}
	if harness.String(failure, "stage") != migration.PhaseCutover {
		t.Fatalf("failure stage = %q, want %q", harness.String(failure, "stage"), migration.PhaseCutover)
	}
	if harness.String(failure, "reason") == "" {
		t.Fatal("the failed stage carries no reason")
	}
	if harness.String(failure, "reason") != stored.Status.Failure.Message {
		t.Fatalf("page failure reason = %q, want the stored reason %q", harness.String(failure, "reason"), stored.Status.Failure.Message)
	}
	rollback, ok := attempt["rollback"].(map[string]any)
	if !ok {
		t.Fatalf("attempt = %v, want the rollback result", attempt)
	}
	if harness.String(rollback, "outcome") != storage.RollbackRolledBack {
		t.Fatalf("rollback outcome = %q, want %q", harness.String(rollback, "outcome"), storage.RollbackRolledBack)
	}
	if harness.String(rollback, "restoredClaim") != world.SourceClaim {
		t.Fatalf("restored claim = %q, want the source claim %q", harness.String(rollback, "restoredClaim"), world.SourceClaim)
	}
	if harness.String(attempt, "rollbackPoint") != "" {
		t.Fatalf("rollback point = %q, want it cleared after the rollback", harness.String(attempt, "rollbackPoint"))
	}

	actions := page.Actions(t, recheck)
	if len(actions) != 2 {
		t.Fatalf("actions = %v, want only the deletion and migration entries", actions)
	}
	for _, id := range []string{storage.ActionDeleteVolume, storage.ActionStartMigration} {
		if _, known := actions[id]; !known {
			t.Fatalf("actions = %v, want the volume deletion and migration entries", actions)
		}
	}
	for id, action := range actions {
		entry, _ := action["entry"].(map[string]any)
		path := strings.ToLower(harness.String(entry, "path"))
		for _, forbidden := range []string{"rollback", "backup", "snapshot", "restore", "drill"} {
			if strings.Contains(strings.ToLower(id), forbidden) || strings.Contains(path, forbidden) {
				t.Errorf("action %q writes %q, but the page offers no manual %s entry", id, path, forbidden)
			}
		}
	}
	migrationEntry, _ := actions[storage.ActionStartMigration]["entry"].(map[string]any)
	if harness.String(migrationEntry, "method") != "POST" ||
		!strings.HasPrefix(harness.String(migrationEntry, "path"), "/api/v1/resources/VolumeMigration") {
		t.Fatalf("migration entry = %v, want the migration request the flow executes", migrationEntry)
	}
}

// volumeRecord reads one volume off a rendered storage page.
func volumeRecord(t *testing.T, rendered map[string]any, name string) map[string]any {
	t.Helper()
	return page.Find(t, page.Records(t, page.Object(t, rendered, storage.ItemVolumes), "volumes"), name)
}

// requireUnmeasurableUsage requires the usage item to state that no metric
// source is configured instead of presenting zero or allocated capacity as
// usage (STORAGE-C-1, STORAGE-C-83).
func requireUnmeasurableUsage(t *testing.T, rendered map[string]any) {
	t.Helper()
	usage := page.Object(t, rendered, storage.ItemUsage)
	if usage["available"] != false {
		t.Fatalf("usage = %v, want an unmeasurable answer", usage)
	}
	if strings.TrimSpace(harness.String(usage, "reason")) == "" {
		t.Fatalf("usage = %v, want the reason it is unmeasurable", usage)
	}
	if _, presentsSamples := usage["volumes"]; presentsSamples {
		t.Fatalf("usage = %v, want no sample presented as usage", usage)
	}
}

// requirePoliciesReadable requires the storage classes the volume resolves
// between to stay readable after the failure.
func requirePoliciesReadable(t *testing.T, rendered map[string]any) {
	t.Helper()
	classes := page.Records(t, page.Object(t, rendered, storage.ItemDevicesAndPolicies), "storageClasses")
	known := map[string]bool{}
	for _, class := range classes {
		known[harness.String(class, "name")] = true
	}
	for _, want := range []string{sourceClass, targetClass} {
		if !known[want] {
			t.Errorf("storage classes = %v, want %q readable after the failure", classes, want)
		}
	}
}

// requireSixStages requires the fixed stage order KOSD-C-40 defines.
func requireSixStages(t *testing.T, attempt map[string]any) {
	t.Helper()
	stages, ok := attempt["stages"].([]any)
	if !ok {
		t.Fatalf("stages = %v, want the six-stage order", attempt["stages"])
	}
	want := []string{"Preflight", "Quiesce", "Copy", "Verify", "Cutover", "Cleanup"}
	if len(stages) != len(want) {
		t.Fatalf("stages = %v, want %v", stages, want)
	}
	for index, stage := range want {
		if stages[index] != stage {
			t.Fatalf("stage %d = %v, want %q", index, stages[index], stage)
		}
	}
}

// declarePolicy writes the policy the user wants the volume to move to, the
// way the volume entry's target is chosen before the request is submitted.
func declarePolicy(t *testing.T, cluster *harness.Cluster, name, desired string) {
	t.Helper()
	resource := cluster.Direct(t, api.Group, "v1beta1", "Volume", namespace)
	stored, err := resource.Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("read volume %q: %v", name, err)
	}
	if err := unstructured.SetNestedField(stored.Object, desired, "spec", "storageClass"); err != nil {
		t.Fatalf("write the declared policy of volume %q: %v", name, err)
	}
	if _, err := resource.Update(context.Background(), stored, metav1.UpdateOptions{}); err != nil {
		t.Fatalf("update volume %q: %v", name, err)
	}
}
