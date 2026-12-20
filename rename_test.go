package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMoveOld(t *testing.T) {
	d := t.TempDir()
	old, new := filepath.Join(d, "old"), filepath.Join(d, "sub", "new")
	os.MkdirAll(old, 0o755)
	os.WriteFile(filepath.Join(old, "settings.json"), []byte("{}"), 0o644)
	moveOld(old, new)
	if _, err := os.Stat(filepath.Join(new, "settings.json")); err != nil {
		t.Fatal("not moved")
	}
	// Items move one by one. One the new folder has already stays, in both places.
	os.MkdirAll(filepath.Join(old, "tectonic"), 0o755)
	os.WriteFile(filepath.Join(old, "settings.json"), []byte("old"), 0o644)
	moveOld(old, new)
	if _, err := os.Stat(filepath.Join(new, "tectonic")); err != nil {
		t.Fatal("a missing item wasn't moved")
	}
	if b, _ := os.ReadFile(filepath.Join(new, "settings.json")); string(b) != "{}" {
		t.Fatal("an old item replaced a new one")
	}
	if _, err := os.Stat(filepath.Join(old, "settings.json")); err != nil {
		t.Fatal("the old copy of a kept item was lost")
	}
}

func TestProjectStateDir(t *testing.T) {
	p := t.TempDir()
	os.MkdirAll(filepath.Join(p, ".git", oldAppName), 0o755)
	os.WriteFile(filepath.Join(p, ".git", oldAppName, "prereg.json"), []byte("{}"), 0o644)
	dir := projectStateDir(p)
	if filepath.Base(dir) != appName {
		t.Fatal(dir)
	}
	if _, err := os.Stat(filepath.Join(dir, "prereg.json")); err != nil {
		t.Fatal("state not carried over")
	}
}
