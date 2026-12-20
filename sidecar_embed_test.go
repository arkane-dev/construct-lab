package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every Python file of the service is in the binary. The embed list names each package, so a
// new package left off it would fail only when the app starts the service.
func TestSidecarEmbedsEveryPackage(t *testing.T) {
	for _, dir := range []string{"sidecar/src/rc_sidecar", "sidecar/src/cyberpunk_shared"} {
		embedsAll(t, dir)
	}
}

// The shared package is copied in by make shared. A stale copy means a build without make.
func TestSharedCopyIsCurrent(t *testing.T) {
	src := filepath.Join("..", "sharable_assets", "python", "src", "cyberpunk_shared")
	if _, err := os.Stat(src); err != nil {
		t.Skip("sharable_assets isn't next to this repo")
	}
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".py") {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		want, _ := os.ReadFile(path)
		got, err := os.ReadFile(filepath.Join("sidecar", "src", "cyberpunk_shared", rel))
		if err != nil || string(got) != string(want) {
			t.Errorf("sidecar/src/cyberpunk_shared/%s is missing or stale: run make shared", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func embedsAll(t *testing.T, root string) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "__pycache__") {
			return filepath.SkipDir
		}
		if strings.HasSuffix(path, ".py") {
			if _, err := fs.Stat(sidecarFS, filepath.ToSlash(path)); err != nil {
				t.Errorf("%s isn't embedded: add its folder to the go:embed line in sidecar.go", path)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
