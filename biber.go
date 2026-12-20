package main

// biber, for papers that use biblatex. Tectonic runs `biber` from PATH when a document needs it.
// biber must match the biblatex in Tectonic's bundle: the bundle has biblatex 3.17 (2022/02/02,
// control file 3.8), so the app fetches biber 2.17 from SourceForge on request, checks it
// against a pinned SHA-256, and puts its folder first on Tectonic's PATH.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const biberVersion = "2.17"

const biberBase = "https://sourceforge.net/projects/biblatex-biber/files/biblatex-biber/" + biberVersion + "/binaries/"

// Digests taken from the downloads; their MD5s match the ones SourceForge publishes. There's no
// Linux ARM build of 2.17. macOS uses the universal build.
var biberAssets = map[string]tectonicAsset{
	"linux/amd64":   {"Linux/biber-linux_x86_64.tar.gz", "129d2e0332a57e985ffa253e5e9fbd28ef99af5a068d1b141145211969aa8999"},
	"darwin/amd64":  {"MacOS/biber-darwin_universal.tar.gz", "182e1efa074d8a2a23a8893f2a22440d4e463cce55e4ed02076ac4c0ee0614b2"},
	"darwin/arm64":  {"MacOS/biber-darwin_universal.tar.gz", "182e1efa074d8a2a23a8893f2a22440d4e463cce55e4ed02076ac4c0ee0614b2"},
	"windows/amd64": {"Windows/biber-MSWIN64.zip", "c103bffc5ae0a7f513e7c26b6d394e9be6cf41952959c5d604ee2e6581b5dea2"},
}

func biberExe() string {
	if runtime.GOOS == "windows" {
		return "biber.exe"
	}
	return "biber"
}

// BiberStatus says whether biblatex papers can be built.
type BiberStatus struct {
	Ready    bool   `json:"ready"`
	Path     string `json:"path"`
	Source   string `json:"source"`   // "app" or "path"
	Version  string `json:"version"`  // the version the app fetches
	CanFetch bool   `json:"canFetch"` // there's a build for this computer
}

func biberDir() (string, error) {
	d, err := dataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "biber", biberVersion), nil
}

func findBiber() BiberStatus {
	_, can := biberAssets[runtime.GOOS+"/"+runtime.GOARCH]
	st := BiberStatus{Version: biberVersion, CanFetch: can}
	if dir, err := biberDir(); err == nil {
		exe := filepath.Join(dir, biberExe())
		if info, err := os.Stat(exe); err == nil && !info.IsDir() {
			st.Ready, st.Path, st.Source = true, exe, "app"
			return st
		}
	}
	if p, err := exec.LookPath("biber"); err == nil {
		st.Ready, st.Path, st.Source = true, p, "path"
	}
	return st
}

// biberEnv puts the app's biber first on PATH, so Tectonic finds it before any other.
func biberEnv(env []string) []string {
	dir, err := biberDir()
	if err != nil {
		return env
	}
	if _, err := os.Stat(filepath.Join(dir, biberExe())); err != nil {
		return env
	}
	out := make([]string, 0, len(env)+1)
	found := false
	for _, e := range env {
		k, v, _ := strings.Cut(e, "=")
		if strings.EqualFold(k, "PATH") && !found {
			e = k + "=" + dir + string(os.PathListSeparator) + v
			found = true
		}
		out = append(out, e)
	}
	if !found {
		out = append(out, "PATH="+dir)
	}
	return out
}

var (
	biblatexUse = regexp.MustCompile(`\\usepackage\s*(\[[^\]]*\])?\s*\{[^}]*\bbiblatex\b[^}]*\}`)
	bibtexOpt   = regexp.MustCompile(`backend\s*=\s*bibtex`)
)

// usesBiber says whether a document loads biblatex with biber, its default backend.
func usesBiber(text string) bool {
	for _, m := range biblatexUse.FindAllStringSubmatch(stripComments(text), -1) {
		if !bibtexOpt.MatchString(m[1]) {
			return true
		}
	}
	return false
}

func paperUsesBiber(root string) bool {
	for _, rel := range paperTexFiles(root) {
		if b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel))); err == nil && usesBiber(string(b)) {
			return true
		}
	}
	return false
}

var biberMu sync.Mutex

// SetUpBiber fetches biber 2.17. Progress goes out as "paper:setup" with stage "biber".
func (a *App) SetUpBiber() (BiberStatus, error) {
	if !biberMu.TryLock() {
		return findBiber(), errors.New("biber is already being set up")
	}
	defer biberMu.Unlock()
	asset, ok := biberAssets[runtime.GOOS+"/"+runtime.GOARCH]
	if !ok {
		return findBiber(), fmt.Errorf("there's no biber %s build for %s/%s. Install biber %s yourself, or use natbib and BibTeX", biberVersion, runtime.GOOS, runtime.GOARCH, biberVersion)
	}
	dir, err := biberDir()
	if err != nil {
		return findBiber(), err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	f := tectonicFetch{what: "biber", exe: biberExe(), url: biberBase + asset.Name + "/download", sum: asset.Sum, dir: dir, client: &http.Client{},
		progress: func(done, total int64) {
			if a.ctx != nil {
				wruntime.EventsEmit(a.ctx, "paper:setup", SetupProgress{Stage: "biber", Done: done, Total: total})
			}
		}}
	if _, err := f.run(ctx); err != nil {
		return findBiber(), err
	}
	return findBiber(), nil
}

// biberProblems explains a build that needed biber and didn't get it.
func biberProblems(out string, st BiberStatus) []TexProblem {
	if !strings.Contains(out, "Running external tool biber") {
		return nil
	}
	if !st.Ready && (strings.Contains(out, "No such file or directory") || strings.Contains(out, "cannot find the file")) {
		return []TexProblem{{Level: "error", Message: "This paper uses biblatex, which needs biber, and biber isn't set up. Set it up above, or switch to natbib and BibTeX."}}
	}
	if st.Source == "path" && strings.Contains(out, "error: the external tool exited with an error") {
		return []TexProblem{{Level: "error", Message: fmt.Sprintf("biber failed. The biber on PATH (%s) must be version %s to match Tectonic's biblatex. Set up the app's own copy to be sure.", st.Path, biberVersion)}}
	}
	return nil
}
