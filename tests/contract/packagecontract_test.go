// Package packagecontract drives the artifact this repository ships through the
// kernel's in-process install evaluation: one declaration document produced by
// the product, installed as a component, disabled, held open for deletion,
// removed and installed again. It is a package contract, not a formal
// installation of a distribution; the runtime installation stays an
// independent acceptance entry.
package packagecontract

import (
	"context"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/tsic404/kosd/api/v1beta1"
	"github.com/tsic404/kosd/pkg/controlplane"
	"github.com/tsic404/kosd/pkg/extension"
	"github.com/tsic404/kosd/pkg/identity"
	"github.com/tsic404/kosd/pkg/pages"
	"github.com/tsic404/kosd/pkg/write"

	"github.com/tsic404/kos-storage/pkg/storage"
)

var (
	// owner is the account the contract reads with.
	owner = identity.Session{Username: "owner", Role: write.RoleOwner}
	// order is the fixed install and read moment.
	order = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
)

// fixedReadings answers every declared item with one present value, so the
// contract can read the page and judge its items without the product's cluster
// readers. The value shapes themselves are covered by the product's unit tests.
type fixedReadings struct{}

// Read implements pages.Readings.
func (fixedReadings) Read(context.Context, identity.Session, extension.PageItem) (pages.Reading, *controlplane.Error) {
	return pages.Reading{Value: map[string]any{"available": true}, ObservedAt: order}, nil
}

// declaredItems are the display items the storage page declares, with the
// source type each item reads (STORAGE-C-1, STORAGE-C-82).
var declaredItems = map[string]string{
	storage.ItemDevicesAndPolicies: extension.PageSourceObject,
	storage.ItemVolumes:            extension.PageSourceObject,
	storage.ItemUsage:              extension.PageSourceMetric,
	storage.ItemBackups:            extension.PageSourceObject,
	storage.ItemDeletion:           extension.PageSourceObject,
	storage.ItemMigration:          extension.PageSourceObject,
}

// declaredActions are the two entries the page offers (STORAGE-C-1,
// STORAGE-C-81).
var declaredActions = []string{storage.ActionDeleteVolume, storage.ActionStartMigration}

// forbiddenEntries are the writes the page must never offer: the acceptance
// case excluded manual rollback, backup, snapshot, restore and drill entries
// (STORAGE-TC-171, STORAGE-TC-172).
var forbiddenEntries = []string{"rollback", "backup", "snapshot", "restore", "drill"}

// TestLifecycle__BuiltPackageInstallsWithdrawsAndReinstallsTheStoragePage
// installs the declaration document this repository builds, withdraws it and
// installs the same artifact again. The page and its two entries appear with
// the component, survive as long as a deletion is held open, disappear when the
// component is disabled or gone, and the other product keeps its page and the
// kernel keeps its object model throughout (KOSD-AC-72, KOSD-C-17, KOSD-C-28,
// KOSD-C-29).
func TestLifecycle__BuiltPackageInstallsWithdrawsAndReinstallsTheStoragePage(t *testing.T) {
	product := storageRequest(t)
	other := otherRequest(t)

	// The pre-install registry is the reference the withdrawal must return to:
	// it is captured before the storage component is ever installed, so the
	// comparison below proves the contributions it added are gone rather than
	// comparing two evaluations that both lack it.
	baseline := install(t, other)

	// Installed: the component is ready, and the page is listed and readable
	// with exactly the declared items and entries, next to the other product.
	installed := install(t, product, other)
	requirePhase(t, installed, componentStorage, extension.PhaseReady, "")
	installedResult := componentNamed(t, installed, componentStorage)
	if !installedResult.HasVerifiedPackage || !installedResult.HasMetDependencies ||
		len(installedResult.Problems) != 0 {
		t.Fatalf("installed component = %+v, want a verified package with met dependencies", installedResult)
	}
	installedShell := shellOf(installed.Registry)
	installedItems := readStoragePage(t, installedShell)
	if len(installed.Registry.ObjectClasses()) != 0 {
		t.Fatalf("a page-only product declares object classes: %+v", installed.Registry.ObjectClasses())
	}
	if len(installed.Registry.Controllers()) != 0 {
		t.Fatalf("a page-only product declares controllers: %+v", installed.Registry.Controllers())
	}
	requireOtherPageServed(t, installedShell)

	// Disabled: the declared contributions are withdrawn and the registry is
	// exactly the pre-install one, so no storage page, class, writer or setting
	// survives the withdrawal (KOSD-C-28).
	disabledRequest := product
	disabledRequest.IsDisabled = true
	disabled := install(t, disabledRequest, other)
	requirePhase(t, disabled, componentStorage, extension.PhaseDisabled, extension.ReasonDisabled)
	requireRegistryEquals(t, baseline.Registry, disabled.Registry)
	disabledShell := shellOf(disabled.Registry)
	requireStoragePageAbsent(t, disabledShell)
	requireOtherPageServed(t, disabledShell)

	// Held deletion: the kernel keeps the contributions of a terminating
	// component served until nothing depends on it, and reports the retention
	// the declaration asked for (KOSD-C-29).
	terminatingRequest := product
	terminatingRequest.IsTerminating = true
	held := install(t, terminatingRequest, other)
	requirePhase(t, held, componentStorage, extension.PhaseTerminating, extension.ReasonTerminating)
	if _, found := summaryByID(t, shellOf(held.Registry).List(owner), storage.PageStorage); !found {
		t.Fatal("a held deletion withdrew the page before the component was released")
	}
	heldRetention := componentNamed(t, held, componentStorage).Retention
	wantRetention := []extension.Retention{{Resource: "pages", Keep: false}}
	if !reflect.DeepEqual(heldRetention, wantRetention) {
		t.Fatalf("retention = %+v, want the declared %+v", heldRetention, wantRetention)
	}

	// Removed: once the component object is gone from the live request set the
	// registry equals the pre-install one exactly, so everything this product
	// contributed is withdrawn (KOSD-C-28). This half judges the artifact: the
	// same declaration document evaluated without the component. The stateful
	// half — a real API server deleting the component, the finalizer releasing,
	// the page disappearing from the result read afterwards, the registration
	// clearing and the component's UID leaving no residual manifest — is
	// executed in tests/acceptance/component-uninstall/component_uninstall_test.go
	// (make acceptance), because Evaluate is a pure function of the live request
	// set and cannot carry that state itself.
	removed := install(t, other)
	requireRegistryEquals(t, baseline.Registry, removed.Registry)
	removedShell := shellOf(removed.Registry)
	requireStoragePageAbsent(t, removedShell)
	requireOtherPageServed(t, removedShell)

	// Reinstalled: the same artifact restores the same page with the same
	// items and entries.
	reinstalled := install(t, product, other)
	restoredItems := readStoragePage(t, shellOf(reinstalled.Registry))
	if !equalStrings(restoredItems, installedItems) {
		t.Fatalf("restored items = %v, want the installed %v", restoredItems, installedItems)
	}
}

// TestInstall__DigestMismatchRefusesTheArtifact requires an artifact that does
// not match the named digest to install nothing, report the kernel's refusal
// reason, and leave the other product's page alone (KOSD-C-17).
func TestInstall__DigestMismatchRefusesTheArtifact(t *testing.T) {
	broken := storageRequest(t)
	broken.Package.Digest = "sha256:" + strings.Repeat("0", 64)
	assessment := install(t, broken, otherRequest(t))

	result := componentNamed(t, assessment, componentStorage)
	if result.HasVerifiedPackage {
		t.Fatalf("component = %+v, want the unverified package reported", result)
	}
	if result.Phase != extension.PhaseUnavailable || result.Reason != extension.ReasonDigestMismatch {
		t.Fatalf("component = %+v, want %q with %q", result, extension.PhaseUnavailable, extension.ReasonDigestMismatch)
	}
	if strings.TrimSpace(result.Message) == "" {
		t.Fatal("the digest refusal carries no message")
	}
	if pages := assessment.Registry.Pages(); len(pages) != 0 && pageNamed(pages, storage.PageStorage) {
		t.Fatalf("a digest mismatch contributed the storage page: %+v", pages)
	}
	requireOtherPageServed(t, shellOf(assessment.Registry))
}

// readStoragePage lists and reads the storage page, checks every item's source
// and the two entries with their binding, and returns the item identities in
// sorted order.
func readStoragePage(t *testing.T, shell *pages.Service) []string {
	t.Helper()
	summary, found := summaryByID(t, shell.List(owner), storage.PageStorage)
	if !found {
		t.Fatal("the installed component did not contribute the storage page")
	}
	if len(summary.Actions) != len(declaredActions) {
		t.Fatalf("page entries = %+v, want the deletion and migration entries", summary.Actions)
	}
	read, failure := shell.Read(context.Background(), owner, storage.PageStorage)
	if failure != nil {
		t.Fatalf("read the installed storage page: %s", failure.Message)
	}
	presented := make([]string, 0, len(read.Items))
	entries := map[string]pages.Entry{}
	for _, item := range read.Items {
		presented = append(presented, item.ID)
		if want, known := declaredItems[item.ID]; !known {
			t.Fatalf("page item %q is not declared", item.ID)
		} else if item.Source != want {
			t.Fatalf("item %q source = %q, want %q", item.ID, item.Source, want)
		}
		switch item.ID {
		case storage.ItemDeletion:
			entries[item.Action] = requireEntry(t, "the deletion item", item, storage.ActionDeleteVolume,
				http.MethodDelete, "/api/v1/resources/Volume/{name}?namespace={namespace}")
		case storage.ItemMigration:
			entries[item.Action] = requireEntry(t, "the migration item", item, storage.ActionStartMigration,
				http.MethodPost, "/api/v1/resources/VolumeMigration?namespace={namespace}&volume={name}")
		default:
			if item.Action != "" || item.Entry != nil {
				t.Fatalf("item %q offers %+v, want a read-only item", item.ID, item.Entry)
			}
		}
	}
	if len(presented) != len(declaredItems) {
		t.Fatalf("page presents items %v, want the declared set", presented)
	}
	for _, action := range read.Actions {
		entry, declared := entries[action.ID]
		if !declared {
			t.Fatalf("page action %q is not bound to an item, want %v", action.ID, declaredActions)
		}
		if action.Entry != entry {
			t.Fatalf("page action %q = %+v, want the entry the item declares %+v", action.ID, action.Entry, entry)
		}
	}
	for _, id := range declaredActions {
		if _, declared := entries[id]; !declared {
			t.Fatalf("page entries = %v, want %q", read.Actions, id)
		}
	}
	sort.Strings(presented)
	return presented
}

// requireEntry requires one item to be bound to the named action and to carry
// exactly the control-plane write the design names: the method, the resource
// path, the target segment and its query parameters (KOSD-C-12, STORAGE-C-1).
// An equality check is deliberate: a same-prefix resource or a renamed parameter
// such as volume=notvolume would otherwise pass (STORAGE-TC-171, STORAGE-TC-172).
func requireEntry(t *testing.T, label string, item pages.Item, actionID, method, path string) pages.Entry {
	t.Helper()
	if item.Action != actionID {
		t.Fatalf("%s action = %q, want %q", label, item.Action, actionID)
	}
	if item.Entry == nil {
		t.Fatalf("%s carries no entry, want %s %s", label, method, path)
	}
	if item.Entry.Method != method {
		t.Fatalf("%s method = %q, want %q", label, item.Entry.Method, method)
	}
	if item.Entry.Path != path {
		t.Fatalf("%s path = %q, want exactly %q", label, item.Entry.Path, path)
	}
	for _, forbidden := range forbiddenEntries {
		if strings.Contains(strings.ToLower(item.Entry.Path), forbidden) {
			t.Fatalf("%s path = %q, want no %s entry on this page", label, item.Entry.Path, forbidden)
		}
	}
	return *item.Entry
}

// componentStorage is the system component name the contract installs.
const componentStorage = "storage"

// requirePhase requires one component's install outcome.
func requirePhase(t *testing.T, assessment extension.Assessment, name, phase, reason string) {
	t.Helper()
	result := componentNamed(t, assessment, name)
	if result.Phase != phase || result.Reason != reason {
		t.Fatalf("component %q = %+v, want phase %q with reason %q", name, result, phase, reason)
	}
	if result.Health != v1beta1.HealthStateHealthy && phase == extension.PhaseReady {
		t.Fatalf("component %q health = %q, want healthy", name, result.Health)
	}
}

// componentNamed finds one component's install outcome.
func componentNamed(t *testing.T, assessment extension.Assessment, name string) extension.ComponentResult {
	t.Helper()
	for _, result := range assessment.Components {
		if result.Name == name {
			return result
		}
	}
	t.Fatalf("component %q is absent from %+v", name, assessment.Components)
	return extension.ComponentResult{}
}

// requireStoragePageAbsent requires the storage page to be neither listed nor
// readable.
func requireStoragePageAbsent(t *testing.T, shell *pages.Service) {
	t.Helper()
	if _, found := summaryByID(t, shell.List(owner), storage.PageStorage); found {
		t.Fatal("the withdrawn page is still listed")
	}
	if _, failure := shell.Read(context.Background(), owner, storage.PageStorage); failure == nil ||
		failure.Code != controlplane.CodeNotFound {
		t.Fatalf("reading the withdrawn page = %+v, want %q", failure, controlplane.CodeNotFound)
	}
}

// requireOtherPageServed requires the second product's page to survive.
func requireOtherPageServed(t *testing.T, shell *pages.Service) {
	t.Helper()
	if _, found := summaryByID(t, shell.List(owner), otherPage); !found {
		t.Fatal("the storage lifecycle withdrew the other product's page")
	}
}

// requireRegistryEquals requires two registries to carry exactly the same
// contributions, so a withdrawal leaves no residue and takes nothing else with
// it.
func requireRegistryEquals(t *testing.T, want, got *extension.Registry) {
	t.Helper()
	for _, contribution := range []struct {
		name string
		want any
		got  any
	}{
		{name: "pages", want: want.Pages(), got: got.Pages()},
		{name: "object classes", want: want.ObjectClasses(), got: got.ObjectClasses()},
		{name: "controllers", want: want.Controllers(), got: got.Controllers()},
		{name: "extension capabilities", want: want.ExtensionCapabilities(), got: got.ExtensionCapabilities()},
		{name: "capabilities", want: want.Capabilities(), got: got.Capabilities()},
		{name: "settings", want: want.Settings(), got: got.Settings()},
		{name: "catalogue sources", want: want.CatalogueSources(), got: got.CatalogueSources()},
		{name: "discovery adapters", want: want.DiscoveryAdapters(), got: got.DiscoveryAdapters()},
		{name: "diagnostic adapters", want: want.DiagnosticAdapters(), got: got.DiagnosticAdapters()},
		{name: "preferences", want: want.Preferences(), got: got.Preferences()},
	} {
		if !reflect.DeepEqual(contribution.want, contribution.got) {
			t.Fatalf("%s = %+v, want %+v", contribution.name, contribution.got, contribution.want)
		}
	}
}

// pageNamed reports whether one page identity is in the list.
func pageNamed(list []extension.Page, id string) bool {
	for _, page := range list {
		if page.ID == id {
			return true
		}
	}
	return false
}

// shellOf renders the registry's pages for the contract; the fixed readings
// answer every server-source item.
func shellOf(registry *extension.Registry) *pages.Service {
	return pages.New(registry, pages.Config{
		Readings: fixedReadings{},
		Now:      func() time.Time { return order },
	})
}

// summaryByID indexes the page summaries by identity.
func summaryByID(t *testing.T, summaries []pages.Summary, id string) (pages.Summary, bool) {
	t.Helper()
	for _, summary := range summaries {
		if summary.ID == id {
			return summary, true
		}
	}
	return pages.Summary{}, false
}

// install runs the kernel's own install evaluation over the requests.
func install(t *testing.T, requests ...extension.Request) extension.Assessment {
	t.Helper()
	for index := range requests {
		if requests[index].Created.IsZero() {
			requests[index].Created = order.Add(time.Duration(index) * time.Second)
		}
	}
	return extension.Evaluate(requests)
}

// storageRequest builds the install request carrying this repository's own
// artifact: the declaration document the packager writes.
func storageRequest(t *testing.T) extension.Request {
	t.Helper()
	pkg, _, err := storage.Package()
	if err != nil {
		t.Fatalf("pack the storage extension: %v", err)
	}
	content, err := storage.InstallArtifact(pkg)
	if err != nil {
		t.Fatalf("build the storage install artifact: %v", err)
	}
	return extension.Request{
		Name:    componentStorage,
		Created: order,
		Package: &extension.Package{
			Reference: "kos-storage/1.0.0",
			Digest:    extension.DigestOf(content),
			Content:   content,
		},
	}
}

// otherPage is the page the second product contributes.
const otherPage = "sample"

// otherRequest builds the install request of a second product that contributes
// one local-item page, so its survival is attributable to the install path
// rather than to its content.
func otherRequest(t *testing.T) extension.Request {
	t.Helper()
	declaration := extension.Declaration{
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
	content, err := extension.Marshal(declaration)
	if err != nil {
		t.Fatalf("marshal the other product declaration: %v", err)
	}
	return extension.Request{
		Name:    "sample",
		Created: order.Add(-time.Second),
		Package: &extension.Package{
			Reference: "sample/1.0.0",
			Digest:    extension.DigestOf(content),
			Content:   content,
		},
	}
}

// equalStrings compares two sorted string lists.
func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
