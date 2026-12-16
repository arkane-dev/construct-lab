package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func testApp(t *testing.T) *App {
	t.Helper()
	a := NewApp()
	a.settings = &SettingsStore{path: filepath.Join(t.TempDir(), "settings.json")}
	// Never the real ~/Research/library: every test gets its own.
	s := a.settings.Load()
	s.LibraryPath = filepath.Join(t.TempDir(), "library")
	_ = a.settings.Save(s)
	return a
}

func TestFolderName(t *testing.T) {
	for in, want := range map[string]string{
		"Agent Sims 2026":      "agent-sims-2026",
		"  LLM-agents: trust ": "llm-agents-trust",
		"!!!":                  "",
	} {
		if got := folderName(in); got != want {
			t.Errorf("folderName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCreateAndOpenProject(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	// The test machine may have no git identity: give the commit one.
	t.Setenv("GIT_AUTHOR_NAME", "Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.org")
	t.Setenv("GIT_COMMITTER_NAME", "Test")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.org")

	a := testApp(t)
	parent := t.TempDir()
	p, err := a.CreateProject(parent, "Agent Sims 2026")
	if err != nil {
		t.Fatal(err)
	}
	if p.Path != filepath.Join(parent, "agent-sims-2026") || p.Meta.Name != "Agent Sims 2026" || !p.Git || len(p.Meta.ID) != 16 {
		t.Fatalf("project %+v", p)
	}
	for _, d := range append(projectDirs, projectFile, ".gitignore", ".git") {
		if _, err := os.Stat(filepath.Join(p.Path, d)); err != nil {
			t.Errorf("missing %s", d)
		}
	}
	out, _ := exec.Command("git", "-C", p.Path, "log", "--oneline").Output()
	if !strings.Contains(string(out), "New research project") {
		t.Errorf("no first commit: %q", out)
	}
	if _, err := a.CreateProject(parent, "agent sims 2026"); err == nil {
		t.Error("creating over an existing folder should fail")
	}

	got, err := a.OpenProject(p.Path)
	if err != nil || got.Meta != p.Meta {
		t.Fatalf("open: %+v %v", got, err)
	}
	if r := a.RecentProjects(); len(r) != 1 || r[0].Path != p.Path {
		t.Errorf("recent %+v", r)
	}
	if last, err := a.LastProject(); err != nil || last.Path != p.Path {
		t.Errorf("last %+v %v", last, err)
	}
	if _, err := a.OpenProject(parent); err == nil {
		t.Error("a folder with no research.toml should not open")
	}
}

func TestUnpackSidecar(t *testing.T) {
	root := t.TempDir()
	dir, err := unpackSidecar(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"pyproject.toml", "uv.lock", "src/rc_sidecar/__init__.py", "src/rc_sidecar/__main__.py", "src/rc_sidecar/app.py", "src/rc_sidecar/library/store.py", "src/rc_sidecar/library/api.py"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("missing %s", f)
		}
	}
	again, err := unpackSidecar(root)
	if err != nil || again != dir {
		t.Errorf("a second unpack should reuse %s, got %s %v", dir, again, err)
	}
}

// TestSidecarRuns starts the real service through uv. Slow the first time: uv may install
// Python and the packages. Skipped when uv isn't installed or with -short.
func TestSidecarRuns(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	if _, err := exec.LookPath("uv"); err != nil {
		t.Skip("uv not installed")
	}
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	// Reuse the machine's uv cache, so this doesn't download everything again.
	a := testApp(t)
	a.sidecar.Start()
	defer a.sidecar.Stop()
	st := a.SidecarStatus()
	if st.State != "ready" {
		t.Fatalf("state %s: %s\n%s", st.State, st.Error, strings.Join(st.Log, "\n"))
	}
	// The library answers through the generic call, in the test's own library folder.
	lib := a.libraryRoot()
	out, err := a.Call("POST", "/library/import/bibtex", `{"text":"@misc{k2026x, title={A Test}, author={Kane, A}, year={2026}}","collection":"c1"}`)
	if err != nil || !strings.Contains(out, `"key":"k2026x"`) {
		t.Fatalf("library import: %s %v", out, err)
	}
	if _, err := os.Stat(filepath.Join(lib, "library.db")); err != nil {
		t.Errorf("the library should live in the configured folder: %v", err)
	}
	if _, err := a.Call("GET", "/library/papers/nope", ""); err == nil || !strings.Contains(err.Error(), "no paper") {
		t.Errorf("want the service's own error message, got %v", err)
	}
	h, err := a.SidecarHealth()
	if err != nil || !strings.Contains(h, `"ok":true`) || !strings.Contains(h, `"python":"3.12`) {
		t.Fatalf("health %s %v", h, err)
	}
	a.sidecar.Stop()
	if st := a.SidecarStatus(); st.State != "stopped" {
		t.Errorf("after stop: %s", st.State)
	}
}
