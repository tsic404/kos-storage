package storage

import (
	"strings"
	"testing"
	"time"

	"github.com/tsic404/kosd/pkg/controlplane"
)

// TestDevicesAndPolicies__ProjectDevicesClassesAndProviders requires the
// devices-and-policies item to carry the device facts, the native storage
// classes and the providers with the registration, verification and dependency
// state the page makes readable (STORAGE-C-1, STORAGE-C-82, KOSD-C-47).
func TestDevicesAndPolicies__ProjectDevicesClassesAndProviders(t *testing.T) {
	cluster := newCluster(t)
	stored(t, cluster, kernelResource(t, "NodeDevice"), storedDeviceFact("node-a", clock, map[string]any{
		"name": "nvme0", "serial": "S1", "model": "Acceptance", "kind": "disk",
		"present": true, "recognized": true, "driverReady": true, "published": true,
	}))
	stored(t, cluster, nativeResources["StorageClass"], storedClass("network", "network.example", "Delete", "WaitForFirstConsumer", true))
	stored(t, cluster, nativeResources["StorageClass"], storedClass("local", "local.example", "Retain", "Immediate", false))
	stored(t, cluster, kernelResource(t, "Provider"), storedProvider("local-path",
		map[string]any{
			"componentRef": "kos-storage", "version": "1.0.0",
			"storageClasses": []any{"local"},
			"capabilities":   []any{map[string]any{"name": "storage.volume", "version": "v1", "caseSet": "cases", "caseSetDigest": "sha256:cases"}},
		},
		map[string]any{
			"phase": "Ready", "health": map[string]any{"state": "Healthy"},
			"conditions": []any{
				condition("Registered", "True", "Registered"),
				condition("Verified", "True", "Verified"),
				condition("Ready", "True", "Ready"),
				condition("UpgradeBlocked", "False", "NoCapabilityWithdrawn"),
				condition("DeprovisionBlocked", "True", "Dependents"),
			},
			"capabilities": []any{map[string]any{
				"name": "storage.volume", "version": "v1", "source": "KOS", "state": "Verified",
			}},
			"effectiveCapabilities": []any{map[string]any{"name": "storage.volume", "version": "v1"}},
			"dependents":            []any{map[string]any{"kind": "Application", "namespace": "apps", "name": "media"}},
			"references":            []any{map[string]any{"kind": "Volume", "namespace": "data", "name": "data"}},
		}))

	value, ok := valueOf(t, readingsAt(cluster), owner, ItemDevicesAndPolicies).(devicesAndPoliciesView)
	if !ok {
		t.Fatal("devices-and-policies item is not the declared view")
	}
	if len(value.Devices) != 1 {
		t.Fatalf("devices = %+v, want the one stored fact", value.Devices)
	}
	device := value.Devices[0]
	if device.Node != "node-a" || device.Name != "nvme0" || device.Serial != "S1" || device.Model != "Acceptance" {
		t.Fatalf("device identity = %+v, want the stored fact", device)
	}
	if !device.Present || !device.Recognized || !device.DriverReady || !device.Published {
		t.Fatalf("device layers = %+v, want every reported layer", device)
	}
	if device.Stale || device.Invalid || !device.Allocatable {
		t.Fatalf("device markers = %+v, want a fresh valid allocatable device", device)
	}
	if len(value.Warnings) != 0 {
		t.Fatalf("warnings = %v, want none for a fresh fact", value.Warnings)
	}

	if len(value.StorageClasses) != 2 {
		t.Fatalf("storage classes = %+v, want the two stored classes", value.StorageClasses)
	}
	if value.StorageClasses[0].Name != "local" || value.StorageClasses[1].Name != "network" {
		t.Fatalf("storage classes = %+v, want them ordered by name", value.StorageClasses)
	}
	if class := value.StorageClasses[1]; class.Provisioner != "network.example" || class.ReclaimPolicy != "Delete" ||
		!class.AllowVolumeExpansion || class.VolumeBindingMode != "WaitForFirstConsumer" {
		t.Fatalf("class = %+v, want every stored field", class)
	}

	if len(value.Providers) != 1 {
		t.Fatalf("providers = %+v, want the one registered provider", value.Providers)
	}
	provider := value.Providers[0]
	if provider.Name != "local-path" || provider.Component != "kos-storage" || provider.Version != "1.0.0" ||
		provider.Phase != "Ready" || provider.Health != "Healthy" {
		t.Fatalf("provider = %+v, want the stored registration", provider)
	}
	if !provider.Registered || !provider.Verified || !provider.Ready {
		t.Fatalf("provider flags = %+v, want registered, verified and ready", provider)
	}
	if provider.UpgradeBlocked || !provider.DeprovisionBlocked {
		t.Fatalf("provider blockers = %+v, want a deprovision blocked by a dependent only", provider)
	}
	if len(provider.Conditions) != 5 {
		t.Fatalf("conditions = %+v, want every stored condition", provider.Conditions)
	}
	if len(provider.Capabilities) != 1 || provider.Capabilities[0].State != "Verified" || provider.Capabilities[0].Source != "KOS" {
		t.Fatalf("capability results = %+v, want the stored verification result", provider.Capabilities)
	}
	if len(provider.EffectiveCapabilities) != 1 || provider.EffectiveCapabilities[0].Name != "storage.volume" {
		t.Fatalf("effective capabilities = %+v, want the registered set", provider.EffectiveCapabilities)
	}
	if len(provider.Dependents) != 1 || provider.Dependents[0].Name != "media" || provider.Dependents[0].Namespace != "apps" {
		t.Fatalf("dependents = %+v, want the stored dependent", provider.Dependents)
	}
	if len(provider.Referrers) != 1 || provider.Referrers[0].Kind != "Volume" {
		t.Fatalf("referrers = %+v, want the stored reference", provider.Referrers)
	}
	if len(provider.ReadOnly) == 0 {
		t.Fatal("the provider carries no read-only reasons")
	}
	if len(value.ReadOnly) != 3 {
		t.Fatalf("item read-only reasons = %+v, want devices, storage classes and providers", value.ReadOnly)
	}
}

// TestDevicesAndPolicies__MarkStaleAndInvalidFacts requires a fact older than
// the refresh bound and a fact whose node field names another object to be
// marked, with a warning for each (STORAGE-C-82, KOSD-C-37).
func TestDevicesAndPolicies__MarkStaleAndInvalidFacts(t *testing.T) {
	cluster := newCluster(t)
	stored(t, cluster, kernelResource(t, "NodeDevice"),
		storedDeviceFact("node-a", clock.Add(-25*time.Hour), map[string]any{"name": "sda", "present": true}))
	// A fact whose node field names another object is invalid even before the
	// collector marks it (KOSD-C-37).
	stored(t, cluster, kernelResource(t, "NodeDevice"),
		storedDeviceFactOf("node-b", "node-x", clock, map[string]any{"name": "sdb", "present": true}))
	value := valueOf(t, readingsAt(cluster), owner, ItemDevicesAndPolicies).(devicesAndPoliciesView)
	byNode := map[string]deviceView{}
	for _, device := range value.Devices {
		byNode[device.Node] = device
	}
	if !byNode["node-a"].Stale {
		t.Fatalf("device = %+v, want the fact older than the refresh bound marked stale", byNode["node-a"])
	}
	if !byNode["node-b"].Invalid {
		t.Fatalf("device = %+v, want the fact naming another node marked invalid", byNode["node-b"])
	}
	if len(value.Warnings) < 2 {
		t.Fatalf("warnings = %v, want one for the stale fact and one for the invalid fact", value.Warnings)
	}
}

// TestDevicesAndPolicies__EachUnreadableSourceFailsTheItem requires a refused
// read of any of the three sources to fail the item instead of showing a
// partial page (KOSD-C-64).
func TestDevicesAndPolicies__EachUnreadableSourceFailsTheItem(t *testing.T) {
	for _, resource := range []string{"nodedevices", "storageclasses", "providers"} {
		t.Run(resource, func(t *testing.T) {
			cluster := newCluster(t)
			failReads(cluster, "list", resource)
			failure := failureOf(t, readingsAt(cluster), owner, ItemDevicesAndPolicies)
			if failure.Code != controlplane.CodeClusterUnavailable {
				t.Fatalf("failure code = %q, want %q", failure.Code, controlplane.CodeClusterUnavailable)
			}
		})
	}
}

// TestProviders__OnlyTheStoredConditionsSetTheFlags requires each registration
// flag to follow its own condition, so a provider that recorded none reads as
// unregistered, unverified and unblocked (STORAGE-C-82, KOSD-C-47).
func TestProviders__OnlyTheStoredConditionsSetTheFlags(t *testing.T) {
	cluster := newCluster(t)
	stored(t, cluster, kernelResource(t, "Provider"), storedProvider("declared-only",
		map[string]any{"version": "1.0.0", "storageClasses": []any{}},
		map[string]any{"conditions": []any{condition("Registered", "True", "Registered")}}))
	stored(t, cluster, kernelResource(t, "Provider"), storedProvider("failed",
		map[string]any{"version": "1.0.0", "storageClasses": []any{}},
		map[string]any{"conditions": []any{
			condition("Registered", "True", "Registered"),
			condition("Verified", "False", "ConformanceFailed"),
			condition("Ready", "False", "NotVerified"),
		}}))

	providers := valueOf(t, readingsAt(cluster), owner, ItemDevicesAndPolicies).(devicesAndPoliciesView).Providers
	byName := map[string]providerView{}
	for _, provider := range providers {
		byName[provider.Name] = provider
	}
	declared := byName["declared-only"]
	if !declared.Registered || declared.Verified || declared.Ready || declared.UpgradeBlocked || declared.DeprovisionBlocked {
		t.Fatalf("declared-only provider = %+v, want only Registered true", declared)
	}
	failed := byName["failed"]
	if !failed.Registered || failed.Verified || failed.Ready {
		t.Fatalf("failed provider = %+v, want registered but neither verified nor ready", failed)
	}
	verified, found := conditionNamed(failed.Conditions, "Verified")
	if !found {
		t.Fatalf("failed provider conditions = %+v, want the stored Verified condition", failed.Conditions)
	}
	if verified.Status != "False" || verified.Reason != "ConformanceFailed" {
		t.Fatalf("verified condition = %+v, want False with the ConformanceFailed reason", verified)
	}
	if _, found := conditionNamed(declared.Conditions, "Verified"); found {
		t.Fatalf("declared-only conditions = %+v, want no Verified condition at all", declared.Conditions)
	}
	if len(failed.ReadOnly) == 0 {
		t.Fatal("the failed provider carries no read-only reasons")
	}
	for _, reason := range failed.ReadOnly {
		if reason.Item == "" || strings.TrimSpace(reason.Reason) == "" {
			t.Fatalf("read-only reason = %+v, want the item and why it cannot be modified here", reason)
		}
	}
}

// TestProviders__UndecodableProviderFailsTheItem requires a stored provider the
// converter cannot read to fail the item rather than being skipped
// (KOSD-C-64).
func TestProviders__UndecodableProviderFailsTheItem(t *testing.T) {
	cluster := newCluster(t)
	stored(t, cluster, kernelResource(t, "Provider"), storedProvider("broken",
		map[string]any{"version": "1.0.0", "storageClasses": "local"},
		map[string]any{}))

	failure := failureOf(t, readingsAt(cluster), owner, ItemDevicesAndPolicies)
	if failure.Code != "internal" {
		t.Fatalf("failure code = %q, want internal for an undecodable provider", failure.Code)
	}
	if !strings.Contains(failure.Message, "解码") {
		t.Fatalf("failure = %q, want the decode refusal", failure.Message)
	}
}

// conditionNamed finds one projected status condition by type.
func conditionNamed(conditions []conditionView, conditionType string) (conditionView, bool) {
	for _, condition := range conditions {
		if condition.Type == conditionType {
			return condition, true
		}
	}
	return conditionView{}, false
}
