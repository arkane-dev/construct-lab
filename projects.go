package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// A project is a folder and a git repo:
//
//	<project>/
//	  research.toml   project settings
//	  code/           your code, in git
//	  data/           DVC-tracked data (small .dvc pointer files in git)
//	  runs/           the tracking store and run artifacts (not in git)
//	  paper/          LaTeX source, template, figures
//	  notes/          Markdown notes

const projectFile = "research.toml"

var projectDirs = []string{"code", "data", "runs", "paper", "notes"}

type ProjectMeta struct {
	// ID names the project's collection in the global paper library. It survives renames and moves.
	ID      string `toml:"id" json:"id"`
	Name    string `toml:"name" json:"name"`
	Created string `toml:"created" json:"created"` // RFC 3339
	Version int    `toml:"version" json:"version"` // layout version, for later migrations
}

type Project struct {
	Path string      `json:"path"`
	Meta ProjectMeta `json:"meta"`
	Git  bool        `json:"git"` // false if git wasn't found when it was made
}

const projectGitignore = `# Research companion: run outputs and caches stay out of git.
/runs/
/paper/build/
__pycache__/
.venv/
.ipynb_checkpoints/
`

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

// folderName turns a project name into a folder name: "Agent Sims 2026" → "agent-sims-2026".
func folderName(name string) string {
	return strings.Trim(slugRe.ReplaceAllString(strings.ToLower(name), "-"), "-")
}

// CreateProject makes a new project folder inside parent, named after the project.
func (a *App) CreateProject(parent, name string) (Project, error) {
	name = strings.TrimSpace(name)
	slug := folderName(name)
	if slug == "" {
		return Project{}, errors.New("give the project a name with at least one letter or digit")
	}
	if fi, err := os.Stat(parent); err != nil || !fi.IsDir() {
		return Project{}, fmt.Errorf("%s is not a folder", parent)
	}
	dir := filepath.Join(parent, slug)
	if _, err := os.Stat(dir); err == nil {
		return Project{}, fmt.Errorf("%s already exists", dir)
	}
	p, err := createProjectAt(dir, name)
	if err != nil {
		return Project{}, err
	}
	a.rememberProject(p.Path)
	return p, nil
}

func createProjectAt(dir, name string) (Project, error) {
	for _, d := range projectDirs {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			return Project{}, err
		}
	}
	meta := ProjectMeta{ID: newProjectID(), Name: name, Created: time.Now().UTC().Format(time.RFC3339), Version: 1}
	if err := writeMeta(dir, meta); err != nil {
		return Project{}, err
	}
	files := map[string]string{
		".gitignore":      projectGitignore,
		"notes/README.md": "# " + name + "\n\nNotes for this project.\n",
	}
	for rel, body := range files {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(body), 0o644); err != nil {
			return Project{}, err
		}
	}
	// Empty folders don't survive a clone, so each one gets a placeholder.
	for _, d := range []string{"code", "data", "paper"} {
		_ = os.WriteFile(filepath.Join(dir, d, ".gitkeep"), nil, 0o644)
	}
	p := Project{Path: dir, Meta: meta}
	if _, err := exec.LookPath("git"); err == nil {
		p.Git = initGit(dir) == nil
	}
	return p, nil
}

// initGit makes the repo and its first commit. The user's own git identity is used.
func initGit(dir string) error {
	steps := [][]string{
		{"init", "-q", "-b", "main"},
		{"add", "-A"},
		{"commit", "-q", "-m", "New research project"},
	}
	for _, s := range steps {
		cmd := exec.Command("git", s...)
		cmd.Dir = dir
		hideWindow(cmd)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("git %s: %v: %s", s[0], err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}

func newProjectID() string { return newToken()[:16] }

// ensureID gives a project made before ids existed its id, and saves it.
func ensureID(p Project) (Project, error) {
	if p.Meta.ID != "" {
		return p, nil
	}
	p.Meta.ID = newProjectID()
	return p, writeMeta(p.Path, p.Meta)
}

func writeMeta(dir string, meta ProjectMeta) error {
	tmp := filepath.Join(dir, projectFile+".tmp")
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	err = toml.NewEncoder(f).Encode(meta)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, projectFile))
}

// OpenProject reads a project folder. It must hold a research.toml.
func (a *App) OpenProject(dir string) (Project, error) {
	p, err := readProject(dir)
	if err == nil {
		p, err = ensureID(p)
	}
	if err != nil {
		return Project{}, err
	}
	a.rememberProject(p.Path)
	return p, nil
}

func readProject(dir string) (Project, error) {
	dir = filepath.Clean(dir)
	var meta ProjectMeta
	if _, err := toml.DecodeFile(filepath.Join(dir, projectFile), &meta); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Project{}, fmt.Errorf("%s isn't a research project: it has no %s", dir, projectFile)
		}
		return Project{}, fmt.Errorf("%s: %w", projectFile, err)
	}
	_, gitErr := os.Stat(filepath.Join(dir, ".git"))
	return Project{Path: dir, Meta: meta, Git: gitErr == nil}, nil
}

// RecentProjects lists remembered projects that still exist, most recent first.
func (a *App) RecentProjects() []Project {
	out := []Project{}
	for _, dir := range a.settings.Load().RecentProjects {
		if p, err := readProject(dir); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// LastProject is the project that was open last time, if it still exists.
func (a *App) LastProject() (Project, error) {
	p, err := readProject(a.settings.Load().LastProject)
	if err != nil {
		return p, err
	}
	return ensureID(p)
}

// CloseProject forgets which project is open, so the app starts on the project list.
func (a *App) CloseProject() error {
	a.tracking.stop()
	s := a.settings.Load()
	s.LastProject = ""
	return a.settings.Save(s)
}

const maxRecent = 12

func (a *App) rememberProject(dir string) {
	s := a.settings.Load()
	list := []string{dir}
	for _, d := range s.RecentProjects {
		if d != dir && len(list) < maxRecent {
			list = append(list, d)
		}
	}
	s.RecentProjects, s.LastProject = list, dir
	_ = a.settings.Save(s)
}

// PickFolder asks the user for a folder. "" means they cancelled.
func (a *App) PickFolder(title string) (string, error) {
	home, _ := os.UserHomeDir()
	return wruntime.OpenDirectoryDialog(a.ctx, wruntime.OpenDialogOptions{Title: title, DefaultDirectory: home, CanCreateDirectories: true})
}
