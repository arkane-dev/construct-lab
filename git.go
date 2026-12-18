package main

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"time"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// Git without the git program: go-git makes the repo and reads its config, so a project is a
// repo even on a machine with no git installed. Anything done with the git CLI shows up here,
// because the config is read again on every call.

// firstCommit is what goes in the first commit. data/ holds only its placeholder: real data can
// be large, and goes in through DVC.
var firstCommit = []string{projectFile, ".gitignore", "code", "notes", "paper", "data/.gitkeep"}

// initRepo makes the repo on branch main, with a first commit of the project's own files.
func initRepo(dir string) error {
	repo, err := git.PlainInitWithOptions(dir, &git.PlainInitOptions{
		InitOptions: git.InitOptions{DefaultBranch: plumbing.NewBranchReferenceName("main")},
	})
	if err != nil {
		return fmt.Errorf("making the git repo: %w", err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		return err
	}
	for _, p := range firstCommit {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(p))); err != nil {
			continue
		}
		if err := wt.AddWithOptions(&git.AddOptions{Path: p}); err != nil {
			return fmt.Errorf("adding %s: %w", p, err)
		}
	}
	who := identity()
	_, err = wt.Commit("New research project", &git.CommitOptions{Author: &who, AllowEmptyCommits: true})
	if err != nil {
		return fmt.Errorf("the first commit: %w", err)
	}
	return nil
}

// identity is the user's git name and email from their global config, or their login name.
func identity() object.Signature {
	s := object.Signature{When: time.Now()}
	if c, err := config.LoadConfig(config.GlobalScope); err == nil {
		s.Name, s.Email = c.User.Name, c.User.Email
	}
	if s.Name == "" {
		if u, err := user.Current(); err == nil {
			s.Name = u.Name
			if s.Name == "" {
				s.Name = u.Username
			}
		}
	}
	if s.Name == "" {
		s.Name = "Research Companion"
	}
	return s
}

// GitInfo is what the Project page shows about the repo.
type GitInfo struct {
	Repo   bool   `json:"repo"`
	Branch string `json:"branch"`
	Commit string `json:"commit"` // short hash of HEAD, "" before the first commit
	// The upstream: the current branch's tracking remote, else "origin". URL "" means none.
	Remote   string `json:"remote"`
	URL      string `json:"url"`
	Tracking bool   `json:"tracking"` // the branch is set to track Remote
	// Changes is the files a commit would take. Data is the changed files in data/ it leaves out.
	Changes int `json:"changes"`
	Data    int `json:"data"`
	// Ahead and Behind count commits against the upstream branch, as of the last push or pull.
	// Synced is false before the first one.
	Ahead  int  `json:"ahead"`
	Behind int  `json:"behind"`
	Synced bool `json:"synced"`
}

// ProjectGit reads the repo's branch and upstream from .git/config.
func (a *App) ProjectGit(root string) (GitInfo, error) {
	p, err := readProject(root)
	if err != nil {
		return GitInfo{}, err
	}
	return readGit(p.Path)
}

func readGit(dir string) (GitInfo, error) {
	repo, err := git.PlainOpen(dir)
	if errors.Is(err, git.ErrRepositoryNotExists) {
		return GitInfo{}, nil
	}
	if err != nil {
		return GitInfo{}, err
	}
	info := GitInfo{Repo: true}
	if head, err := repo.Head(); err == nil {
		info.Branch = head.Name().Short()
		info.Commit = head.Hash().String()[:7]
	} else if ref, err := repo.Storer.Reference(plumbing.HEAD); err == nil {
		info.Branch = ref.Target().Short() // a repo with no commits yet
	}
	cfg, err := repo.Config()
	if err != nil {
		return info, err
	}
	if b, ok := cfg.Branches[info.Branch]; ok && b.Remote != "" {
		info.Remote, info.Tracking = b.Remote, true
	} else if _, ok := cfg.Remotes["origin"]; ok {
		info.Remote = "origin"
	}
	if r, ok := cfg.Remotes[info.Remote]; ok && len(r.URLs) > 0 {
		info.URL = r.URLs[0]
	}
	info.Changes, info.Data = changes(repo)
	info.Ahead, info.Behind, info.Synced = aheadBehind(repo, info.Remote, info.Branch)
	return info, nil
}

// SetProjectUpstream points the upstream remote at url, and sets the current branch to track it.
// The remote is the one the branch tracks already, else "origin".
func (a *App) SetProjectUpstream(root, url string) (GitInfo, error) {
	url = strings.TrimSpace(url)
	if url == "" || strings.ContainsAny(url, " \t\n") {
		return GitInfo{}, errors.New("give the repository's address, such as git@github.com:you/project.git")
	}
	p, err := readProject(root)
	if err != nil {
		return GitInfo{}, err
	}
	info, err := readGit(p.Path)
	if err != nil {
		return info, err
	}
	if !info.Repo {
		return info, errors.New("this project has no git repo yet")
	}
	if info.Branch == "" {
		return info, errors.New("HEAD isn't on a branch")
	}
	repo, err := git.PlainOpen(p.Path)
	if err != nil {
		return info, err
	}
	cfg, err := repo.Config()
	if err != nil {
		return info, err
	}
	name := info.Remote
	if name == "" {
		name = "origin"
	}
	if r, ok := cfg.Remotes[name]; ok {
		r.URLs = []string{url}
	} else {
		cfg.Remotes[name] = &config.RemoteConfig{
			Name:  name,
			URLs:  []string{url},
			Fetch: []config.RefSpec{config.RefSpec(fmt.Sprintf("+refs/heads/*:refs/remotes/%s/*", name))},
		}
	}
	b, ok := cfg.Branches[info.Branch]
	if !ok {
		b = &config.Branch{Name: info.Branch}
		cfg.Branches[info.Branch] = b
	}
	b.Remote, b.Merge = name, plumbing.NewBranchReferenceName(info.Branch)
	if err := cfg.Validate(); err != nil {
		return info, err
	}
	if err := repo.SetConfig(cfg); err != nil {
		return info, err
	}
	return readGit(p.Path)
}

// MakeProjectRepo gives a project made without git its repo and first commit.
func (a *App) MakeProjectRepo(root string) (Project, error) {
	p, err := readProject(root)
	if err != nil {
		return p, err
	}
	if p.Git {
		return p, nil
	}
	if err := initRepo(p.Path); err != nil {
		return p, err
	}
	return readProject(p.Path)
}

// headState is HEAD's commit and whether the work tree has changes, without the git program.
func headState(dir string) (commit string, dirty bool) {
	repo, err := git.PlainOpen(dir)
	if err != nil {
		return "", false
	}
	head, err := repo.Head()
	if err != nil {
		return "", false
	}
	if wt, err := repo.Worktree(); err == nil {
		if st, err := wt.Status(); err == nil {
			dirty = !st.IsClean()
		}
	}
	return head.Hash().String(), dirty
}
