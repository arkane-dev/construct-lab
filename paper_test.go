package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestTectonicFetch(t *testing.T) {
	prog := []byte("#!/bin/sh\necho tectonic\n")
	archive := tarGz(t, "tectonic-0.17.0/tectonic", prog)
	sum := sha256.Sum256(archive)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(archive) }))
	defer srv.Close()
	dir := t.TempDir()

	// A wrong digest: nothing is installed.
	bad := tectonicFetch{url: srv.URL + "/t.tar.gz", sum: strings.Repeat("0", 64), dir: dir, client: srv.Client()}
	if _, err := bad.run(context.Background()); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("a wrong digest was accepted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "tectonic")); err == nil {
		t.Fatal("a program was installed from a download that failed its check")
	}

	var ticks int
	good := tectonicFetch{url: srv.URL + "/t.tar.gz", sum: hex.EncodeToString(sum[:]), dir: dir, client: srv.Client(),
		progress: func(done, total int64) { ticks++ }}
	exe, err := good.run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(exe)
	if !bytes.Equal(b, prog) || ticks == 0 {
		t.Fatalf("installed %q, %d progress calls", b, ticks)
	}
	if info, _ := os.Stat(exe); runtime.GOOS != "windows" && info.Mode().Perm()&0o100 == 0 {
		t.Fatal("the program isn't executable")
	}

	// Windows releases are zips.
	z := zipOf(t, "tectonic.exe", prog)
	got, err := exeFromArchive(z, true, "tectonic.exe")
	if err != nil || !bytes.Equal(got, prog) {
		t.Fatalf("zip: %q %v", got, err)
	}
}

func TestTectonicAssets(t *testing.T) {
	for k, a := range tectonicAssets {
		if !strings.Contains(a.Name, tectonicVersion) || len(a.Sum) != 64 {
			t.Errorf("%s: %+v", k, a)
		}
	}
}

func TestNewPaper(t *testing.T) {
	a, root := project(t)
	st, err := a.NewPaper(root, "ieeetran", "Trust & agents: 100% of $5_x", "A. Author", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Mains) != 1 || st.Mains[0].Path != "paper/main.tex" || st.Mains[0].PDF != "" {
		t.Fatalf("mains: %+v", st.Mains)
	}
	tex, _ := os.ReadFile(filepath.Join(root, "paper", "main.tex"))
	if !strings.Contains(string(tex), `\title{Trust \& agents: 100\% of \$5\_x}`) || strings.Contains(string(tex), "%%") {
		t.Fatalf("title not filled or escaped:\n%s", tex)
	}
	if _, err := os.Stat(filepath.Join(root, "paper", "refs.bib")); err != nil {
		t.Fatal("no refs.bib")
	}
	if _, err := a.NewPaper(root, "article", "Again", "", ""); err == nil {
		t.Fatal("a second paper overwrote main.tex")
	}
	if _, err := a.NewPaper(root, "nope", "", "", ""); err == nil {
		t.Fatal("an unknown template was accepted")
	}
	// A .tex file without \documentclass isn't a main file.
	os.WriteFile(filepath.Join(root, "paper", "intro.tex"), []byte("% \\documentclass in a comment\n\\section{Intro}\n"), 0o644)
	os.WriteFile(filepath.Join(root, "paper", "alt.tex"), []byte("\\documentclass{article}\n"), 0o644)
	st, _ = a.PaperState(root)
	if len(st.Mains) != 2 || st.Mains[0].Path != "paper/main.tex" || st.Mains[1].Path != "paper/alt.tex" {
		t.Fatalf("mains: %+v", st.Mains)
	}
}

func zipFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	zw.Close()
	p := filepath.Join(t.TempDir(), "template.zip")
	os.WriteFile(p, buf.Bytes(), 0o644)
	return p
}

func TestImportPaperTemplate(t *testing.T) {
	a, root := project(t)
	src := zipFiles(t, map[string]string{
		"jmlr/main.tex":            "\\documentclass{article}\n\\usepackage{jmlr2e}\n",
		"jmlr/jmlr2e.sty":          "% style\n",
		"jmlr/figs/a.txt":          "a",
		"__MACOSX/jmlr/._main.tex": "junk",
		"jmlr/.DS_Store":           "junk",
	})
	imp, err := a.ImportPaperTemplate(root, src, "")
	if err != nil {
		t.Fatal(err)
	}
	want := "paper/figs/a.txt paper/jmlr2e.sty paper/main.tex"
	if strings.Join(imp.Files, " ") != want {
		t.Fatalf("files: %v", imp.Files)
	}
	if len(imp.State.Mains) != 1 || imp.State.Mains[0].Path != "paper/main.tex" {
		t.Fatalf("mains: %+v", imp.State.Mains)
	}
	// The same again: identical files are skipped, nothing to say.
	if imp, err := a.ImportPaperTemplate(root, src, ""); err != nil || len(imp.Files) != 0 {
		t.Fatalf("again: %v %v", imp.Files, err)
	}
	// A clash: nothing is copied, not even the new file.
	os.WriteFile(filepath.Join(root, "paper", "main.tex"), []byte("mine"), 0o644)
	src2 := zipFiles(t, map[string]string{"main.tex": "theirs", "new.sty": "x"})
	if _, err := a.ImportPaperTemplate(root, src2, ""); err == nil || !strings.Contains(err.Error(), "paper/main.tex") {
		t.Fatalf("clash not refused: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "paper", "new.sty")); err == nil {
		t.Fatal("a clash still copied other files")
	}
	if b, _ := os.ReadFile(filepath.Join(root, "paper", "main.tex")); string(b) != "mine" {
		t.Fatal("main.tex was overwritten")
	}
	// A name that climbs out is cleaned to stay inside paper/.
	src3 := zipFiles(t, map[string]string{"../../evil.tex": "x", "ok.tex": "y"})
	if _, err := a.ImportPaperTemplate(root, src3, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "evil.tex")); err == nil {
		t.Fatal("a file escaped paper/")
	}
	// A folder works too.
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "elsarticle-template.tex"), []byte("\\documentclass{elsarticle}\n"), 0o644)
	if imp, err := a.ImportPaperTemplate(root, dir, ""); err != nil || len(imp.Files) != 1 {
		t.Fatalf("folder: %v %v", imp.Files, err)
	}
}

func TestLogProblems(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "paper")
	os.MkdirAll(filepath.Join(dir, "sections"), 0o755)
	for _, f := range []string{"main.tex", "sections/intro.tex"} {
		os.WriteFile(filepath.Join(dir, f), nil, 0o644)
	}
	long := "Package hyperref Warning: Token not allowed in a PDF string (Unicode): removing the token" // wraps below
	log := strings.Join([]string{
		"This is XeTeX",
		"(main.tex",
		"LaTeX2e <2021-11-15> (article.cls",
		"Document Class: article (size10.clo))",
		"(natbib.sty)",
		"(./sections/intro.tex",
		"",
		"LaTeX Warning: Citation `nokey' on page 1 undefined on input line 3.",
		"",
		"LaTeX Font Warning: Font shape `OT1/cmr/m/sc' undefined",
		"",
		")",
		"",
		long[:79],
		long[79:],
		"(hyperref)                removing `math shift' on input line 12.",
		"",
		"Class acmart Warning: No city present for an affiliation.",
		"",
		")",
	}, "\n")
	ps := logProblems(log, projectFileIn(root, dir))
	if len(ps) != 3 {
		t.Fatalf("got %d: %+v", len(ps), ps)
	}
	if ps[0] != (TexProblem{Level: "warning", File: "paper/sections/intro.tex", Line: 3, Message: "Citation `nokey' on page 1 undefined"}) {
		t.Errorf("first: %+v", ps[0])
	}
	if ps[1].File != "paper/main.tex" || ps[1].Line != 12 || !strings.HasPrefix(ps[1].Message, "hyperref: Token not allowed") || !strings.HasSuffix(ps[1].Message, "token removing `math shift'") {
		t.Errorf("second: %+v", ps[1])
	}
	if ps[2].Message != "acmart: No city present for an affiliation." || ps[2].Line != 0 || ps[2].File != "paper/main.tex" {
		t.Errorf("third: %+v", ps[2])
	}
}

func TestBuildMessages(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "paper")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "main.tex"), nil, 0o644)
	os.WriteFile(filepath.Join(dir, "part.tex"), nil, 0o644)
	os.WriteFile(filepath.Join(dir, "refs.bib"), nil, 0o644)
	resolve := projectFileIn(root, dir)
	out := "note: Running TeX ...\nerror: part:2: Undefined control sequence\nerror: main.tex:5: Undefined control sequence\n" +
		"error: part:2: Undefined control sequence\nerror: main.bbl:24: LaTeX Error: Something's wrong--perhaps a missing \\item.\n" +
		"error: article.cls:10: Odd\n"
	ps := stderrProblems(out, resolve)
	blg := "The style file: plainnat.bst\nI found no \\citation commands---while reading file main.aux\n" +
		"Warning--I didn't find a database entry for \"smith2020\"\n" +
		"I was expecting a `,' or a `}'---line 7 of file refs.bib\n :   title = {x}\n"
	ps = tidyProblems(append(ps, blgProblems(blg, resolve)...))
	var got []string
	for _, p := range ps {
		got = append(got, p.Level+"|"+p.File+"|"+strconv.Itoa(p.Line)+"|"+p.Message)
	}
	want := []string{
		"error|paper/part.tex|2|Undefined control sequence",
		"error|paper/main.tex|5|Undefined control sequence",
		"error||0|Odd (in article.cls, line 10)",
		"error|paper/refs.bib|7|BibTeX: I was expecting a `,' or a `}'",
		"warning||0|No entry for \"smith2020\" in the .bib file.",
		"note||0|Nothing is cited yet, so the bibliography is empty.",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// A real build, when a Tectonic is at hand (the spike's, or one on PATH). It needs the
// network or a warm cache, so it's skipped otherwise.
func TestBuildPaperReal(t *testing.T) {
	exe := testTectonic(t)
	if exe == "" {
		t.Skip("no tectonic")
	}
	a, root := project(t)
	if _, err := a.NewPaper(root, "article", "A test", "Me", ""); err != nil {
		t.Fatal(err)
	}
	main := filepath.Join(root, "paper", "main.tex")
	tex, _ := os.ReadFile(main)
	tex = bytes.Replace(tex, []byte(`\section{Method}\label{sec:method}`), []byte("\\section{Method}\\label{sec:method}\nSee~\\cite{nokey} and \\badmacro.\n"), 1)
	os.WriteFile(main, tex, 0o644)
	var notes int
	res, err := buildPaper(exe, root, "paper/main.tex", func(string, int) { notes++ })
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || res.PDF != "paper/build/main.pdf" || res.Mod == 0 {
		t.Fatalf("no PDF: %+v\n%s", res, res.Output)
	}
	var sawErr, sawCite bool
	for _, p := range res.Problems {
		sawErr = sawErr || (p.Level == "error" && p.File == "paper/main.tex" && strings.Contains(p.Message, "Undefined control sequence"))
		sawCite = sawCite || (p.Level == "warning" && p.File == "paper/main.tex" && strings.Contains(p.Message, "nokey") && p.Line > 0)
	}
	if !sawErr || !sawCite {
		t.Fatalf("problems: %+v", res.Problems)
	}
	for _, f := range []string{"main.synctex.gz", "main.aux", "main.log"} {
		if _, err := os.Stat(filepath.Join(root, "paper", "build", f)); err != nil {
			t.Errorf("no %s", f)
		}
	}
	st, _ := a.PaperState(root)
	if st.Mains[0].PDF != "paper/build/main.pdf" {
		t.Fatalf("state: %+v", st.Mains)
	}
	if p, ok := a.paperFile("build/main.pdf"); !ok || !strings.HasSuffix(p, "main.pdf") {
		t.Fatal("the PDF isn't served")
	}
	for _, bad := range []string{"../main.tex", "main.pdf", "../paper/build/main.pdf/../../x.pdf", "a/b/build/main.pdf"} {
		if _, ok := a.paperFile(bad); ok {
			t.Fatalf("served %s", bad)
		}
	}
}

// The setup's first build runs in an empty folder: it must make build/ itself.
func TestWarmTectonic(t *testing.T) {
	exe, err := filepath.Abs(filepath.Join("spike", "bin", "tectonic"))
	if _, serr := os.Stat(exe); err != nil || serr != nil {
		t.Skip("no tectonic")
	}
	if err := warmTectonic(exe, nil); err != nil {
		t.Fatal(err)
	}
}

// testTectonic finds a Tectonic for tests that build: the spike's copy, then PATH. "" if none.
func testTectonic(t *testing.T) string {
	t.Helper()
	exe := filepath.Join("spike", "bin", "tectonic")
	if _, err := os.Stat(exe); err != nil {
		p, err := exec.LookPath("tectonic")
		if err != nil {
			return ""
		}
		exe = p
	}
	exe, _ = filepath.Abs(exe)
	return exe
}

// Templates side by side: each in its own folder of paper/, each its own main file.
func TestTemplateFolders(t *testing.T) {
	a, root := project(t)
	if _, err := a.NewPaper(root, "article", "Mine", "Me", ""); err != nil {
		t.Fatal(err)
	}
	src := zipFiles(t, map[string]string{
		"sn-article-template/sn-article.tex":    "\\documentclass[sn-mathphys-num]{sn-jnl}\n",
		"sn-article-template/sn-jnl.cls":        "% class\n",
		"sn-article-template/bst/sn-nature.bst": "% bst\n",
		"sn-article-template/main.tex":          "\\documentclass{article}\n", // the same name as the paper's own
	})
	imp, err := a.ImportPaperTemplate(root, src, "springer")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(imp.Files, " ") != "paper/springer/bst/sn-nature.bst paper/springer/main.tex paper/springer/sn-article.tex paper/springer/sn-jnl.cls" {
		t.Fatalf("files: %v", imp.Files)
	}
	var got []string
	for _, m := range imp.State.Mains {
		got = append(got, m.Folder+":"+m.Path)
	}
	if strings.Join(got, " ") != ":paper/main.tex springer:paper/springer/main.tex springer:paper/springer/sn-article.tex" {
		t.Fatalf("mains: %v", got)
	}
	// A clash names the folder.
	os.WriteFile(filepath.Join(root, "paper", "springer", "sn-jnl.cls"), []byte("mine"), 0o644)
	if _, err := a.ImportPaperTemplate(root, src, "springer"); err == nil || !strings.Contains(err.Error(), "paper/springer/sn-jnl.cls") {
		t.Fatalf("clash: %v", err)
	}
	for _, bad := range []string{"a/b", "build", ".x", "..", " x"} {
		if _, err := a.ImportPaperTemplate(root, src, bad); err == nil {
			t.Fatalf("folder %q allowed", bad)
		}
	}
	// A built-in template in a folder of its own.
	if _, err := a.NewPaper(root, "ieeetran", "Mine", "Me", "ieee"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "paper", "ieee", "main.tex")); err != nil {
		t.Fatal(err)
	}
	if _, err := a.NewPaper(root, "ieeetran", "Mine", "Me", "ieee"); err == nil || !strings.Contains(err.Error(), "paper/ieee/main.tex") {
		t.Fatalf("again: %v", err)
	}
	// Mains in a folder build; a build folder or a deeper one doesn't.
	if _, err := mainDir(root, "paper/springer/sn-article.tex"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"paper/springer/bst/x.tex", "paper/build/x.tex", "code/x.tex", "paper/springer/sn-jnl.cls"} {
		if _, err := mainDir(root, bad); err == nil {
			t.Fatalf("%s allowed", bad)
		}
	}
}

func TestTexSearchPaths(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "paper")
	for f, body := range map[string]string{
		"main.tex":                   "\\documentclass{article}\n",
		"bst/a.bst":                  "",
		"figures/a.pdf":              "",
		"build/x.sty":                "",
		"springer/sn-article.tex":    "\\documentclass{sn-jnl}\n",
		"springer/bst/sn.bst":        "",
		"springer/styles/deep/x.sty": "",
	} {
		os.MkdirAll(filepath.Dir(filepath.Join(p, f)), 0o755)
		os.WriteFile(filepath.Join(p, f), []byte(body), 0o644)
	}
	rel := func(ps []string) string {
		var out []string
		for _, x := range ps {
			out = append(out, relOf(root, x))
		}
		return strings.Join(out, " ")
	}
	// The top: its style folders, not a template's.
	if got := rel(texSearchPaths(root, p)); got != "paper/bst" {
		t.Fatalf("top: %s", got)
	}
	// A template: its own style folders, then paper/ and the shared style folders.
	if got := rel(texSearchPaths(root, filepath.Join(p, "springer"))); got != "paper/springer/bst paper/springer/styles/deep paper paper/bst" {
		t.Fatalf("springer: %s", got)
	}
}

// tinyPDF builds a one-page PDF to include as a figure.
func tinyPDF(t *testing.T, exe string) []byte {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "a.tex"), []byte("\\documentclass{article}\\pagestyle{empty}\\begin{document}x\\end{document}\n"), 0o644)
	os.MkdirAll(filepath.Join(d, "build"), 0o755)
	if _, _, err := runTectonic(context.Background(), exe, d, "a.tex", nil, false, nil); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(d, "build", "a.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Tectonic leaves EPS figures out and says so only on its output: each is pointed at.
func TestEPSProblems(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "paper")
	os.MkdirAll(filepath.Join(p, "venue"), 0o755)
	os.WriteFile(filepath.Join(p, "venue", "main.tex"), []byte("\\documentclass{article}\n\\begin{document}\n\\input{body}\n%\\includegraphics{no.eps}\n\\end{document}\n"), 0o644)
	os.WriteFile(filepath.Join(p, "body.tex"), []byte("Text.\n\\includegraphics[width=1cm]{figures/old.eps}\n"), 0o644)
	ps := epsProblems(root, "paper/venue/main.tex", true)
	if len(ps) != 1 || ps[0].File != "paper/body.tex" || ps[0].Line != 2 || ps[0].Level != "error" || !strings.Contains(ps[0].Message, "figures/old.eps stopped the PDF") {
		t.Fatalf("%+v", ps)
	}
	if ghostscript() == "" {
		t.Skip("no Ghostscript")
	}
	os.MkdirAll(filepath.Join(p, "figures"), 0o755)
	os.WriteFile(filepath.Join(p, "figures", "old.eps"), []byte("%!PS-Adobe-3.0 EPSF-3.0\n%%BoundingBox: 0 0 20 20\n0 0 moveto 20 20 lineto stroke\nshowpage\n"), 0o644)
	res, err := (&App{}).convertEPSAt(root, "paper/venue/main.tex")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res.Converted, " ") != "paper/figures/old.pdf" || strings.Join(res.Edited, " ") != "paper/body.tex" {
		t.Fatalf("%+v", res)
	}
	b, _ := os.ReadFile(filepath.Join(p, "body.tex"))
	if string(b) != "Text.\n\\includegraphics[width=1cm]{figures/old.pdf}\n" {
		t.Fatalf("body: %q", b)
	}
	if m, _ := os.ReadFile(filepath.Join(p, "venue", "main.tex")); !strings.Contains(string(m), "%\\includegraphics{no.eps}") {
		t.Fatal("a commented include was changed")
	}
	if pdf, _ := os.ReadFile(filepath.Join(p, "figures", "old.pdf")); !bytes.HasPrefix(pdf, []byte("%PDF")) {
		t.Fatal("not a PDF")
	}
}

// A template in its own folder builds with text, figures and references shared at the top
// of paper/, and a BibTeX style kept in a subfolder, as Springer Nature's template does.
func TestBuildTemplateFolderReal(t *testing.T) {
	exe := testTectonic(t)
	if exe == "" {
		t.Skip("no tectonic")
	}
	_, root := project(t)
	p := filepath.Join(root, "paper")
	files := map[string]string{
		"body.tex":       "\\section{Intro}\nShared text~\\cite{k1}.\n\\includegraphics[width=1cm]{figures/a}\n",
		"refs.bib":       "@article{k1, author={A. Author}, title={T}, journal={J}, year={2020}}\n",
		"venue/main.tex": "\\documentclass{article}\n\\usepackage{graphicx}\n\\begin{document}\n\\input{body}\n\\bibliographystyle{mystyle}\n\\bibliography{refs}\n\\end{document}\n",
	}
	for f, body := range files {
		os.MkdirAll(filepath.Dir(filepath.Join(p, f)), 0o755)
		os.WriteFile(filepath.Join(p, f), []byte(body), 0o644)
	}
	// A style only the subfolder has, so BibTeX finds it there or not at all.
	os.MkdirAll(filepath.Join(p, "venue", "bst"), 0o755)
	os.WriteFile(filepath.Join(p, "venue", "bst", "mystyle.bst"), []byte(minimalBst), 0o644)
	os.MkdirAll(filepath.Join(p, "figures"), 0o755)
	os.WriteFile(filepath.Join(p, "figures", "a.pdf"), tinyPDF(t, exe), 0o644)
	res, err := buildPaper(exe, root, "paper/venue/main.tex", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || res.PDF != "paper/venue/build/main.pdf" {
		t.Fatalf("no PDF: %+v\n%s", res, res.Output)
	}
	bbl, _ := os.ReadFile(filepath.Join(p, "venue", "build", "main.bbl"))
	if !strings.Contains(string(bbl), "k1") {
		t.Fatalf("BibTeX didn't use the style in bst/ or refs.bib at the top:\n%s\n%+v", bbl, res.Problems)
	}
	for _, pr := range res.Problems {
		if pr.Level == "error" {
			t.Fatalf("error: %+v", pr)
		}
	}
	if f, ok := (&App{}).paperFileAt(root, "venue/build/main.pdf"); !ok || f == "" {
		t.Fatal("the PDF isn't served")
	}
}

const minimalBst = `ENTRY { } { } { }
FUNCTION {article} { "\bibitem{" cite$ * "}" * write$ newline$ }
READ
FUNCTION {begin.bib} { "\begin{thebibliography}{1}" write$ newline$ }
EXECUTE {begin.bib}
ITERATE {call.type$}
FUNCTION {end.bib} { "\end{thebibliography}" write$ newline$ }
EXECUTE {end.bib}
`
