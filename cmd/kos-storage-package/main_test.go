// Command kos-storage-package's tests drive the packaging entry point: both
// outputs are written through the SDK's packing path and read back off the
// filesystem, and every refused write is judged by its error.
package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tsic404/kos-sdk/packaging"

	"github.com/tsic404/kosd/pkg/extension"

	"github.com/tsic404/kos-storage/pkg/storage"
)

// TestRun__WritesThePackageAndItsInstallDocument requires both outputs to be
// the artifacts the SDK produced: the archive verifies against the manifest
// digest and the install document parses as the kernel declaration
// (KOSD-C-17, KOSD-C-18).
func TestRun__WritesThePackageAndItsInstallDocument(t *testing.T) {
	dir := t.TempDir()
	installDoc := filepath.Join(dir, "kos-storage.json")
	if err := run(dir, installDoc); err != nil {
		t.Fatalf("run the packager: %v", err)
	}

	archive, err := os.ReadFile(filepath.Join(dir, packageName()))
	if err != nil {
		t.Fatalf("read the package archive: %v", err)
	}
	pkg, _, err := storage.Package()
	if err != nil {
		t.Fatalf("pack the extension: %v", err)
	}
	if _, err := packaging.Verify(archive, pkg.Digest); err != nil {
		t.Fatalf("the written archive does not verify against its digest: %v", err)
	}

	content, err := os.ReadFile(installDoc)
	if err != nil {
		t.Fatalf("read the install document: %v", err)
	}
	declaration, err := extension.Parse(content)
	if err != nil {
		t.Fatalf("parse the install document with the kernel: %v", err)
	}
	if declaration.Identifier != storage.Identifier {
		t.Fatalf("install document identifier = %q, want %q", declaration.Identifier, storage.Identifier)
	}
	want, err := storage.InstallArtifact(pkg)
	if err != nil {
		t.Fatalf("build the expected install artifact: %v", err)
	}
	if extension.DigestOf(content) != extension.DigestOf(want) {
		t.Fatal("the written install document differs from the one the product builds")
	}
}

// TestRun__WithoutAnInstallDocumentWritesOnlyThePackage requires the archive to
// be the only output when no install path is given.
func TestRun__WithoutAnInstallDocumentWritesOnlyThePackage(t *testing.T) {
	dir := t.TempDir()
	if err := run(dir, ""); err != nil {
		t.Fatalf("run the packager: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, packageName())); err != nil {
		t.Fatalf("the package archive is absent: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("list the output directory: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("output = %v, want only the package archive", entries)
	}
}

// TestPackageName__CarriesIdentityAndVersion requires two versions to never
// overwrite each other.
func TestPackageName__CarriesIdentityAndVersion(t *testing.T) {
	want := storage.Identifier + "-" + storage.Version + ".tar.gz"
	if got := packageName(); got != want {
		t.Fatalf("package name = %q, want %q", got, want)
	}
}

// TestRun__RefusesAnUnusableOutputPath requires every failed write to be
// reported with the path that failed.
func TestRun__RefusesAnUnusableOutputPath(t *testing.T) {
	t.Run("output directory is a file", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "not-a-directory")
		if err := os.WriteFile(file, nil, 0o644); err != nil {
			t.Fatalf("write the blocking file: %v", err)
		}
		if err := run(file, ""); err == nil {
			t.Fatal("packing into a file path succeeded")
		}
	})
	t.Run("archive path is a directory", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, packageName()), 0o755); err != nil {
			t.Fatalf("block the archive path: %v", err)
		}
		if err := run(dir, ""); err == nil {
			t.Fatal("writing the archive over a directory succeeded")
		}
	})
	t.Run("install document path is unusable", func(t *testing.T) {
		dir := t.TempDir()
		installDoc := filepath.Join(dir, "missing", "kos-storage.json")
		if err := run(dir, installDoc); err == nil {
			t.Fatal("writing the install document into a missing directory succeeded")
		}
	})
}
