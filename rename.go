package main

// The app was called Research Companion before its first release. Its folders move to the new
// name the first time Construct Lab starts, so settings, the service and its caches carry over.

import (
	"os"
	"path/filepath"
)

const oldAppName = "research-companion"

// moveOld renames old to new when new doesn't exist yet and old does.
func moveOld(old, new string) {
	if _, err := os.Stat(new); err == nil {
		return
	}
	if info, err := os.Stat(old); err != nil || !info.IsDir() {
		return
	}
	_ = os.MkdirAll(filepath.Dir(new), 0o755)
	_ = os.Rename(old, new)
}

// migrateAppDirs moves the settings folder and the data folder to the new name.
func migrateAppDirs() {
	if dir, err := os.UserConfigDir(); err == nil {
		moveOld(filepath.Join(dir, oldAppName), filepath.Join(dir, appName))
	}
	if d, err := dataDir(); err == nil {
		moveOld(filepath.Join(filepath.Dir(d), oldAppName), d)
	}
}

// projectStateDir is the app's folder inside a project's .git: per-computer state that
// stays out of commits. A project opened by Research Companion has it under the old name.
func projectStateDir(project string) string {
	dir := filepath.Join(project, ".git", appName)
	moveOld(filepath.Join(project, ".git", oldAppName), dir)
	return dir
}
