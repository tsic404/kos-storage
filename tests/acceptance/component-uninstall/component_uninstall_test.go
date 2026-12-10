// Package componentuninstall removes the installed storage component from a
// live API server: the page and its entries disappear with the component, a
// second product keeps its page, the capability registration is cleared, the
// component object itself is gone, the kernel kind set and writer table stay
// unchanged, and the deleted component's UID names no residual data. The
// install pass reads the result after the API server completed the deletion,
// so the withdrawal is observed end to end rather than derived from two
// independent evaluations (KOSD-AC-72, KOSD-C-17, KOSD-C-28, KOSD-C-29,
// STORAGE-TC-1, KOSD-TC-155).
package componentuninstall

import (
	"context"
	"net/http"
	"reflect"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"

	"github.com/tsic404/kosd/api"
	"github.com/tsic404/kosd/pkg/extension"
	"github.com/tsic404/kosd/pkg/write"
	"github.com/tsic404/kosd/tests/acceptance/harness"

	"github.com/tsic404/kos-storage/pkg/storage"
	"github.com/tsic404/kos-storage/tests/acceptance/page"
)

const (
	ownerName     = "owner"
	ownerPassword = "owner-password"
)

// otherPage is the page the second product contributes, so the withdrawal is
// attributable to the deleted component rather than to the install pass.
const otherPage = "sample"

// requestTimeout bounds every direct cluster call of the case.
const requestTimeout = 30 * time.Second

// TestComponentUninstall__WithdrawsThePageAndLeavesNoResidue installs the
// artifact this repository builds next to a second product, deletes the storage
// component through the API server and runs the kernel's install pass again.
// The storage page must answer not_found while the other page stays, the
// registration must be cleared, no residual manifest or entry may name the
// deleted UID, the kernel kind set and writer table must not move, and the
// component object must be absent.
func TestComponentUninstall__WithdrawsThePageAndLeavesNoResidue(t *testing.T) {
	cluster := harness.Start(t)
	shell, _ := page.StartShell(t, cluster)
	owner := shell.SignInOwner(t, ownerName, ownerPassword)
	kindsBefore := api.Kinds()
	writersBefore := write.OwnedKinds()

	reference, digest, content := page.Artifact(t)
	artifacts := extension.MemoryArtifacts{reference: content}
	cluster.Create(t, &unstructured.Unstructured{Object: harness.Component(page.ComponentName, reference, digest)})

	other := extension.Declaration{
		Identifier:       "kos.sample",
		Version:          "1.0.0",
		FrameworkVersion: storage.FrameworkRange,
		Contributions: extension.Contributions{
			Pages: []extension.Page{{
				ID: otherPage, Title: "样例", Location: "panel",
				Items: []extension.PageItem{{
					ID: "entries", Label: "条目", Source: extension.PageSourceLocal,
					Store: otherPage, Reason: "只读展示",
				}},
			}},
		},
	}
	otherContent, err := extension.Marshal(other)
	if err != nil {
		t.Fatalf("marshal the second product declaration: %v", err)
	}
	otherReference := "test://sample"
	artifacts[otherReference] = otherContent
	cluster.Create(t, &unstructured.Unstructured{Object: harness.Component("sample", otherReference, extension.DigestOf(otherContent))})

	installed := cluster.ExtensionState(t, artifacts)

	// Both products are ready and both pages are served before the deletion.
	requireReady(t, installed, page.ComponentName)
	requireReady(t, installed, "sample")
	shell.Use(installed)
	page.Read(t, shell, owner, storage.PageStorage)
	requirePage(t, installed.Registry().Pages(), otherPage, true)

	// The installed storage component registered its page with the kernel: the
	// Provider is the kernel object the registry manager writes.
	if spec := cluster.ProviderSpecOf(t, page.ComponentName); spec.ComponentRef != page.ComponentName {
		t.Fatalf("storage registration = %+v, want componentRef %q", spec, page.ComponentName)
	}
	uid := cluster.ComponentUID(t, page.ComponentName)

	// Delete the component through the API server, then let the install pass
	// release the finalizer and read the result in the same round.
	cluster.DeleteComponent(t, page.ComponentName)
	removed := cluster.ExtensionState(t, artifacts)
	shell.Use(removed)

	if _, found := removed.Component(page.ComponentName); found {
		t.Fatal("the install pass still reports the deleted storage component")
	}
	requirePage(t, removed.Registry().Pages(), storage.PageStorage, false)
	requirePage(t, removed.Registry().Pages(), otherPage, true)
	requireReady(t, removed, "sample")

	// The page entry answers not_found through the control-plane API, not only
	// an absent registry contribution.
	status, body := shell.Call(t, http.MethodGet, "/api/v1/pages/"+storage.PageStorage, nil, owner)
	if status == http.StatusOK {
		t.Fatalf("read the uninstalled page = %d %v, want an absent page", status, body)
	}
	if failure, ok := body["error"].(map[string]any); !ok || harness.String(failure, "code") != "not_found" {
		t.Fatalf("read the uninstalled page = %d %v, want not_found", status, body)
	}

	// The registration is cleared: the kernel keeps the Provider object but
	// withdraws the capability fields the registry manager wrote.
	if spec := cluster.ProviderSpecOf(t, page.ComponentName); spec.ComponentRef != "" || len(spec.Capabilities) != 0 {
		t.Fatalf("storage registration = %+v, want it cleared", spec)
	}

	// No residual manifest exists for the deleted UID, and therefore no
	// residual entry can be decoded from it. The two facts are asserted apart:
	// the manifest object is absent, then the decoded entry list is empty.
	ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
	defer cancel()
	manifests := cluster.Direct(t, "", "v1", "ConfigMap", api.SystemNamespace)
	if _, err := manifests.Get(ctx, extension.ResidualName(types.UID(uid)), metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("the deleted component left a residual manifest (err = %v)", err)
	}
	if residuals := cluster.Residuals(t, uid); len(residuals) != 0 {
		t.Fatalf("the residual manifest decodes entries for the deleted UID: %+v", residuals)
	}

	// Deleting a page-only component changes neither the kernel's kind set nor
	// its writer table.
	if !reflect.DeepEqual(api.Kinds(), kindsBefore) {
		t.Fatalf("the kernel kind set changed: %v, want %v", api.Kinds(), kindsBefore)
	}
	if !reflect.DeepEqual(write.OwnedKinds(), writersBefore) {
		t.Fatalf("the writer table changed: %v, want %v", write.OwnedKinds(), writersBefore)
	}

	// The API server completed the deletion: the component object is gone.
	resource := cluster.Dynamic.Resource(cluster.GVR(t, "v1beta1", "SystemComponent"))
	if _, err := resource.Get(ctx, page.ComponentName, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("the deleted component object still exists (err = %v)", err)
	}
}

// requireReady requires one component in the installation to be ready.
func requireReady(t *testing.T, installation *extension.Installation, name string) {
	t.Helper()
	result, found := installation.Component(name)
	if !found {
		t.Fatalf("component %q is not in the install set", name)
	}
	if result.Phase != extension.PhaseReady {
		t.Fatalf("component %q = %q/%q, want %q", name, result.Phase, result.Reason, extension.PhaseReady)
	}
}

// requirePage requires one page to be served or withheld.
func requirePage(t *testing.T, served []extension.Page, id string, want bool) {
	t.Helper()
	present := false
	for _, page := range served {
		if page.ID == id {
			present = true
			break
		}
	}
	if present != want {
		t.Fatalf("page %q served = %t, want %t (pages = %+v)", id, present, want, served)
	}
}
