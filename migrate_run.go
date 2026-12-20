//go:build !bindings

package main

// startMigration moves folders from the old app name. Wails builds the app with the
// bindings tag and runs it to write the frontend bindings: that run moves nothing.
func startMigration() { migrateAppDirs() }
