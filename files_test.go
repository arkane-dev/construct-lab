package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileServer(t *testing.T) {
	a := testApp(t)
	lib := t.TempDir()
	s := a.settings.Load()
	s.LibraryPath = lib
	_ = a.settings.Save(s)
	_ = os.MkdirAll(filepath.Join(lib, "papers", "yao2023react"), 0o755)
	_ = os.WriteFile(filepath.Join(lib, "papers", "yao2023react", "original.pdf"), []byte("%PDF-1.7 test"), 0o644)
	_ = os.WriteFile(filepath.Join(lib, "library.db"), []byte("secret"), 0o644)

	srv := fileServer{app: a}
	get := func(path string) (int, string) {
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w.Code, w.Body.String()
	}
	if code, body := get("/library-files/yao2023react/original.pdf"); code != 200 || !strings.HasPrefix(body, "%PDF") {
		t.Fatalf("pdf: %d %q", code, body)
	}
	for _, bad := range []string{
		"/library-files/../library.db",
		"/library-files/yao2023react/../../library.db",
		"/library-files/..%2Flibrary.db/original.pdf",
		"/library-files/yao2023react/other.txt",
		"/library-files/missing/original.pdf",
		"/elsewhere/original.pdf",
	} {
		if code, _ := get(bad); code != 404 {
			t.Errorf("%s: got %d, want 404", bad, code)
		}
	}
}

func TestEnsureID(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, projectFile), []byte("name = \"Old\"\ncreated = \"2026-01-01T00:00:00Z\"\nversion = 1\n"), 0o644)
	a := testApp(t)
	p, err := a.OpenProject(dir)
	if err != nil || len(p.Meta.ID) != 16 {
		t.Fatalf("%+v %v", p, err)
	}
	again, _ := a.OpenProject(dir)
	if again.Meta.ID != p.Meta.ID {
		t.Errorf("the id must be saved: %s then %s", p.Meta.ID, again.Meta.ID)
	}
}
