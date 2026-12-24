// Command kos-storage-package builds the storage extension artifact: the
// package the SDK's single packing path produces (SDK-C-4) and, on request, the
// declaration document a system component installs (KOSD-C-17).
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/tsic404/kosd/pkg/extension"

	"github.com/tsic404/kos-storage/pkg/storage"
)

func main() {
	outDir := flag.String("out", "dist", "directory the package archive is written to")
	installDoc := flag.String("install-doc", "", "path the kernel install document is written to")
	flag.Parse()
	if err := run(*outDir, *installDoc); err != nil {
		fmt.Fprintln(os.Stderr, "kos-storage-package:", err)
		os.Exit(1)
	}
}

// run packs the manifest, writes the archive and its digest sidecar, and writes
// the install document when a path is given. Because all three are outputs of
// one invocation, an install document target that would overwrite the package
// or its digest is refused.
func run(outDir, installDocPath string) error {
	pkg, archive, err := storage.Package()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return fmt.Errorf("create %s: %w", outDir, err)
	}
	packagePath := filepath.Join(outDir, packageName())
	digestPath := packagePath + ".digest"
	if err := checkDistinctOutputs(installDocPath, packagePath, digestPath); err != nil {
		return err
	}
	if err := os.WriteFile(packagePath, archive, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", packagePath, err)
	}
	if err := os.WriteFile(digestPath, []byte(pkg.Digest.String()+"\n"), 0o644); err != nil {
		return fmt.Errorf("write digest %s: %w", digestPath, err)
	}
	fmt.Printf("package %s\ndigest  %s\n", packagePath, pkg.Digest)

	if installDocPath == "" {
		return nil
	}
	if err := checkInstallDocDoesNotAliasOutput(installDocPath, packagePath, digestPath); err != nil {
		return err
	}
	content, err := storage.InstallArtifact(pkg)
	if err != nil {
		return err
	}
	if err := os.WriteFile(installDocPath, content, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", installDocPath, err)
	}
	fmt.Printf("install %s\ndigest  %s\n", installDocPath, extension.DigestOf(content))
	return nil
}

// checkDistinctOutputs refuses an install document target that resolves to the
// archive or its digest sidecar. It runs after outDir exists so a symlinked
// ancestor resolves for both targets even when the install document's own
// parent directory does not exist yet.
func checkDistinctOutputs(installDocPath, packagePath, digestPath string) error {
	if installDocPath == "" {
		return nil
	}
	for _, output := range []string{packagePath, digestPath} {
		same, err := sameTarget(installDocPath, output)
		if err != nil {
			return fmt.Errorf("compare install document %s with package output %s: %w", installDocPath, output, err)
		}
		if same {
			return fmt.Errorf("install document path %s conflicts with package output %s", installDocPath, output)
		}
	}
	return nil
}

// sameTarget compares two targets that may not exist yet. A target whose parent
// directory is absent cannot collide with a package output, whose directory was
// resolved before this check.
func sameTarget(left, right string) (bool, error) {
	leftParent, err := resolvedParent(left)
	if err != nil {
		return false, err
	}
	rightParent, err := resolvedParent(right)
	if err != nil {
		return false, err
	}
	if leftParent == "" || rightParent == "" {
		return false, nil
	}
	return leftParent == rightParent && filepath.Base(left) == filepath.Base(right), nil
}

// resolvedParent returns the symlink-free absolute parent directory, or an empty
// string when the directory does not exist yet.
func resolvedParent(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(absolute))
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	return parent, nil
}

// checkInstallDocDoesNotAliasOutput catches links, including dangling symlinks,
// that only resolve once the package outputs exist and therefore escape the
// path comparison above. It runs before the install document is written.
func checkInstallDocDoesNotAliasOutput(installDocPath, packagePath, digestPath string) error {
	installInfo, err := os.Stat(installDocPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("stat install document path %s: %w", installDocPath, err)
	}
	for _, output := range []string{packagePath, digestPath} {
		outputInfo, err := os.Stat(output)
		if err != nil {
			return fmt.Errorf("stat package output %s: %w", output, err)
		}
		if os.SameFile(installInfo, outputInfo) {
			return fmt.Errorf("install document path %s conflicts with package output %s", installDocPath, output)
		}
	}
	return nil
}

// packageName is the artifact's file name: identity and version, so two
// versions never overwrite each other.
func packageName() string {
	return storage.Identifier + "-" + storage.Version + ".tar.gz"
}
