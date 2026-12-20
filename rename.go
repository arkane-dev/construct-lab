package main

// The app was called Research Companion before its first release. Its folders move to the new
// name the first time Construct Lab starts, so settings, the service and its caches carry over.

import (
	"os"
	"path/filepath"
)

const oldAppName = "research-companion"

// moveOld moves what's in old into new, item by item, and removes old once it's empty. An
// item new already has stays as it is, and so does the old copy of it.
func moveOld(old, new string) {
	items, err := os.ReadDir(old)
	if err != nil {
		return
	}
	if err := os.MkdirAll(new, 0o755); err != nil {
		return
	}
	for _, it := range items {
		to := filepath.Join(new, it.Name())
		if _, err := os.Lstat(to); err == nil {
			continue
		}
		_ = os.Rename(filepath.Join(old, it.Name()), to)
	}
	_ = os.Remove(old) // only succeeds when nothing was left behind
}

// migrateAppDirs moves the settings folder and the data folder to the new name.
func migrateAppDirs() {
	if dir, err := os.UserConfigDir(); err == nil {
		moveOld(filepath.Join(dir, oldAppName), filepath.Join(dir, appName))
	}
	if d, err := dataDir(); err == nil {
		old := filepath.Join(filepath.Dir(d), oldAppName)
		moveOld(old, d)
		// The Python service's environment is rebuilt when it's missing, so an old copy of it
		// that couldn't move (the new folder has its own) is only taking up room.
		if _, err := os.Stat(filepath.Join(d, "sidecar")); err == nil {
			_ = os.RemoveAll(filepath.Join(old, "sidecar"))
			_ = os.Remove(old)
		}
	}
}

// projectStateDir is the app's folder inside a project's .git: per-computer state that
// stays out of commits. A project opened by Research Companion has it under the old name.
func projectStateDir(project string) string {
	dir := filepath.Join(project, ".git", appName)
	moveOld(filepath.Join(project, ".git", oldAppName), dir)
	return dir
}
