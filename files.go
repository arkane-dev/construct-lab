package main

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// Files the webview needs that aren't part of the app: library PDFs for the reader, run
// artifacts, and the paper's built PDF.
// Wails sends any request its embedded assets don't hold to this handler.
//
//	GET /library-files/<key>/original.pdf

var paperKey = regexp.MustCompile(`^[a-z0-9]+$`)

type fileServer struct{ app *App }

func (f fileServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if rest, ok := strings.CutPrefix(r.URL.Path, "/run-artifacts/"); ok && r.Method == http.MethodGet {
		// /run-artifacts/<run id>/<path>: figures and files a run logged, from the open project.
		runID, rel, _ := strings.Cut(rest, "/")
		if path, ok := f.app.artifactFile(runID, rel); ok {
			w.Header().Set("Cache-Control", "no-cache")
			// Shown in the page, never run there: no scripts from an artifact's HTML or SVG.
			w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self' data:; style-src 'unsafe-inline'; sandbox")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			http.ServeFile(w, r, path)
			return
		}
		http.NotFound(w, r)
		return
	}
	if rest, ok := strings.CutPrefix(r.URL.Path, "/paper-files/"); ok && r.Method == http.MethodGet {
		// /paper-files/<path>: a built PDF, for the Paper view's preview.
		if path, ok := f.app.paperFile(rest); ok {
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("Content-Type", "application/pdf")
			http.ServeFile(w, r, path)
			return
		}
		http.NotFound(w, r)
		return
	}
	rest, ok := strings.CutPrefix(r.URL.Path, "/library-files/")
	if !ok || r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	key, name, _ := strings.Cut(rest, "/")
	// Only known names, and keys of the form the library makes, so no path can escape it.
	if !paperKey.MatchString(key) || (name != "original.pdf" && name != "content.md") {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(f.app.libraryRoot(), "papers", key, name)
	if _, err := os.Stat(path); err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, path)
}

// PickFiles asks for one or more files. pattern is like "*.pdf" or "*.bib;*.bibtex".
func (a *App) PickFiles(title, label, pattern string) ([]string, error) {
	return wruntime.OpenMultipleFilesDialog(a.ctx, wruntime.OpenDialogOptions{
		Title:   title,
		Filters: []wruntime.FileFilter{{DisplayName: label, Pattern: pattern}},
	})
}

// SaveText asks where to save, then writes text there. Returns the path, or "" if cancelled.
func (a *App) SaveText(title, defaultName, text string) (string, error) {
	path, err := wruntime.SaveFileDialog(a.ctx, wruntime.SaveDialogOptions{Title: title, DefaultFilename: defaultName})
	if err != nil || path == "" {
		return "", err
	}
	return path, os.WriteFile(path, []byte(text), 0o644)
}
