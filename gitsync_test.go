package main

import (
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
)

// Push and pull against a bare repo served over http by git http-backend, behind a token, with
// go-git and with the git program.
func TestPushPull(t *testing.T) {
	gitBin, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git isn't installed: the test server needs git http-backend")
	}
	for _, cli := range []bool{false, true} {
		name := "go-git"
		if cli {
			name = "git program"
		}
		t.Run(name, func(t *testing.T) {
			old := useGitCLI
			useGitCLI = func() bool { return cli }
			defer func() { useGitCLI = old }()
			pushPull(t, gitBin)
		})
	}
}

// serve serves the bare repos in dir over http, to callers with the token.
func serve(t *testing.T, gitBin, dir, token string) string {
	backend := &cgi.Handler{Path: gitBin, Args: []string{"http-backend"}, Env: []string{"GIT_PROJECT_ROOT=" + dir, "GIT_HTTP_EXPORT_ALL=1"}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pass, _ := r.BasicAuth(); pass != token {
			w.Header().Set("WWW-Authenticate", `Basic realm="test"`)
			http.Error(w, "login", http.StatusUnauthorized)
			return
		}
		backend.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func pushPull(t *testing.T, gitBin string) {
	a := testApp(t)
	A, err := a.CreateProject(t.TempDir(), "Sync test")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	bare := filepath.Join(root, "up.git")
	if _, err := git.PlainInitWithOptions(bare, &git.PlainInitOptions{
		Bare: true, InitOptions: git.InitOptions{DefaultBranch: plumbing.NewBranchReferenceName("main")},
	}); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command(gitBin, "-C", bare, "config", "http.receivepack", "true").Run(); err != nil {
		t.Fatal(err)
	}
	url := serve(t, gitBin, root, "s3cret") + "/up.git"
	if _, err := a.PullProject(A.Path); err == nil {
		t.Error("pulled with no upstream")
	}
	if _, err := a.SetProjectUpstream(A.Path, url); err != nil {
		t.Fatal(err)
	}

	// A commit leaves data out.
	write(t, A.Path, "code/train.py", "print(1)\n")
	write(t, A.Path, "data/big.csv", "a,b\n")
	write(t, A.Path, "data/big.csv.dvc", "outs: []\n")
	info, _ := a.ProjectGit(A.Path)
	if info.Changes != 2 || info.Data != 1 || info.Synced {
		t.Fatalf("before commit: %+v", info)
	}
	if _, err := a.CommitProject(A.Path, " "); err == nil {
		t.Error("committed with no message")
	}
	info, err = a.CommitProject(A.Path, "Training script")
	if err != nil || info.Changes != 0 || info.Data != 1 {
		t.Fatalf("commit: %+v, %v", info, err)
	}
	if _, err := a.PushProject(A.Path); err == nil || !strings.Contains(err.Error(), "login") {
		t.Fatalf("push with no token: %v", err)
	}
	if err := a.SaveGitToken(url, "", "s3cret"); err != nil {
		t.Fatal(err)
	}
	info, err = a.PushProject(A.Path)
	if err != nil || !info.Synced || info.Ahead != 0 || info.Behind != 0 {
		t.Fatalf("push: %+v, %v", info, err)
	}

	// A second copy, as on another machine.
	bDir := filepath.Join(t.TempDir(), "b")
	if _, err := git.PlainClone(bDir, false, &git.CloneOptions{URL: bare}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetProjectUpstream(bDir, url); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(bDir, "data", "big.csv")); err == nil {
		t.Error("data went into git")
	}

	write(t, A.Path, "notes/idea.md", "# Idea\n")
	a.CommitProject(A.Path, "Idea")
	if info, _ = a.ProjectGit(A.Path); info.Ahead != 1 {
		t.Errorf("ahead %d, want 1", info.Ahead)
	}
	if _, err := a.PushProject(A.Path); err != nil {
		t.Fatal(err)
	}
	write(t, bDir, "notes/scratch.md", "x\n")
	if _, err := a.PullProject(bDir); err == nil || !strings.Contains(err.Error(), "commit your changes") {
		t.Errorf("pull over changes: %v", err)
	}
	os.Remove(filepath.Join(bDir, "notes", "scratch.md"))
	if _, err := a.PullProject(bDir); err != nil {
		t.Fatalf("pull: %v", err)
	}
	if _, err := os.Stat(filepath.Join(bDir, "notes", "idea.md")); err != nil {
		t.Error("the pull didn't bring idea.md")
	}

	// Both move on: push is refused, and so is the pull.
	write(t, A.Path, "notes/a.md", "a\n")
	a.CommitProject(A.Path, "From A")
	a.PushProject(A.Path)
	write(t, bDir, "notes/b.md", "b\n")
	a.CommitProject(bDir, "From B")
	if _, err := a.PushProject(bDir); err == nil || !strings.Contains(err.Error(), "Pull first") {
		t.Errorf("diverged push: %v", err)
	}
	if _, err := a.PullProject(bDir); err == nil || !strings.Contains(err.Error(), "both moved on") {
		t.Errorf("diverged pull: %v", err)
	}
}

func write(t *testing.T, dir, rel, text string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFolderUpstreamNeedsGit(t *testing.T) {
	if _, err := authFor(filepath.Join(t.TempDir(), "up.git"), gitToken{}); err == nil || !strings.Contains(err.Error(), "needs the git program") {
		t.Errorf("folder upstream: %v", err)
	}
}

func TestGitTokens(t *testing.T) {
	a := testApp(t)
	if err := a.SaveGitToken("git@github.com:me/x.git", "", "t"); err == nil {
		t.Error("saved a token for an ssh upstream")
	}
	if err := a.SaveGitToken("https://GitHub.com/me/x.git", "", "secret"); err != nil {
		t.Fatal(err)
	}
	if ti := a.GitTokenHost("https://github.com/me/other.git"); ti.Host != "github.com" || !ti.Saved {
		t.Errorf("token info %+v", ti)
	}
	if fi, _ := os.Stat(a.tokensPath()); fi.Mode().Perm() != 0o600 {
		t.Errorf("token file mode %v", fi.Mode().Perm())
	}
	a.SaveGitToken("https://github.com/me/x.git", "", "")
	if a.GitTokenHost("https://github.com/me/x.git").Saved {
		t.Error("an empty token didn't remove the saved one")
	}
}

func TestExplain(t *testing.T) {
	for out, want := range map[string]string{
		" ! [rejected]        main -> main (fetch first)":    "Pull first",
		"fatal: Not possible to fast-forward, aborting.":     "both moved on",
		"git@github.com: Permission denied (publickey).":     "SSH key",
		"fatal: could not read Username for 'https://x.com'": "access token",
		"ERROR: Repository not found.":                       "wasn't found",
		"ssh: Could not resolve hostname x: Name or service": "reach",
	} {
		if got := explain(out, true).Error(); !strings.Contains(got, want) {
			t.Errorf("%q → %q, want %q", out, got, want)
		}
	}
}
