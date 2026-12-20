package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUsesBiber(t *testing.T) {
	for text, want := range map[string]bool{
		`\usepackage{biblatex}`:                                  true,
		`\usepackage[style=authoryear, backend=biber]{biblatex}`: true,
		`\usepackage[backend=bibtex]{biblatex}`:                  false,
		`\usepackage{natbib}`:                                    false,
		`% \usepackage{biblatex}`:                                false,
		`\usepackage{csquotes,biblatex}`:                         true,
		`\usepackage{biblatex-chicago}`:                          true, // loads biblatex, with biber
	} {
		if got := usesBiber(text); got != want {
			t.Errorf("%s: got %v", text, got)
		}
	}
}

func TestBiberFetch(t *testing.T) {
	prog := []byte("#!/bin/sh\necho biber\n")
	archive := tarGz(t, "biber", prog)
	sum := sha256.Sum256(archive)
	// SourceForge sends a redirect to a mirror first.
	mux := http.NewServeMux()
	mux.HandleFunc("/Linux/biber-linux_x86_64.tar.gz/download", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/mirror/biber-linux_x86_64.tar.gz", http.StatusFound)
	})
	mux.HandleFunc("/mirror/biber-linux_x86_64.tar.gz", func(w http.ResponseWriter, r *http.Request) { w.Write(archive) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	dir := t.TempDir()
	f := tectonicFetch{what: "biber", exe: "biber", url: srv.URL + "/Linux/biber-linux_x86_64.tar.gz/download", sum: hex.EncodeToString(sum[:]), dir: dir, client: srv.Client()}
	exe, err := f.run(context.Background())
	if err != nil || filepath.Base(exe) != "biber" {
		t.Fatal(exe, err)
	}
	if b, _ := os.ReadFile(exe); !bytes.Equal(b, prog) {
		t.Fatalf("installed %q", b)
	}
	f.sum = strings.Repeat("0", 64)
	if _, err := f.run(context.Background()); err == nil || !strings.Contains(err.Error(), "the downloaded biber doesn't match") {
		t.Fatalf("bad digest: %v", err)
	}
	// The Windows build is a zip with a ".zip/download" URL.
	z := zipOf(t, "biber.exe", prog)
	zs := sha256.Sum256(z)
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(z) }))
	defer srv2.Close()
	fz := tectonicFetch{what: "biber", exe: "biber.exe", url: srv2.URL + "/Windows/biber-MSWIN64.zip/download", sum: hex.EncodeToString(zs[:]), dir: t.TempDir(), client: srv2.Client()}
	if exe, err := fz.run(context.Background()); err != nil || filepath.Base(exe) != "biber.exe" {
		t.Fatal(exe, err)
	}
}

func TestBiberAssets(t *testing.T) {
	for k, a := range biberAssets {
		if len(a.Sum) != 64 || !strings.Contains(a.Name, "/biber-") {
			t.Errorf("%s: %+v", k, a)
		}
	}
	if !strings.HasPrefix(biberBase, "https://sourceforge.net/") || !strings.Contains(biberBase, "/"+biberVersion+"/") {
		t.Error(biberBase)
	}
}

func TestBiberEnv(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	env := []string{"A=1", "PATH=/usr/bin"}
	if got := biberEnv(env); strings.Join(got, ";") != "A=1;PATH=/usr/bin" {
		t.Fatalf("without the app's biber, PATH changed: %v", got)
	}
	dir, err := biberDir()
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, biberExe()), []byte("x"), 0o755)
	got := biberEnv(env)
	if got[1] != "PATH="+dir+string(os.PathListSeparator)+"/usr/bin" {
		t.Fatalf("got %v", got)
	}
	if st := findBiber(); !st.Ready || st.Source != "app" {
		t.Fatalf("status %+v", st)
	}
}

func TestBiberProblems(t *testing.T) {
	out := "note: Running external tool biber ...\nerror: No such file or directory (os error 2)\n"
	if ps := biberProblems(out, BiberStatus{}); len(ps) != 1 || !strings.Contains(ps[0].Message, "biber isn't set up") {
		t.Fatalf("got %+v", ps)
	}
	if ps := biberProblems("no biber here", BiberStatus{}); len(ps) != 0 {
		t.Fatal(ps)
	}
	blg := "[12] Biber.pm:131> WARN - I didn't find a database entry for 'smith202' (section 0)\n" +
		"[13] Utils.pm:410> ERROR - BibTeX subsystem: /tmp/x/refs.bib_1.utf8, line 4, syntax error: found \"}\"\n"
	ps := blgProblems(blg, func(string) string { return "" })
	if len(ps) != 2 || ps[0].Message != `No entry for "smith202" in the .bib file.` || ps[1].Level != "error" || !strings.HasPrefix(ps[1].Message, "biber: BibTeX subsystem") {
		t.Fatalf("got %+v", ps)
	}
}

func TestDropBiberRerun(t *testing.T) {
	ps := []TexProblem{{Level: "warning", Message: "biblatex: Please (re)run Biber on the file: bl and rerun LaTeX afterwards."}, {Level: "warning", Message: "Empty bibliography"}}
	if got := dropBiberRerun(append([]TexProblem(nil), ps...), false); len(got) != 2 {
		t.Fatal("dropped without a biber run")
	}
	if got := dropBiberRerun(append([]TexProblem(nil), ps...), true); len(got) != 1 || got[0].Message != "Empty bibliography" {
		t.Fatal(got)
	}
}
