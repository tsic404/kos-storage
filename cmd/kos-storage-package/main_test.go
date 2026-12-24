// Command kos-storage-package's tests drive the packaging entry point: both
// outputs are written through the SDK's packing path and read back off the
// filesystem, and every refused write is judged by its error.
package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsic404/kos-sdk/packaging"

	"github.com/tsic404/kosd/pkg/extension"

	"github.com/tsic404/kos-storage/pkg/storage"
)

// TestRun__WritesThePackageAndItsInstallDocument requires every output to be
// the artifact the SDK produced: the archive verifies against the manifest
// digest, the digest sidecar carries that same value and the install document
// parses as the kernel declaration (KOSD-C-17, KOSD-C-18).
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
	sidecar, err := os.ReadFile(filepath.Join(dir, packageName()+".digest"))
	if err != nil {
		t.Fatalf("read the digest sidecar: %v", err)
	}
	if string(sidecar) != pkg.Digest.String()+"\n" {
		t.Fatalf("digest sidecar = %q, want %q", sidecar, pkg.Digest.String()+"\n")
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

// TestRun__WithoutAnInstallDocumentWritesThePackageAndDigest requires the
// archive and its digest sidecar to be the only outputs when no install path is
// given.
func TestRun__WithoutAnInstallDocumentWritesThePackageAndDigest(t *testing.T) {
	dir := t.TempDir()
	if err := run(dir, ""); err != nil {
		t.Fatalf("run the packager: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, packageName())); err != nil {
		t.Fatalf("the package archive is absent: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, packageName()+".digest")); err != nil {
		t.Fatalf("the digest sidecar is absent: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("list the output directory: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("output = %v, want only the package archive and its digest", entries)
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
	t.Run("digest path is a directory", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, packageName()+".digest"), 0o755); err != nil {
			t.Fatalf("block the digest path: %v", err)
		}
		if err := run(dir, ""); err == nil {
			t.Fatal("writing the digest over a directory succeeded")
		}
	})
}

// TestRun__RefusesAnInstallDocumentPathThatConflictsWithOutputs keeps the
// install document from overwriting the archive or its digest sidecar when
// both targets resolve to the same file. Equivalent spellings (dot and parent
// segments, symlinked directory) must be refused before any output is written
// so a refused run leaves no partial package (KOSD-C-17).
func TestRun__RefusesAnInstallDocumentPathThatConflictsWithOutputs(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(dir string) (outDir, installDoc string, err error)
	}{
		{
			name: "archive path",
			setup: func(dir string) (string, string, error) {
				return dir, filepath.Join(dir, packageName()), nil
			},
		},
		{
			name: "digest path",
			setup: func(dir string) (string, string, error) {
				return dir, filepath.Join(dir, packageName()+".digest"), nil
			},
		},
		{
			name: "digest path with dot segment",
			setup: func(dir string) (string, string, error) {
				return dir, dir + string(os.PathSeparator) + "." + string(os.PathSeparator) + packageName() + ".digest", nil
			},
		},
		{
			name: "archive path with parent segment",
			setup: func(dir string) (string, string, error) {
				nested := filepath.Join(dir, "nested")
				if err := os.Mkdir(nested, 0o755); err != nil {
					return "", "", err
				}
				return dir, nested + string(os.PathSeparator) + ".." + string(os.PathSeparator) + packageName(), nil
			},
		},
		{
			name: "digest path through symlinked directory",
			setup: func(dir string) (string, string, error) {
				linkParent := t.TempDir()
				link := filepath.Join(linkParent, "linked")
				if err := os.Symlink(dir, link); err != nil {
					return "", "", err
				}
				return dir, filepath.Join(link, packageName()+".digest"), nil
			},
		},
		{
			// A symlinked parent whose child directory does not exist yet is
			// only equivalent after outDir is created; the check must still
			// see the collision before the archive is written.
			name: "archive path through symlinked parent with missing child",
			setup: func(dir string) (string, string, error) {
				target := filepath.Join(dir, "y")
				if err := os.MkdirAll(target, 0o755); err != nil {
					return "", "", err
				}
				link := filepath.Join(dir, "s")
				if err := os.Symlink(target, link); err != nil {
					return "", "", err
				}
				return filepath.Join(link, "deep"), filepath.Join(target, "deep", packageName()), nil
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			outDir, installDoc, err := tc.setup(dir)
			if err != nil {
				t.Fatalf("prepare output paths: %v", err)
			}
			err = run(outDir, installDoc)
			if err == nil {
				t.Fatalf("run accepted install document %q that collides with a package output", installDoc)
			}
			if !strings.Contains(err.Error(), "conflicts with") {
				t.Fatalf("error = %q, want it to name the output conflict", err)
			}
			for _, output := range []string{packageName(), packageName() + ".digest"} {
				if _, err := os.Stat(filepath.Join(outDir, output)); !os.IsNotExist(err) {
					t.Fatalf("a refused run wrote %s, want no package output", output)
				}
			}
		})
	}
}

// TestRun__RefusesAnInstallDocumentSymlinkToPackageOutput keeps an install
// document path that is a symlink to the archive from overwriting the archive
// and digest once the package outputs exist.
func TestRun__RefusesAnInstallDocumentSymlinkToPackageOutput(t *testing.T) {
	dir := t.TempDir()
	outDir := filepath.Join(dir, "dist")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("create output directory: %v", err)
	}
	installDoc := filepath.Join(dir, "doc.json")
	if err := os.Symlink(filepath.Join(outDir, packageName()), installDoc); err != nil {
		t.Fatalf("link the install document to the archive: %v", err)
	}

	err := run(outDir, installDoc)
	if err == nil {
		t.Fatal("run accepted an install document symlink to the package archive")
	}
	if !strings.Contains(err.Error(), "conflicts with") {
		t.Fatalf("error = %q, want it to name the output conflict", err)
	}

	pkg, archive, err := storage.Package()
	if err != nil {
		t.Fatalf("pack the extension: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(outDir, packageName()))
	if err != nil {
		t.Fatalf("read the archive: %v", err)
	}
	if !bytes.Equal(got, archive) {
		t.Fatal("the archive was overwritten by the install document")
	}
	sidecar, err := os.ReadFile(filepath.Join(outDir, packageName()+".digest"))
	if err != nil {
		t.Fatalf("read the digest sidecar: %v", err)
	}
	if string(sidecar) != pkg.Digest.String()+"\n" {
		t.Fatalf("digest sidecar = %q, want %q", sidecar, pkg.Digest.String()+"\n")
	}
}
