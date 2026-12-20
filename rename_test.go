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
	// The new folder wins once it exists.
	os.MkdirAll(old, 0o755)
	moveOld(old, new)
	if _, err := os.Stat(old); err != nil {
		t.Fatal("an old folder was moved over a new one")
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
