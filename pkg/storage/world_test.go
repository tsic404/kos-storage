// Package storage's tests drive the storage page projection in-process: a fake
// dynamic client serves the kernel objects, the page shell renders the
// declaration, and a fixed clock makes freshness deterministic. Nothing here
// reaches a network, a device or a database.
package storage

import (
	"context"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	ktesting "k8s.io/client-go/testing"

	"github.com/tsic404/kosd/api"
	"github.com/tsic404/kosd/api/v1beta1"
	"github.com/tsic404/kosd/pkg/controlplane"
	"github.com/tsic404/kosd/pkg/extension"
	"github.com/tsic404/kosd/pkg/identity"
	"github.com/tsic404/kosd/pkg/write"
)

var (
	// clock is the moment a case reads at unless the case moves it.
	clock = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	// owner is the global Owner account: it writes every volume (KOSD-C-59).
	owner = identity.Session{Username: "owner", Role: write.RoleOwner}
	// member is a Member account: it writes only the volumes it owns.
	member = identity.Session{Username: "member", Role: write.RoleMember}
	// guest is a signed-in Guest: it reads and writes nothing.
	guest = identity.Session{Username: "guest", Role: write.RoleGuest}
)

// nativeResources are the cluster classes the page reads besides the kernel
// kinds.
var nativeResources = map[string]schema.GroupVersionResource{
	"StorageClass":          {Group: "storage.k8s.io", Version: "v1", Resource: "storageclasses"},
	"PersistentVolumeClaim": {Version: "v1", Resource: "persistentvolumeclaims"},
	"PersistentVolume":      {Version: "v1", Resource: "persistentvolumes"},
}

// newCluster builds the fake dynamic client holding the kernel and native
// classes the page reads. The scheme registers them as unstructured, so the
// fake stores exactly the JSON the readers walk.
func newCluster(t *testing.T) *dynamicfake.FakeDynamicClient {
	t.Helper()
	scheme := runtime.NewScheme()
	lists := map[schema.GroupVersionResource]string{}
	add := func(gvk schema.GroupVersionKind, resource string) {
		scheme.AddKnownTypeWithName(gvk, &unstructured.Unstructured{})
		scheme.AddKnownTypeWithName(gvk.GroupVersion().WithKind(gvk.Kind+"List"), &unstructured.UnstructuredList{})
		lists[gvk.GroupVersion().WithResource(resource)] = gvk.Kind + "List"
	}
	for _, kind := range []string{"Volume", "VolumeMigration", "Provider", "BackupPolicy", "NodeDevice"} {
		resource, known := api.ResourceName(kind)
		if !known {
			t.Fatalf("kernel kind %q has no resource name", kind)
		}
		add(schema.GroupVersionKind{Group: api.Group, Version: v1beta1.GroupVersion.Version, Kind: kind}, resource)
	}
	for kind, resource := range nativeResources {
		add(schema.GroupVersionKind{Group: resource.Group, Version: resource.Version, Kind: kind}, resource.Resource)
	}
	return dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, lists)
}

// kernelResource resolves one kernel kind's resource.
func kernelResource(t *testing.T, kind string) schema.GroupVersionResource {
	t.Helper()
	resource, known := api.ResourceName(kind)
	if !known {
		t.Fatalf("kernel kind %q has no resource name", kind)
	}
	return schema.GroupVersionResource{Group: api.Group, Version: v1beta1.GroupVersion.Version, Resource: resource}
}

// stored writes one cluster-scoped object.
func stored(t *testing.T, cluster dynamic.Interface, resource schema.GroupVersionResource, object map[string]any) {
	t.Helper()
	if _, err := cluster.Resource(resource).Create(context.Background(), &unstructured.Unstructured{Object: object}, metav1.CreateOptions{}); err != nil {
		t.Fatalf("store %s: %v", resource.Resource, err)
	}
}

// storedIn writes one namespaced object.
func storedIn(t *testing.T, cluster dynamic.Interface, namespace string, resource schema.GroupVersionResource, object map[string]any) {
	t.Helper()
	if _, err := cluster.Resource(resource).Namespace(namespace).Create(context.Background(), &unstructured.Unstructured{Object: object}, metav1.CreateOptions{}); err != nil {
		t.Fatalf("store %s in %s: %v", resource.Resource, namespace, err)
	}
}

// readingsAt wires the page readings over one cluster at the case clock.
func readingsAt(cluster dynamic.Interface) *Readings {
	return &Readings{Dynamic: cluster, Now: func() time.Time { return clock }}
}

// valueOf reads one item value as the page reads it.
func valueOf(t *testing.T, readings *Readings, session identity.Session, id string) any {
	t.Helper()
	value, failure := readings.value(context.Background(), session, extension.PageItem{ID: id})
	if failure != nil {
		t.Fatalf("read item %q: %s (%s)", id, failure.Message, failure.Code)
	}
	return value
}

// failureOf reads one item expecting a failure.
func failureOf(t *testing.T, readings *Readings, session identity.Session, id string) *controlplane.Error {
	t.Helper()
	_, failure := readings.value(context.Background(), session, extension.PageItem{ID: id})
	if failure == nil {
		t.Fatalf("read item %q succeeded, want a failure", id)
	}
	return failure
}

// volumesOf reads the volume item and returns its projection.
func volumesOf(t *testing.T, readings *Readings) volumesView {
	t.Helper()
	value, ok := valueOf(t, readings, owner, ItemVolumes).(volumesView)
	if !ok {
		t.Fatalf("volume item value = %T, want volumesView", value)
	}
	return value
}

// volumeNamed returns one volume of a projection.
func volumeNamed(t *testing.T, view volumesView, name string) volumeView {
	t.Helper()
	for _, volume := range view.Volumes {
		if volume.Name == name {
			return volume
		}
	}
	t.Fatalf("volume %q is absent from the projection: %+v", name, view.Volumes)
	return volumeView{}
}

// storedVolume builds one stored volume.
func storedVolume(namespace, name string, spec, status map[string]any) map[string]any {
	object := map[string]any{
		"apiVersion": api.Group + "/" + v1beta1.GroupVersion.Version,
		"kind":       "Volume",
		"metadata":   map[string]any{"name": name, "namespace": namespace, "resourceVersion": "7"},
		"spec":       spec,
	}
	if status != nil {
		object["status"] = status
	}
	return object
}

// storedMigration builds one stored migration attempt.
func storedMigration(namespace, name, volume, targetClass, phase string, created time.Time, status map[string]any) map[string]any {
	fields := map[string]any{"phase": phase, "sourceClaim": volume, "targetClaim": volume + "-target"}
	for key, value := range status {
		fields[key] = value
	}
	return map[string]any{
		"apiVersion": api.Group + "/" + v1beta1.GroupVersion.Version,
		"kind":       "VolumeMigration",
		"metadata": map[string]any{
			"name": name, "namespace": namespace, "creationTimestamp": created.Format(time.RFC3339),
		},
		"spec": map[string]any{
			"volume": volume, "targetStorageClass": targetClass,
			"window": map[string]any{"duration": "30m"},
		},
		"status": fields,
	}
}

// storedProvider builds one registered provider.
func storedProvider(name string, spec, status map[string]any) map[string]any {
	return map[string]any{
		"apiVersion": api.Group + "/" + v1beta1.GroupVersion.Version,
		"kind":       "Provider",
		"metadata":   map[string]any{"name": name},
		"spec":       spec,
		"status":     status,
	}
}

// storedBackupPolicy builds one stored backup policy.
func storedBackupPolicy(namespace, name string, spec, status map[string]any) map[string]any {
	return map[string]any{
		"apiVersion": api.Group + "/" + v1beta1.GroupVersion.Version,
		"kind":       "BackupPolicy",
		"metadata":   map[string]any{"name": name, "namespace": namespace},
		"spec":       spec,
		"status":     status,
	}
}

// storedDeviceFact builds one node's device fact.
func storedDeviceFact(node string, observedAt time.Time, devices ...map[string]any) map[string]any {
	return storedDeviceFactOf(node, node, observedAt, devices...)
}

// storedDeviceFactOf builds one device fact whose node field and object name
// differ, which KOSD-C-37 treats as invalid.
func storedDeviceFactOf(objectName, node string, observedAt time.Time, devices ...map[string]any) map[string]any {
	entries := make([]any, 0, len(devices))
	for _, device := range devices {
		entries = append(entries, device)
	}
	return map[string]any{
		"apiVersion": api.Group + "/" + v1beta1.GroupVersion.Version,
		"kind":       "NodeDevice",
		"metadata":   map[string]any{"name": objectName},
		"spec": map[string]any{
			"node": node, "collector": "collector", "observedAt": observedAt.Format(time.RFC3339),
			"devices": entries,
		},
	}
}

// storedClass builds one native storage class.
func storedClass(name, provisioner, reclaimPolicy, bindingMode string, allowExpansion bool) map[string]any {
	return map[string]any{
		"apiVersion":           "storage.k8s.io/v1",
		"kind":                 "StorageClass",
		"metadata":             map[string]any{"name": name},
		"provisioner":          provisioner,
		"reclaimPolicy":        reclaimPolicy,
		"allowVolumeExpansion": allowExpansion,
		"volumeBindingMode":    bindingMode,
	}
}

// storedClaim builds one persistent volume claim.
func storedClaim(namespace, name, persistentVolume string) map[string]any {
	spec := map[string]any{}
	if persistentVolume != "" {
		spec["volumeName"] = persistentVolume
	}
	return map[string]any{
		"apiVersion": "v1",
		"kind":       "PersistentVolumeClaim",
		"metadata":   map[string]any{"name": name, "namespace": namespace},
		"spec":       spec,
	}
}

// storedPersistentVolume builds one persistent volume with the class it
// resolved.
func storedPersistentVolume(name, storageClass string) map[string]any {
	spec := map[string]any{}
	if storageClass != "" {
		spec["storageClassName"] = storageClass
	}
	return map[string]any{
		"apiVersion": "v1",
		"kind":       "PersistentVolume",
		"metadata":   map[string]any{"name": name},
		"spec":       spec,
	}
}

// failReads makes the fake client fail one read of one resource.
func failReads(cluster *dynamicfake.FakeDynamicClient, verb, resource string) {
	cluster.PrependReactor(verb, resource, func(ktesting.Action) (bool, runtime.Object, error) {
		return true, nil, errReadRefused
	})
}

// errReadRefused is the failure a case injects into one cluster read.
var errReadRefused = &refusedRead{"the cluster API refused the read"}

// refusedRead is an injected cluster read failure.
type refusedRead struct{ message string }

// Error implements error.
func (r *refusedRead) Error() string { return r.message }

// condition builds one stored condition.
func condition(conditionType string, status metav1.ConditionStatus, reason string) map[string]any {
	return map[string]any{
		"type": conditionType, "status": string(status), "reason": reason,
		"lastTransitionTime": clock.Format(time.RFC3339),
	}
}
