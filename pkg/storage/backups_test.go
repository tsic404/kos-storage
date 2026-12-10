package storage

import (
	"testing"
	"time"

	"github.com/tsic404/kosd/pkg/controlplane"
)

// TestBackups__PolicyCarriesItsNewestRunAndDrill requires the backup item to
// carry the schedule, the target, the newest run and the newest drill the page
// shows read-only (STORAGE-C-1, STORAGE-C-82, KOSD-C-41).
func TestBackups__PolicyCarriesItsNewestRunAndDrill(t *testing.T) {
	cluster := newCluster(t)
	completed := clock.Add(-time.Hour)
	storedIn(t, cluster, "data", kernelResource(t, "BackupPolicy"), storedBackupPolicy("data", "nightly",
		map[string]any{
			"schedule": "0 2 * * *", "consistency": "crash-consistent",
			"target": map[string]any{"path": "/backup", "failureDomain": "disk-b"},
			"drill":  map[string]any{"enabled": true},
		},
		map[string]any{
			"phase": "Scheduled", "health": map[string]any{"state": "Healthy"},
			"nextRunTime": clock.Add(14 * time.Hour).Format(time.RFC3339),
			"lastBackup": map[string]any{
				"completedAt": completed.Format(time.RFC3339), "consistency": "crash-consistent", "succeeded": true,
			},
			"lastDrill": map[string]any{
				"phase": "Succeeded", "completedAt": completed.Format(time.RFC3339), "succeeded": true,
			},
		}))

	value, ok := valueOf(t, readingsAt(cluster), owner, ItemBackups).(backupsView)
	if !ok {
		t.Fatal("backup item is not the declared view")
	}
	if len(value.Policies) != 1 {
		t.Fatalf("policies = %+v, want the one stored policy", value.Policies)
	}
	policy := value.Policies[0]
	if policy.Namespace != "data" || policy.Name != "nightly" || policy.Phase != "Scheduled" || policy.Health != "Healthy" {
		t.Fatalf("policy identity = %+v, want the stored policy", policy)
	}
	if policy.Schedule != "0 2 * * *" || policy.Consistency != "crash-consistent" ||
		policy.TargetPath != "/backup" || !policy.DrillEnabled {
		t.Fatalf("policy = %+v, want the schedule, consistency, target and drill", policy)
	}
	if policy.NextRunTime != clock.Add(14*time.Hour).UTC().Format(time.RFC3339) {
		t.Fatalf("next run = %q, want the stored schedule instant", policy.NextRunTime)
	}
	if policy.LastBackup == nil || !policy.LastBackup.Succeeded ||
		policy.LastBackup.CompletedAt != completed.UTC().Format(time.RFC3339) ||
		policy.LastBackup.Consistency != "crash-consistent" {
		t.Fatalf("last backup = %+v, want the newest successful run", policy.LastBackup)
	}
	if policy.LastDrill == nil || !policy.LastDrill.Succeeded || policy.LastDrill.Phase != "Succeeded" {
		t.Fatalf("last drill = %+v, want the newest successful drill", policy.LastDrill)
	}
	if len(value.ReadOnly) != 3 {
		t.Fatalf("item read-only reasons = %+v, want policies, last backup and last drill", value.ReadOnly)
	}
}

// TestBackups__PoliciesAreOrderedByNamespaceThenName requires a stable order
// that does not depend on the list the cluster happens to return
// (STORAGE-C-1).
func TestBackups__PoliciesAreOrderedByNamespaceThenName(t *testing.T) {
	cluster := newCluster(t)
	for _, policy := range [][2]string{{"team-b", "a"}, {"team-a", "z"}, {"team-a", "a"}} {
		storedIn(t, cluster, policy[0], kernelResource(t, "BackupPolicy"),
			storedBackupPolicy(policy[0], policy[1], map[string]any{}, map[string]any{}))
	}

	policies := valueOf(t, readingsAt(cluster), owner, ItemBackups).(backupsView).Policies
	if len(policies) != 3 {
		t.Fatalf("policies = %+v, want the three stored policies", policies)
	}
	want := [][2]string{{"team-a", "a"}, {"team-a", "z"}, {"team-b", "a"}}
	for index, pair := range want {
		if policies[index].Namespace != pair[0] || policies[index].Name != pair[1] {
			t.Fatalf("policy %d = %s/%s, want %s/%s", index,
				policies[index].Namespace, policies[index].Name, pair[0], pair[1])
		}
	}
}

// TestBackups__OptionalRecordsAreOmitted requires a policy that recorded no
// run, drill or next instant to report none instead of empty placeholders
// (STORAGE-C-1).
func TestBackups__OptionalRecordsAreOmitted(t *testing.T) {
	cluster := newCluster(t)
	storedIn(t, cluster, "data", kernelResource(t, "BackupPolicy"),
		storedBackupPolicy("data", "idle", map[string]any{}, map[string]any{}))

	policy := valueOf(t, readingsAt(cluster), owner, ItemBackups).(backupsView).Policies[0]
	if policy.NextRunTime != "" || policy.LastBackup != nil || policy.LastDrill != nil {
		t.Fatalf("policy = %+v, want no next instant or records", policy)
	}
}

// TestBackups__UnreadablePolicyFailsTheItem requires a refused or undecodable
// policy list to fail the item instead of showing no backups (KOSD-C-64).
func TestBackups__UnreadablePolicyFailsTheItem(t *testing.T) {
	t.Run("refused list", func(t *testing.T) {
		cluster := newCluster(t)
		failReads(cluster, "list", "backuppolicies")
		if failure := failureOf(t, readingsAt(cluster), owner, ItemBackups); failure.Code != controlplane.CodeClusterUnavailable {
			t.Fatalf("failure code = %q, want %q", failure.Code, controlplane.CodeClusterUnavailable)
		}
	})
	t.Run("undecodable policy", func(t *testing.T) {
		cluster := newCluster(t)
		storedIn(t, cluster, "data", kernelResource(t, "BackupPolicy"),
			storedBackupPolicy("data", "broken", map[string]any{"schedule": int64(12)}, map[string]any{}))
		if failure := failureOf(t, readingsAt(cluster), owner, ItemBackups); failure.Code != "internal" {
			t.Fatalf("failure code = %q, want internal for an undecodable policy", failure.Code)
		}
	})
}
