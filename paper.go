package main

// The paper: LaTeX in paper/, built by Tectonic into paper/build/ (ignored by git).
//
// Tectonic is a single program. The app fetches a pinned release on first use, checks its
// SHA-256 and keeps it with the service, in the data folder. Tectonic fetches the LaTeX
// packages a paper needs on its first build and caches them, so later builds work offline.

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const tectonicVersion = "0.17.0"

const tectonicBase = "https://github.com/tectonic-typesetting/tectonic/releases/download/tectonic%40" + tectonicVersion + "/"

type tectonicAsset struct{ Name, Sum string }

// From the release's own digests. Linux uses the static (musl) builds, which run on any distribution.
var tectonicAssets = map[string]tectonicAsset{
	"linux/amd64":   {"tectonic-0.17.0-x86_64-unknown-linux-musl.tar.gz", "8533d07f9ccbd7a65824b9e0459041bca34af1eb33daba48f59215593753a3b7"},
	"linux/arm64":   {"tectonic-0.17.0-aarch64-unknown-linux-musl.tar.gz", "b10954a95404f3ab2328d2fa59a5ebab8e657f893fab096f98be8db7c0c979b8"},
	"darwin/amd64":  {"tectonic-0.17.0-x86_64-apple-darwin.tar.gz", "7c90ef5b6ddb1eb1937e4337add5237b79338e4b9676459fa91187d24d6cdf80"},
	"darwin/arm64":  {"tectonic-0.17.0-aarch64-apple-darwin.tar.gz", "a3f1cac7c5678f01661a92212f58480ae3b0634115d880dbc59e2953ded45667"},
	"windows/amd64": {"tectonic-0.17.0-x86_64-pc-windows-msvc.zip", "f61ce51f0b0ade1015b7de7ef368541c5424e9756ecbd0d7af97d6d48030845f"},
}

func tectonicExe() string {
	if runtime.GOOS == "windows" {
		return "tectonic.exe"
	}
	return "tectonic"
}

// TectonicStatus says whether papers can be built, and with which Tectonic.
type TectonicStatus struct {
	Ready    bool   `json:"ready"`
	Path     string `json:"path"`
	Source   string `json:"source"` // "app": fetched by the app. "path": one found on PATH
	Version  string `json:"version"`
	CanFetch bool   `json:"canFetch"` // there's a release for this computer
	Warmed   bool   `json:"warmed"`   // the default template has been built once
}

func tectonicDir() (string, error) {
	d, err := dataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "tectonic", tectonicVersion), nil
}

func findTectonic() TectonicStatus {
	_, can := tectonicAssets[runtime.GOOS+"/"+runtime.GOARCH]
	st := TectonicStatus{CanFetch: can}
	if dir, err := tectonicDir(); err == nil {
		exe := filepath.Join(dir, tectonicExe())
		if info, err := os.Stat(exe); err == nil && !info.IsDir() {
			_, werr := os.Stat(filepath.Join(dir, ".warmed"))
			return TectonicStatus{Ready: true, Path: exe, Source: "app", Version: tectonicVersion, CanFetch: can, Warmed: werr == nil}
		}
	}
	if p, err := exec.LookPath("tectonic"); err == nil {
		st.Ready, st.Path, st.Source, st.Warmed = true, p, "path", true
	}
	return st
}

// SetupProgress is sent as "paper:setup" while Tectonic is fetched and its cache warmed.
type SetupProgress struct {
	Stage string `json:"stage"` // download, warm
	Done  int64  `json:"done"`
	Total int64  `json:"total"`
	Note  string `json:"note"`
}

// tectonicFetch downloads one release archive, checks it and unpacks the program. It fetches
// biber too: what and exe name the program, and default to Tectonic.
type tectonicFetch struct {
	what     string // "Tectonic"
	exe      string // the program's file name in the archive and once installed
	url      string
	sum      string
	dir      string
	client   *http.Client
	progress func(done, total int64)
}

type countingReader struct {
	r     io.Reader
	done  int64
	total int64
	tick  func(done, total int64)
	last  time.Time
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.done += int64(n)
	if c.tick != nil && (time.Since(c.last) > 150*time.Millisecond || err == io.EOF) {
		c.last = time.Now()
		c.tick(c.done, c.total)
	}
	return n, err
}

func (f tectonicFetch) run(ctx context.Context) (string, error) {
	if f.what == "" {
		f.what = "Tectonic"
	}
	if f.exe == "" {
		f.exe = tectonicExe()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.url, nil)
	if err != nil {
		return "", err
	}
	res, err := f.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("couldn't download %s: %w", f.what, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("couldn't download %s: the server said %s", f.what, res.Status)
	}
	body, err := io.ReadAll(io.LimitReader(&countingReader{r: res.Body, total: res.ContentLength, tick: f.progress}, 200<<20))
	if err != nil {
		return "", fmt.Errorf("couldn't download %s: %w", f.what, err)
	}
	sum := sha256.Sum256(body)
	if hex.EncodeToString(sum[:]) != f.sum {
		return "", fmt.Errorf("the downloaded %s doesn't match its published SHA-256, so it wasn't used", f.what)
	}
	prog, err := exeFromArchive(body, strings.Contains(f.url, ".zip"), f.exe)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(f.dir, 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(f.dir, ".download-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(prog); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return "", err
	}
	exe := filepath.Join(f.dir, f.exe)
	return exe, os.Rename(tmp.Name(), exe)
}

func exeFromArchive(archive []byte, isZip bool, name string) ([]byte, error) {
	if isZip {
		zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
		if err != nil {
			return nil, err
		}
		for _, f := range zr.File {
			if path.Base(f.Name) == name && !f.FileInfo().IsDir() {
				r, err := f.Open()
				if err != nil {
					return nil, err
				}
				defer r.Close()
				return io.ReadAll(io.LimitReader(r, 300<<20))
			}
		}
		return nil, fmt.Errorf("%s isn't in the download", name)
	}
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil, fmt.Errorf("%s isn't in the download", name)
		}
		if err != nil {
			return nil, err
		}
		if path.Base(h.Name) == name && h.Typeflag == tar.TypeReg {
			return io.ReadAll(io.LimitReader(tr, 300<<20))
		}
	}
}

var setupMu sync.Mutex

// SetUpTectonic fetches Tectonic if the app has none, then builds the default template once,
// so the packages most papers need are in the cache. Progress goes out as "paper:setup".
func (a *App) SetUpTectonic() (TectonicStatus, error) {
	if !setupMu.TryLock() {
		return findTectonic(), errors.New("Tectonic is already being set up")
	}
	defer setupMu.Unlock()
	emit := func(p SetupProgress) {
		if a.ctx != nil {
			wruntime.EventsEmit(a.ctx, "paper:setup", p)
		}
	}
	st := findTectonic()
	dir, err := tectonicDir()
	if err != nil {
		return st, err
	}
	if !st.Ready || st.Source != "app" {
		asset, ok := tectonicAssets[runtime.GOOS+"/"+runtime.GOARCH]
		if !ok {
			return st, fmt.Errorf("there's no Tectonic release for %s/%s. Install tectonic from https://tectonic-typesetting.github.io and restart the app", runtime.GOOS, runtime.GOARCH)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		f := tectonicFetch{url: tectonicBase + asset.Name, sum: asset.Sum, dir: dir, client: &http.Client{},
			progress: func(done, total int64) { emit(SetupProgress{Stage: "download", Done: done, Total: total}) }}
		if _, err := f.run(ctx); err != nil {
			return findTectonic(), err
		}
		st = findTectonic()
	}
	if err := warmTectonic(st.Path, func(note string, n int) { emit(SetupProgress{Stage: "warm", Done: int64(n), Note: note}) }); err != nil {
		return st, fmt.Errorf("Tectonic is ready, but the first build failed: %w", err)
	}
	_ = os.WriteFile(filepath.Join(dir, ".warmed"), nil, 0o644)
	return findTectonic(), nil
}

// warmTectonic builds the default template in a temporary folder. Tectonic downloads what it
// needs as it goes and keeps it, so a new paper's first build is quick and works offline.
func warmTectonic(exe string, note func(string, int)) error {
	tmp, err := os.MkdirTemp("", "rc-warm-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	tex := fillTemplate(mustTemplate("article"), "A first build", "Construct Lab")
	// One citation, so BibTeX and the bibliography style are fetched too.
	tex = strings.Replace(tex, `\section{Introduction}\label{sec:intro}`, `\section{Introduction}\label{sec:intro}
Warming up~\cite{warm}.`, 1)
	if err := os.WriteFile(filepath.Join(tmp, "main.tex"), []byte(tex), 0o644); err != nil {
		return err
	}
	bib := "@misc{warm, title={Warm}, author={Author, A.}, year={2026}}\n"
	if err := os.WriteFile(filepath.Join(tmp, "refs.bib"), []byte(bib), 0o644); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	out, code, err := runTectonic(ctx, exe, tmp, "main.tex", nil, false, note)
	if err != nil {
		return err
	}
	if code != 0 {
		return errors.New(lastLines(out, 8))
	}
	return nil
}

// --- Templates ---

//go:embed papertemplates
var templateFS embed.FS

// PaperTemplate is one of the built-in starting points.
type PaperTemplate struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Note string `json:"note"`
}

var paperTemplates = []PaperTemplate{
	{"article", "Article", "LaTeX's own article class, one column, numbered citations. Good for preprints and drafts."},
	{"ieeetran", "IEEE", "IEEEtran, the conference layout. Most IEEE conferences and journals."},
	{"acmart", "ACM", "acmart, the sigconf layout. ACM conferences."},
	{"elsarticle", "Elsevier", "elsarticle, the preprint layout for submission to Elsevier journals."},
	{"llncs", "Springer LNCS", "llncs, Springer's Lecture Notes in Computer Science."},
}

func mustTemplate(id string) string {
	b, err := templateFS.ReadFile("papertemplates/" + id + ".tex")
	if err != nil {
		panic(err)
	}
	return string(b)
}

var texSpecial = strings.NewReplacer(`\`, `\textbackslash{}`, `&`, `\&`, `%`, `\%`, `$`, `\$`, `#`, `\#`, `_`, `\_`,
	`{`, `\{`, `}`, `\}`, `~`, `\textasciitilde{}`, `^`, `\textasciicircum{}`)

func fillTemplate(tex, title, author string) string {
	if strings.TrimSpace(title) == "" {
		title = "Title"
	}
	if strings.TrimSpace(author) == "" {
		author = "Author"
	}
	return strings.NewReplacer("%%TITLE%%", texSpecial.Replace(strings.TrimSpace(title)), "%%AUTHOR%%", texSpecial.Replace(strings.TrimSpace(author))).Replace(tex)
}

// --- The paper folder ---

// PaperMain is a .tex file that starts a document, and its last build. It sits at the top of
// paper/ or at the top of a folder in it, one per journal template: paper/springer/sn-article.tex.
type PaperMain struct {
	Path   string `json:"path"`   // project-relative: paper/main.tex
	Folder string `json:"folder"` // the template's folder in paper/, or "" at the top
	Shared bool   `json:"shared"` // it pulls in the shared text, paper/body.tex
	PDF    string `json:"pdf"`    // paper/build/main.pdf, or "" before the first build
	Mod    int64  `json:"mod"`    // the PDF's mod time, to reload the preview
}

// PaperState is what the Paper view needs.
type PaperState struct {
	Tectonic  TectonicStatus  `json:"tectonic"`
	Biber     BiberStatus     `json:"biber"`
	UsesBiber bool            `json:"usesBiber"` // a .tex file in paper/ loads biblatex with biber
	Mains     []PaperMain     `json:"mains"`
	Templates []PaperTemplate `json:"templates"`
}

var docClass = regexp.MustCompile(`(?m)^[^%\n]*\\documentclass`)

// mainsIn lists the .tex files at the top of dir that start a document.
func mainsIn(dir string) []string {
	items, _ := os.ReadDir(dir)
	var out []string
	for _, it := range items {
		if it.IsDir() || !strings.EqualFold(filepath.Ext(it.Name()), ".tex") {
			continue
		}
		if b, err := readHead(filepath.Join(dir, it.Name()), 64<<10); err == nil && docClass.Match(b) {
			out = append(out, it.Name())
		}
	}
	return out
}

// skipPaperDir is a folder in paper/ that holds no template: builds, and hidden folders.
func skipPaperDir(name string) bool {
	return name == "build" || strings.HasPrefix(name, ".")
}

func paperMains(root string) []PaperMain {
	dir := filepath.Join(root, "paper")
	out := []PaperMain{}
	add := func(folder string) {
		d := filepath.Join(dir, folder)
		for _, name := range mainsIn(d) {
			m := PaperMain{Path: relOf(root, filepath.Join(d, name)), Folder: folder}
			if b, err := os.ReadFile(filepath.Join(d, name)); err == nil {
				m.Shared = inputBody.MatchString(stripComments(string(b)))
			}
			pdf := filepath.Join(d, "build", strings.TrimSuffix(name, filepath.Ext(name))+".pdf")
			if info, err := os.Stat(pdf); err == nil {
				m.PDF, m.Mod = relOf(root, pdf), info.ModTime().UnixMilli()
			}
			out = append(out, m)
		}
	}
	add("")
	items, _ := os.ReadDir(dir)
	for _, it := range items {
		if it.IsDir() && !skipPaperDir(it.Name()) {
			add(it.Name())
		}
	}
	// main.tex first, then the top of paper/, then the folders, each by name.
	sort.SliceStable(out, func(i, j int) bool {
		if (out[i].Path == "paper/main.tex") != (out[j].Path == "paper/main.tex") {
			return out[i].Path == "paper/main.tex"
		}
		if (out[i].Folder == "") != (out[j].Folder == "") {
			return out[i].Folder == ""
		}
		return out[i].Path < out[j].Path
	})
	return out
}

// mainDir checks that main is a .tex file at the top of paper/ or of a folder in it, and
// returns that folder.
func mainDir(root, main string) (string, error) {
	full, err := resolveIn(root, main)
	if err != nil {
		return "", err
	}
	paper := filepath.Join(filepath.Clean(root), "paper")
	d := filepath.Dir(full)
	ok := d == paper || (filepath.Dir(d) == paper && !skipPaperDir(filepath.Base(d)))
	if !ok || !strings.EqualFold(filepath.Ext(full), ".tex") {
		return "", errors.New("the main file must be a .tex file in paper/ or in a folder in it")
	}
	return d, nil
}

// Files TeX finds by name: classes, packages, and BibTeX and biblatex styles.
var texSupportExt = map[string]bool{".cls": true, ".sty": true, ".clo": true, ".bst": true, ".bbx": true, ".cbx": true, ".lbx": true, ".dbx": true, ".def": true, ".fd": true, ".cfg": true}

// texSearchPaths is where Tectonic looks after the main file's folder. First the folders in
// it that hold classes or styles, as templates often keep their .bst files in bst/. Then, for
// a template in its own folder, paper/ itself: text, figures and references kept there are
// shared by every template. Another template's folder is never searched.
func texSearchPaths(root, dir string) []string {
	paper := filepath.Join(filepath.Clean(root), "paper")
	var out []string
	styles := func(base string) {
		filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
			if err != nil || !d.IsDir() || p == base {
				return nil
			}
			rel, _ := filepath.Rel(base, p)
			if skipPaperDir(d.Name()) || strings.Count(filepath.ToSlash(rel), "/") >= 3 {
				return filepath.SkipDir
			}
			if base == paper && filepath.Dir(p) == paper && len(mainsIn(p)) > 0 {
				return filepath.SkipDir // another template
			}
			items, _ := os.ReadDir(p)
			for _, it := range items {
				if !it.IsDir() && texSupportExt[strings.ToLower(filepath.Ext(it.Name()))] {
					out = append(out, p)
					break
				}
			}
			return nil
		})
	}
	styles(dir)
	if dir != paper {
		out = append(out, paper)
		styles(paper)
	}
	return out
}

func readHead(p string, n int64) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, n))
}

// The project whose PDFs /paper-files/ serves: the one the Paper view last showed.
var paperRoot struct {
	sync.Mutex
	root string
}

func (a *App) PaperState(root string) (PaperState, error) {
	if _, err := readProject(root); err != nil {
		return PaperState{}, err
	}
	paperRoot.Lock()
	paperRoot.root = filepath.Clean(root)
	paperRoot.Unlock()
	return PaperState{Tectonic: findTectonic(), Biber: findBiber(), UsesBiber: paperUsesBiber(root), Mains: paperMains(root), Templates: paperTemplates}, nil
}

// NewPaper writes main.tex from a template, at the top of paper/ or in a folder in it, and
// paper/refs.bib if there's none. Every template's folder shares paper/refs.bib.
func (a *App) NewPaper(root, template, title, author, folder string) (PaperState, error) {
	if _, err := readProject(root); err != nil {
		return PaperState{}, err
	}
	known := false
	for _, t := range paperTemplates {
		known = known || t.ID == template
	}
	if !known {
		return PaperState{}, fmt.Errorf("there's no template called %q", template)
	}
	if err := checkFolder(folder); err != nil {
		return PaperState{}, err
	}
	dir := filepath.Join(root, "paper")
	if err := os.MkdirAll(filepath.Join(dir, folder), 0o755); err != nil {
		return PaperState{}, err
	}
	main := filepath.Join(dir, folder, "main.tex")
	if _, err := os.Stat(main); err == nil {
		return PaperState{}, fmt.Errorf("%s is already there. Pick another folder, or rename or delete it first", relOf(root, main))
	}
	if err := os.WriteFile(main, []byte(fillTemplate(mustTemplate(template), title, author)), 0o644); err != nil {
		return PaperState{}, err
	}
	bib := filepath.Join(dir, "refs.bib")
	if _, err := os.Stat(bib); errors.Is(err, fs.ErrNotExist) {
		b, _ := templateFS.ReadFile("papertemplates/refs.bib")
		if err := os.WriteFile(bib, b, 0o644); err != nil {
			return PaperState{}, err
		}
	}
	return a.PaperState(root)
}

// PaperImport says what an imported template added.
type PaperImport struct {
	Files     []string   `json:"files"`
	Converted []string   `json:"converted"` // .tex and .bib files turned from Windows-1252 into UTF-8
	State     PaperState `json:"state"`
}

type importItem struct {
	rel  string
	size int64
	open func() (io.ReadCloser, error)
}

// Files a zip made on a Mac or a checkout carries that a paper doesn't need.
func junkPath(rel string) bool {
	for _, part := range strings.Split(rel, "/") {
		if part == "__MACOSX" || part == ".DS_Store" || part == ".git" || part == "Thumbs.db" {
			return true
		}
	}
	return false
}

// checkFolder allows "" (the top of paper/) or one plain folder name.
func checkFolder(folder string) error {
	if folder == "" {
		return nil
	}
	if strings.ContainsAny(folder, `/\:*?"<>|`) || strings.TrimSpace(folder) != folder || skipPaperDir(folder) || folder == ".." {
		return fmt.Errorf("%q can't be a folder name here. Use letters, digits, - or _", folder)
	}
	return nil
}

// ImportPaperTemplate copies a journal's template, a .zip or a folder, into paper/ or into a
// folder in it, so several templates can sit side by side. A zip with everything in one top
// folder is unpacked without that folder. Nothing is overwritten: if a file of the same name
// with other content is there, nothing is copied.
func (a *App) ImportPaperTemplate(root, src, folder string) (PaperImport, error) {
	if _, err := readProject(root); err != nil {
		return PaperImport{}, err
	}
	if err := checkFolder(folder); err != nil {
		return PaperImport{}, err
	}
	var items []importItem
	info, err := os.Stat(src)
	if err != nil {
		return PaperImport{}, err
	}
	if info.IsDir() {
		err = filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !d.Type().IsRegular() {
				return err
			}
			fi, err := d.Info()
			if err != nil {
				return err
			}
			items = append(items, importItem{rel: relOf(src, p), size: fi.Size(), open: func() (io.ReadCloser, error) { return os.Open(p) }})
			return nil
		})
		if err != nil {
			return PaperImport{}, err
		}
	} else {
		zr, err := zip.OpenReader(src)
		if err != nil {
			return PaperImport{}, fmt.Errorf("%s isn't a zip file or a folder", filepath.Base(src))
		}
		defer zr.Close()
		for _, f := range zr.File {
			if f.FileInfo().IsDir() || !f.Mode().IsRegular() {
				continue
			}
			items = append(items, importItem{rel: strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(f.Name, `\`, "/")), "/"), size: int64(f.UncompressedSize64), open: f.Open})
		}
	}
	kept := items[:0]
	var total int64
	for _, it := range items {
		if junkPath(it.rel) {
			continue
		}
		total += it.size
		kept = append(kept, it)
	}
	items = kept
	if len(items) == 0 {
		return PaperImport{}, errors.New("there are no files to import")
	}
	if len(items) > 5000 || total > 500<<20 {
		return PaperImport{}, errors.New("that's too big for a template: more than 5000 files or 500 MB")
	}
	// One top folder for everything: drop it.
	if first, _, ok := strings.Cut(items[0].rel, "/"); ok {
		all := true
		for _, it := range items {
			all = all && strings.HasPrefix(it.rel, first+"/")
		}
		if all {
			for i := range items {
				items[i].rel = strings.TrimPrefix(items[i].rel, first+"/")
			}
		}
	}
	dir := filepath.Join(root, "paper", folder)
	pre := relOf(root, dir) + "/"
	type plan struct {
		it   importItem
		full string
		data []byte
		conv bool
	}
	var todo []plan
	var clash []string
	for _, it := range items {
		full, err := within(dir, it.rel)
		if err != nil || it.rel == "" {
			return PaperImport{}, fmt.Errorf("the template holds a file outside its folder: %s", it.rel)
		}
		if strings.HasPrefix(it.rel, "build/") {
			continue
		}
		r, err := it.open()
		if err != nil {
			return PaperImport{}, err
		}
		data, err := io.ReadAll(io.LimitReader(r, 200<<20))
		r.Close()
		if err != nil {
			return PaperImport{}, err
		}
		data, conv := importText(it.rel, data)
		if old, err := os.ReadFile(full); err == nil {
			if !bytes.Equal(old, data) {
				clash = append(clash, pre+it.rel)
			}
			continue
		}
		todo = append(todo, plan{it, full, data, conv})
	}
	if len(clash) > 0 {
		sort.Strings(clash)
		if len(clash) > 5 {
			clash = append(clash[:5], fmt.Sprintf("and %d more", len(clash)-5))
		}
		return PaperImport{}, fmt.Errorf("these files are already in %s with other content: %s. Import into another folder, or move or delete them first, so nothing is overwritten", pre, strings.Join(clash, ", "))
	}
	files, converted := []string{}, []string{}
	for _, p := range todo {
		if err := os.MkdirAll(filepath.Dir(p.full), 0o755); err != nil {
			return PaperImport{}, err
		}
		if err := os.WriteFile(p.full, p.data, 0o644); err != nil {
			return PaperImport{}, err
		}
		files = append(files, pre+p.it.rel)
		if p.conv {
			converted = append(converted, pre+p.it.rel)
		}
	}
	sort.Strings(files)
	sort.Strings(converted)
	st, err := a.PaperState(root)
	return PaperImport{Files: files, Converted: converted, State: st}, err
}

// --- Building ---

// TexProblem is an error or warning from a build, placed in a project file where possible.
type TexProblem struct {
	Level   string `json:"level"` // error, warning, note
	File    string `json:"file"`  // project-relative, or "" when it's not in the project
	Line    int    `json:"line"`  // 0 when unknown
	Message string `json:"message"`
	Fix     string `json:"fix,omitempty"` // "eps": the app can convert the figure to PDF
}

// BuildResult is one build of a paper.
type BuildResult struct {
	OK       bool         `json:"ok"` // a PDF was written
	Main     string       `json:"main"`
	PDF      string       `json:"pdf"`
	Mod      int64        `json:"mod"`
	Seconds  float64      `json:"seconds"`
	Offline  bool         `json:"offline"` // built from the cache after the network failed
	Problems []TexProblem `json:"problems"`
	Output   string       `json:"output"` // Tectonic's own messages, for when the problems don't explain it
	Cites    Citations    `json:"cites"`
}

var buildLocks sync.Map // root → *sync.Mutex

// BuildPaper builds one main file. TeX errors don't stop the build, so the preview shows as
// much as it can. Progress notes ("downloading natbib.sty") go out as "paper:build".
func (a *App) BuildPaper(root, main string) (BuildResult, error) {
	dir, err := mainDir(root, main)
	if err != nil {
		return BuildResult{}, err
	}
	full, _ := resolveIn(root, main)
	if _, err := os.Stat(full); err != nil {
		return BuildResult{}, fmt.Errorf("%s isn't there", main)
	}
	st := findTectonic()
	if !st.Ready {
		return BuildResult{}, errors.New("Tectonic isn't set up yet")
	}
	mu, _ := buildLocks.LoadOrStore(filepath.Clean(root), &sync.Mutex{})
	if !mu.(*sync.Mutex).TryLock() {
		return BuildResult{}, errors.New("a build is already running")
	}
	defer mu.(*sync.Mutex).Unlock()
	emit := func(note string, n int) {
		if a.ctx != nil {
			wruntime.EventsEmit(a.ctx, "paper:build", map[string]any{"root": root, "note": note, "n": n})
		}
	}
	// Entries for newly cited keys go into the .bib file before BibTeX reads it.
	cites := a.checkCitations(root, relOf(root, full))
	res, err := buildPaper(st.Path, root, relOf(root, filepath.Join(dir, filepath.Base(full))), emit)
	res.Cites = cites
	res.Problems = dropCovered(res.Problems, cites.Unknown)
	return res, err
}

// buildPaper builds main, a project-relative path, in its own folder.
func buildPaper(exe, root, main string, note func(string, int)) (BuildResult, error) {
	full := filepath.Join(filepath.Clean(root), filepath.FromSlash(main))
	dir, name := filepath.Dir(full), filepath.Base(full)
	search := texSearchPaths(root, dir)
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	pdf := filepath.Join(dir, "build", stem+".pdf")
	var before time.Time
	if info, err := os.Stat(pdf); err == nil {
		before = info.ModTime()
	}
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	res := BuildResult{Main: filepath.ToSlash(main)}
	out, code, err := runTectonic(ctx, exe, dir, name, search, false, note)
	if err != nil {
		return res, err
	}
	if code != 0 && !wrotePDF(pdf, before) {
		// Tectonic checks its package index online. Without a network, the cache may do.
		if out2, code2, err := runTectonic(ctx, exe, dir, name, search, true, note); err == nil && code2 == 0 {
			out, code, res.Offline = out2, code2, true
		}
	}
	res.Seconds = time.Since(start).Seconds()
	res.Output = lastLines(out, 60)
	if info, err := os.Stat(pdf); err == nil && info.ModTime().After(before) {
		res.OK, res.PDF, res.Mod = true, relOf(root, pdf), info.ModTime().UnixMilli()
	}
	resolve := projectFileIn(root, append([]string{dir}, search...)...)
	probs := append(biberProblems(out, findBiber()), stderrProblems(out, resolve)...)
	logText, _ := os.ReadFile(filepath.Join(dir, "build", stem+".log"))
	blgPath := filepath.Join(dir, "build", stem+".blg")
	probs = append(probs, dropBiberRerun(logProblems(string(logText), resolve), wrotePDF(blgPath, before))...)
	blg, _ := os.ReadFile(blgPath)
	probs = append(probs, blgProblems(string(blg), resolve)...)
	if strings.Contains(out, "PostScript images are not supported") {
		// Tectonic's PDF stage may stop at an EPS figure, and then there's no PDF at all.
		probs = append(probs, epsProblems(root, main, !wrotePDF(pdf, before))...)
	}
	res.Problems = tidyProblems(probs)
	if !res.OK && code != 0 && !hasLevel(res.Problems, "error") {
		res.Problems = append([]TexProblem{{Level: "error", Message: "The build stopped: " + lastLines(out, 3)}}, res.Problems...)
	}
	return res, nil
}

// dropBiberRerun drops biblatex's "Please (re)run Biber" when biber ran in this build.
// biblatex asks for it whenever an entry is missing, and the missing entry is reported
// on its own.
func dropBiberRerun(ps []TexProblem, ran bool) []TexProblem {
	if !ran {
		return ps
	}
	out := ps[:0]
	for _, p := range ps {
		if !strings.Contains(p.Message, "(re)run Biber") {
			out = append(out, p)
		}
	}
	return out
}

func wrotePDF(pdf string, before time.Time) bool {
	info, err := os.Stat(pdf)
	return err == nil && info.ModTime().After(before)
}

func hasLevel(ps []TexProblem, level string) bool {
	for _, p := range ps {
		if p.Level == level {
			return true
		}
	}
	return false
}

// runTectonic runs one build in dir and returns its messages without the noise. Builds go to
// build/ in dir, with SyncTeX data. Logs and intermediates are kept: the log holds the
// warnings, and .aux the labels and citations.
func runTectonic(ctx context.Context, exe, dir, name string, search []string, cached bool, note func(string, int)) (string, int, error) {
	args := []string{"--synctex", "--keep-logs", "--keep-intermediates", "--outdir", "build", "-Z", "continue-on-errors"}
	for _, p := range search {
		args = append(args, "-Z", "search-path="+p)
	}
	if cached {
		args = append(args, "--only-cached")
	}
	args = append(args, name)
	// Tectonic won't make its output folder itself.
	if err := os.MkdirAll(filepath.Join(dir, "build"), 0o755); err != nil {
		return "", 0, err
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = dir
	cmd.Env = biberEnv(os.Environ())
	hideWindow(cmd)
	pipe, err := cmd.StderrPipe()
	if err != nil {
		return "", 0, err
	}
	cmd.Stdout = cmd.Stderr
	if err := cmd.Start(); err != nil {
		return "", 0, fmt.Errorf("couldn't start Tectonic: %w", err)
	}
	var b strings.Builder
	sc := bufio.NewScanner(pipe)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	n := 0
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "Fontconfig ") {
			continue
		}
		b.WriteString(line)
		b.WriteByte('\n')
		if rest, ok := strings.CutPrefix(line, "note: downloading "); ok && note != nil {
			n++
			note(rest, n)
		}
	}
	err = cmd.Wait()
	code := 0
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		code = exit.ExitCode()
	} else if err != nil {
		return b.String(), 0, err
	}
	if ctx.Err() != nil {
		return b.String(), code, errors.New("the build took too long and was stopped")
	}
	return b.String(), code, nil
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// projectFileIn turns a name TeX used ("part", "./sections/intro.tex") into a project path,
// if the file is in the project. A relative name is looked for in dirs in turn, as TeX did:
// the main file's folder, then the search path. Otherwise "".
func projectFileIn(root string, dirs ...string) func(string) string {
	return func(name string) string {
		name = strings.TrimSpace(strings.Trim(name, `"`))
		if name == "" {
			return ""
		}
		var ps []string
		if filepath.IsAbs(name) {
			ps = []string{name}
		} else {
			for _, d := range dirs {
				ps = append(ps, filepath.Join(d, filepath.FromSlash(name)))
			}
		}
		for _, p := range ps {
			for _, c := range []string{p, p + ".tex"} {
				if info, err := os.Stat(c); err == nil && !info.IsDir() {
					r, err := filepath.Rel(filepath.Clean(root), c)
					if err != nil || strings.HasPrefix(r, "..") {
						return ""
					}
					return filepath.ToSlash(r)
				}
			}
		}
		return ""
	}
}

var stderrLine = regexp.MustCompile(`^error: (.+?):(\d+): (.*)$`)

// stderrProblems takes the errors Tectonic prints with a file and line. Its warnings are left
// to the log, which has them without the font-loading noise.
func stderrProblems(out string, resolve func(string) string) []TexProblem {
	var ps []TexProblem
	for _, line := range strings.Split(out, "\n") {
		m := stderrLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[2])
		file := resolve(m[1])
		msg := m[3]
		if file == "" {
			msg = fmt.Sprintf("%s (in %s, line %d)", msg, m[1], n)
			n = 0
		}
		ps = append(ps, TexProblem{Level: "error", File: file, Line: n, Message: msg})
	}
	return ps
}

var (
	warnStart = regexp.MustCompile(`^(LaTeX|Package (\S+)|Class (\S+)) Warning: (.*)$`)
	inputLine = regexp.MustCompile(`\s*on input line (\d+)\.?`)
	contPfx   = regexp.MustCompile(`^\(([\w@.-]+)\)\s+`)
)

// logProblems finds LaTeX, package and class warnings in a TeX log. A warning belongs to the
// file being read when it was written, which the log shows with brackets: "(file ... )".
func logProblems(log string, resolve func(string) string) []TexProblem {
	// TeX wraps log lines at 79 characters. Join them back first.
	var lines []string
	cur := ""
	for _, l := range strings.Split(strings.ReplaceAll(log, "\r\n", "\n"), "\n") {
		cur += l
		if len(l) == 79 {
			continue
		}
		lines = append(lines, cur)
		cur = ""
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	var stack []string // file names, "" for a bracket that isn't a file
	top := func() string {
		for i := len(stack) - 1; i >= 0; i-- {
			if stack[i] != "" {
				return stack[i]
			}
		}
		return ""
	}
	var ps []TexProblem
	missing := map[string]bool{}
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if m := warnStart.FindStringSubmatch(line); m != nil {
			msg := m[4]
			// The message runs on until a blank line. Package warnings indent later lines
			// behind "(name)".
			for i+1 < len(lines) && strings.TrimSpace(lines[i+1]) != "" && !warnStart.MatchString(lines[i+1]) {
				i++
				msg += " " + strings.TrimSpace(contPfx.ReplaceAllString(lines[i], ""))
			}
			p := TexProblem{Level: "warning"}
			if lm := inputLine.FindStringSubmatch(msg); lm != nil {
				p.Line, _ = strconv.Atoi(lm[1])
				msg = inputLine.ReplaceAllString(msg, "")
			}
			if strings.HasPrefix(m[1], "LaTeX Font") {
				continue
			}
			p.File = resolve(top())
			if p.File == "" {
				p.Line = 0
			}
			who := ""
			if m[2] != "" {
				who = m[2] + ": "
			} else if m[3] != "" {
				who = m[3] + ": "
			}
			p.Message = who + strings.TrimSpace(msg)
			ps = append(ps, p)
			continue
		}
		// A glyph the font lacks is left out of the PDF without an error. Say so once per character.
		if m := missingChar.FindStringSubmatch(line); m != nil {
			if !missing[m[1]] {
				missing[m[1]] = true
				ps = append(ps, TexProblem{Level: "warning", File: resolve(top()),
					Message: fmt.Sprintf("The font %s has no %s (U+%s), so it's missing from the PDF. Use a LaTeX command for it, or a font that has it.", m[3], m[1], m[2])})
			}
			continue
		}
		// Track the files being read. "(name" opens one, ")" closes the last.
		for j := 0; j < len(line); j++ {
			switch line[j] {
			case '(':
				k := j + 1
				for k < len(line) && !strings.ContainsRune(" ()\t", rune(line[k])) {
					k++
				}
				name := line[j+1 : k]
				if looksLikeFile(name) {
					stack = append(stack, name)
				} else {
					stack = append(stack, "")
				}
				j = k - 1
			case ')':
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
			}
		}
	}
	return ps
}

func looksLikeFile(name string) bool {
	if name == "" {
		return false
	}
	return strings.ContainsAny(name, "./\\") || !strings.ContainsAny(name, ",;:'`\"=")
}

var missingChar = regexp.MustCompile(`^Missing character: There is no (.+) \(U\+([0-9A-Fa-f]+)\) in font \[?([^\]:]+)`)

var (
	blgEntry = regexp.MustCompile(`^Warning--I didn't find a database entry for "([^"]*)"`)
	blgLine  = regexp.MustCompile(`-+line (\d+) of file (.+)$`)
	// biber's log: "[93] Biber.pm:131> WARN - I didn't find a database entry for 'x' (section 0)"
	biberEntry = regexp.MustCompile(`> WARN - I didn't find a database entry for '([^']*)'`)
	biberLog   = regexp.MustCompile(`> (WARN|ERROR) - (.*)$`)
)

// blgProblems reads BibTeX's log: missing entries and errors in .bib files.
func blgProblems(blg string, resolve func(string) string) []TexProblem {
	var ps []TexProblem
	lines := strings.Split(strings.ReplaceAll(blg, "\r\n", "\n"), "\n")
	for i, l := range lines {
		switch {
		case strings.HasPrefix(l, "I found no \\citation commands"):
			ps = append(ps, TexProblem{Level: "note", Message: "Nothing is cited yet, so the bibliography is empty."})
		case strings.HasPrefix(l, "I couldn't open database file"):
			ps = append(ps, TexProblem{Level: "error", Message: "BibTeX: " + strings.TrimSpace(strings.TrimPrefix(l, "I"))})
		case biberEntry.MatchString(l):
			ps = append(ps, TexProblem{Level: "warning", Message: fmt.Sprintf("No entry for %q in the .bib file.", biberEntry.FindStringSubmatch(l)[1])})
		case biberLog.MatchString(l):
			m := biberLog.FindStringSubmatch(l)
			lvl := "warning"
			if m[1] == "ERROR" {
				lvl = "error"
			}
			ps = append(ps, TexProblem{Level: lvl, Message: "biber: " + strings.TrimSpace(m[2])})
		case blgEntry.MatchString(l):
			ps = append(ps, TexProblem{Level: "warning", Message: fmt.Sprintf("No entry for %q in the .bib file.", blgEntry.FindStringSubmatch(l)[1])})
		case blgLine.MatchString(l):
			m := blgLine.FindStringSubmatch(l)
			n, _ := strconv.Atoi(m[1])
			// The message is before the dashes, or on the line above when they start the line.
			msg := strings.TrimSpace(l[:strings.Index(l, m[0])])
			if msg == "" && i > 0 {
				msg = strings.TrimSpace(lines[i-1])
			}
			lvl := "error"
			if w, ok := strings.CutPrefix(msg, "Warning--"); ok {
				lvl, msg = "warning", w
			}
			ps = append(ps, TexProblem{Level: lvl, File: resolve(m[2]), Line: n, Message: "BibTeX: " + msg})
		}
	}
	return ps
}

// tidyProblems drops repeats (TeX runs more than once), and the error an empty bibliography
// causes when nothing is cited. Errors come first, then warnings, then notes.
func tidyProblems(ps []TexProblem) []TexProblem {
	empty := false
	for _, p := range ps {
		empty = empty || (p.Level == "note" && strings.HasPrefix(p.Message, "Nothing is cited"))
	}
	seen := map[TexProblem]bool{}
	out := []TexProblem{}
	for _, p := range ps {
		if seen[p] {
			continue
		}
		seen[p] = true
		if empty && (strings.HasSuffix(p.File, ".bbl") || strings.Contains(p.Message, "missing \\item") || strings.Contains(p.Message, "Empty `thebibliography'")) {
			continue
		}
		out = append(out, p)
	}
	rank := map[string]int{"error": 0, "warning": 1, "note": 2}
	sort.SliceStable(out, func(i, j int) bool { return rank[out[i].Level] < rank[out[j].Level] })
	if len(out) > 200 {
		out = out[:200]
	}
	return out
}

// paperFile is the file behind /paper-files/<path>: a PDF in a build/ folder in paper/ of the
// project the Paper view shows. The path is relative to paper/.
func (a *App) paperFile(rel string) (string, bool) {
	paperRoot.Lock()
	root := paperRoot.root
	paperRoot.Unlock()
	return a.paperFileAt(root, rel)
}

func (a *App) paperFileAt(root, rel string) (string, bool) {
	if root == "" || !strings.EqualFold(path.Ext(rel), ".pdf") {
		return "", false
	}
	// paper/build/x.pdf, or a template's paper/<folder>/build/x.pdf.
	full, err := within(filepath.Join(root, "paper"), rel)
	if err != nil || filepath.Base(filepath.Dir(full)) != "build" {
		return "", false
	}
	if d := filepath.Dir(filepath.Dir(full)); d != filepath.Join(root, "paper") && filepath.Dir(d) != filepath.Join(root, "paper") {
		return "", false
	}
	if info, err := os.Stat(full); err != nil || info.IsDir() {
		return "", false
	}
	return full, true
}
