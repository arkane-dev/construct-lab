package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
)

func TestNewProjectIsARepo(t *testing.T) {
	a := testApp(t)
	p, err := a.CreateProject(t.TempDir(), "Repo test")
	if err != nil || !p.Git {
		t.Fatalf("create: %v, git %v", err, p.Git)
	}
	os.WriteFile(filepath.Join(p.Path, "data", "big.csv"), []byte("a,b\n"), 0o644)

	info, err := a.ProjectGit(p.Path)
	if err != nil || !info.Repo || info.Branch != "main" || len(info.Commit) != 7 || info.URL != "" {
		t.Fatalf("info %+v, %v", info, err)
	}
	repo, _ := git.PlainOpen(p.Path)
	head, _ := repo.Head()
	c, _ := repo.CommitObject(head.Hash())
	files, _ := c.Files()
	var names []string
	files.ForEach(func(f *object.File) error { names = append(names, f.Name); return nil })
	sort.Strings(names)
	want := ".gitignore code/.gitkeep data/.gitkeep notes/README.md paper/.gitkeep research.toml"
	if got := strings.Join(names, " "); got != want {
		t.Errorf("first commit: %s, want %s", got, want)
	}
	if c.Message != "New research project" || c.Author.Name == "" {
		t.Errorf("commit %q by %q", c.Message, c.Author.Name)
	}
}

func TestUpstream(t *testing.T) {
	a := testApp(t)
	p, _ := a.CreateProject(t.TempDir(), "Upstream test")
	if _, err := a.SetProjectUpstream(p.Path, "  "); err == nil {
		t.Error("an empty address was taken")
	}
	info, err := a.SetProjectUpstream(p.Path, "git@github.com:me/upstream-test.git")
	if err != nil || info.Remote != "origin" || !info.Tracking || info.URL != "git@github.com:me/upstream-test.git" {
		t.Fatalf("set: %+v, %v", info, err)
	}
	cfg, _ := os.ReadFile(filepath.Join(p.Path, ".git", "config"))
	for _, s := range []string{`[remote "origin"]`, "url = git@github.com:me/upstream-test.git", `[branch "main"]`, "merge = refs/heads/main"} {
		if !strings.Contains(string(cfg), s) {
			t.Errorf(".git/config lacks %q:\n%s", s, cfg)
		}
	}
	// Changed again, as the git CLI would: a new URL on a remote with another name.
	text := strings.ReplaceAll(string(cfg), `"origin"`, `"lab"`)
	text = strings.ReplaceAll(text, "remote = origin", "remote = lab")
	text = strings.ReplaceAll(text, "upstream-test.git", "moved.git")
	text = strings.ReplaceAll(text, "refs/remotes/origin/", "refs/remotes/lab/")
	os.WriteFile(filepath.Join(p.Path, ".git", "config"), []byte(text), 0o644)
	info, err = a.ProjectGit(p.Path)
	if err != nil || info.Remote != "lab" || info.URL != "git@github.com:me/moved.git" || !info.Tracking {
		t.Fatalf("after a CLI change: %+v, %v", info, err)
	}
	// Setting it now updates that remote, not a new origin.
	info, _ = a.SetProjectUpstream(p.Path, "https://example.org/x.git")
	if info.Remote != "lab" || info.URL != "https://example.org/x.git" {
		t.Errorf("update: %+v", info)
	}
}

func TestMakeRepoForAnOldProject(t *testing.T) {
	a := testApp(t)
	p, _ := a.CreateProject(t.TempDir(), "Old project")
	os.RemoveAll(filepath.Join(p.Path, ".git"))
	if info, _ := a.ProjectGit(p.Path); info.Repo {
		t.Fatal("still a repo")
	}
	if _, err := a.SetProjectUpstream(p.Path, "https://example.org/x.git"); err == nil {
		t.Error("an upstream was set without a repo")
	}
	got, err := a.MakeProjectRepo(p.Path)
	if err != nil || !got.Git {
		t.Fatalf("make: %v, %v", got.Git, err)
	}
	if c, dirty := headState(p.Path); len(c) != 40 || dirty {
		t.Errorf("head %q dirty %v", c, dirty)
	}
	os.WriteFile(filepath.Join(p.Path, "code", "a.py"), []byte("x = 1\n"), 0o644)
	if _, dirty := headState(p.Path); !dirty {
		t.Error("a new file didn't make it dirty")
	}
}
