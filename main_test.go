package main

import (
	"os"
	"testing"
)

// TestMain keeps every test out of the real settings and data folders: they go to a
// temporary home for the whole run. The cache folder stays, so Tectonic keeps its packages.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "construct-lab-test-")
	if err != nil {
		panic(err)
	}
	os.Setenv("XDG_CONFIG_HOME", dir+"/config")
	os.Setenv("XDG_DATA_HOME", dir+"/data")
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
