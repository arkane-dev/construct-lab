package main

import (
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// Every Python file of the service is in the binary. The embed list names each package, so a
// new package left off it would fail only when the app starts the service.
func TestSidecarEmbedsEveryPackage(t *testing.T) {
	err := filepath.WalkDir("sidecar/src/rc_sidecar", func(path string, d fs.DirEntry, err error) error {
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
