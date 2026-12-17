package main

import (
	"context"
	"fmt"
	"strings"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// The Code view tells Go which open files have unsaved edits, so closing the window can ask first.

// SetUnsaved records the files with unsaved edits. The frontend calls it whenever the list changes.
func (a *App) SetUnsaved(paths []string) {
	a.mu.Lock()
	a.unsaved = append([]string(nil), paths...)
	a.mu.Unlock()
}

// closeQuestion is the question to ask before closing, or "" if nothing would be lost.
func closeQuestion(paths []string) string {
	switch {
	case len(paths) == 0:
		return ""
	case len(paths) == 1:
		return fmt.Sprintf("%s has unsaved changes. Quit without saving it?", paths[0])
	case len(paths) <= 5:
		return fmt.Sprintf("These files have unsaved changes:\n\n%s\n\nQuit without saving them?", strings.Join(paths, "\n"))
	default:
		return fmt.Sprintf("%d files have unsaved changes. Quit without saving them?", len(paths))
	}
}

// beforeClose runs when the window is about to close. Returning true keeps it open.
func (a *App) beforeClose(ctx context.Context) bool {
	a.mu.Lock()
	q := closeQuestion(a.unsaved)
	a.mu.Unlock()
	if q == "" {
		return false
	}
	answer, err := wruntime.MessageDialog(ctx, wruntime.MessageDialogOptions{
		Type: wruntime.QuestionDialog, Title: "Unsaved changes", Message: q,
	})
	if err != nil {
		return false // no dialog: don't trap the user in the app
	}
	return answer != "Yes"
}
