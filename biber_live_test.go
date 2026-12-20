package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A live biber build: fetches Tectonic and biber for this platform, then builds a biblatex
// paper. Run with RC_LIVE_BIBER=1, on each platform before a release. It needs the network.
func TestBiberLive(t *testing.T) {
	if os.Getenv("RC_LIVE_BIBER") == "" {
		t.Skip("set RC_LIVE_BIBER=1 to fetch and run biber")
	}
	old := libraryCall
	libraryCall = func(*App, string, string, string) (string, error) { return `{"papers": []}`, nil } // no library here
	defer func() { libraryCall = old }()
	a, root := project(t)
	if st, err := a.SetUpTectonic(); err != nil || !st.Ready {
		t.Fatalf("tectonic: %+v %v", st, err)
	}
	if st, err := a.SetUpBiber(); err != nil || !st.Ready {
		t.Fatalf("biber: %+v %v", st, err)
	}
	dir := filepath.Join(root, "paper")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "refs.bib"), []byte("@article{knuth84,\n  author = {Knuth, Donald E.},\n  title = {Literate Programming},\n  journal = {The Computer Journal},\n  year = {1984},\n  volume = {27},\n  pages = {97--111}\n}\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "main.tex"), []byte("\\documentclass{article}\n\\usepackage[backend=biber]{biblatex}\n\\addbibresource{refs.bib}\n\\begin{document}\nAs \\textcite{knuth84} put it.\n\\printbibliography\n\\end{document}\n"), 0o644)
	res, err := a.BuildPaper(root, "paper/main.tex")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range res.Problems {
		t.Logf("%s %s:%d %s", p.Level, p.File, p.Line, p.Message)
	}
	if !res.OK {
		t.Fatalf("build failed:\n%s", res.Output)
	}
	bbl, err := os.ReadFile(filepath.Join(dir, "build", "main.bbl"))
	if err != nil || !strings.Contains(string(bbl), "knuth84") {
		t.Fatalf("biber made no bibliography: %v\n%s", err, res.Output)
	}
	for _, p := range res.Problems {
		if strings.Contains(strings.ToLower(p.Message), "biber") || strings.Contains(p.Message, "undefined") {
			t.Errorf("problem left: %+v", p)
		}
	}
}
