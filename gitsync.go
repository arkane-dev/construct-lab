package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport"
	gohttp "github.com/go-git/go-git/v5/plumbing/transport/http"
	gossh "github.com/go-git/go-git/v5/plumbing/transport/ssh"
	sshagent "github.com/xanzy/ssh-agent"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// Commit, push and pull from the Project page.
//
// With the git program installed, push and pull run it, so the user's ssh config, keys, agent
// and credential helpers work as they do in a terminal. Without it, go-git does the work: SSH
// through the agent or an unencrypted key in ~/.ssh, HTTPS with an access token saved in the
// app. Pull only fast-forwards. A merge is the user's to make, with git.

// gitTimeout bounds a push or a pull.
const gitTimeout = 3 * time.Minute

// useGitCLI says whether to run the git program. Tests set it to test the go-git path.
var useGitCLI = func() bool { _, err := exec.LookPath("git"); return err == nil }

// CommitProject commits every change in the project, with message. Files in data/ stay out,
// except DVC pointer files: data can be large, and goes in through DVC.
func (a *App) CommitProject(root, message string) (GitInfo, error) {
	message = strings.TrimSpace(message)
	if message == "" {
		return GitInfo{}, errors.New("say what changed, in a few words")
	}
	p, err := readProject(root)
	if err != nil {
		return GitInfo{}, err
	}
	repo, err := git.PlainOpen(p.Path)
	if err != nil {
		return GitInfo{}, errors.New("this project has no git repo yet")
	}
	wt, err := repo.Worktree()
	if err != nil {
		return GitInfo{}, err
	}
	st, err := wt.Status()
	if err != nil {
		return GitInfo{}, err
	}
	added := 0
	for path, s := range st {
		if !committable(path) {
			continue
		}
		if s.Worktree == git.Deleted {
			if _, err := wt.Remove(path); err != nil {
				return GitInfo{}, fmt.Errorf("removing %s: %w", path, err)
			}
		} else if s.Worktree != git.Unmodified {
			if _, err := wt.Add(path); err != nil {
				return GitInfo{}, fmt.Errorf("adding %s: %w", path, err)
			}
		}
		added++
	}
	if added == 0 {
		return readGit(p.Path)
	}
	who := identity()
	if _, err := wt.Commit(message, &git.CommitOptions{Author: &who}); err != nil {
		return GitInfo{}, fmt.Errorf("committing: %w", err)
	}
	return readGit(p.Path)
}

// committable is false for data files: only data/.gitkeep and DVC pointers go in git.
func committable(path string) bool {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "data/") {
		return true
	}
	return path == "data/.gitkeep" || strings.HasSuffix(path, ".dvc") || strings.HasSuffix(path, "/.gitignore")
}

// changes counts the files a commit would take, and the data files it leaves out.
func changes(repo *git.Repository) (n, data int) {
	wt, err := repo.Worktree()
	if err != nil {
		return 0, 0
	}
	st, err := wt.Status()
	if err != nil {
		return 0, 0
	}
	for path, s := range st {
		if s.Worktree == git.Unmodified && s.Staging == git.Unmodified {
			continue
		}
		if committable(path) {
			n++
		} else {
			data++
		}
	}
	return n, data
}

// aheadBehind counts the commits on HEAD that the upstream lacks, and the reverse, as of the
// last push, pull or fetch. ok is false when there's no copy of the upstream branch yet.
func aheadBehind(repo *git.Repository, remote, branch string) (ahead, behind int, ok bool) {
	head, err := repo.Head()
	if err != nil || remote == "" {
		return 0, 0, false
	}
	up, err := repo.Reference(plumbing.NewRemoteReferenceName(remote, branch), true)
	if err != nil {
		return 0, 0, false
	}
	mine, theirs := reachable(repo, head.Hash()), reachable(repo, up.Hash())
	for h := range mine {
		if !theirs[h] {
			ahead++
		}
	}
	for h := range theirs {
		if !mine[h] {
			behind++
		}
	}
	return ahead, behind, true
}

func reachable(repo *git.Repository, from plumbing.Hash) map[plumbing.Hash]bool {
	seen := map[plumbing.Hash]bool{}
	it, err := repo.Log(&git.LogOptions{From: from})
	if err != nil {
		return seen
	}
	_ = it.ForEach(func(c *object.Commit) error {
		seen[c.Hash] = true
		if len(seen) > 20000 {
			return errors.New("enough")
		}
		return nil
	})
	return seen
}

// PushProject sends the current branch to its upstream.
func (a *App) PushProject(root string) (GitInfo, error) {
	return a.sync(root, true)
}

// PullProject brings the upstream's new commits in. It only fast-forwards.
func (a *App) PullProject(root string) (GitInfo, error) {
	return a.sync(root, false)
}

func (a *App) sync(root string, push bool) (GitInfo, error) {
	p, err := readProject(root)
	if err != nil {
		return GitInfo{}, err
	}
	info, err := readGit(p.Path)
	if err != nil {
		return info, err
	}
	switch {
	case !info.Repo:
		return info, errors.New("this project has no git repo yet")
	case info.URL == "":
		return info, errors.New("set the upstream first")
	case info.Commit == "":
		return info, errors.New("there's nothing to push: the repo has no commits")
	case !push && info.Changes > 0:
		return info, errors.New("commit your changes first, so the pull can't overwrite them")
	}
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	tok := a.tokenFor(info.URL)
	if useGitCLI() {
		err = cliSync(ctx, p.Path, info, push, tok)
	} else {
		err = goSync(ctx, p.Path, info, push, tok)
	}
	if err != nil {
		return info, err
	}
	return readGit(p.Path)
}

// cliSync pushes or pulls with the git program. It never waits on a prompt: git and ssh fail
// instead, and the error says what to set up.
func cliSync(ctx context.Context, dir string, info GitInfo, push bool, tok gitToken) error {
	if push {
		return cliPush(ctx, dir, info, "HEAD:refs/heads/"+info.Branch, tok)
	}
	return cliGit(ctx, dir, []string{"pull", "--ff-only", info.Remote, info.Branch}, tok, false)
}

// cliPush pushes one refspec to the upstream.
func cliPush(ctx context.Context, dir string, info GitInfo, refspec string, tok gitToken) error {
	return cliGit(ctx, dir, []string{"push", info.Remote, refspec}, tok, true)
}

func cliGit(ctx context.Context, dir string, args []string, tok gitToken, push bool) error {
	env := append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never")
	if os.Getenv("GIT_SSH_COMMAND") == "" && gitConfig(dir, "core.sshCommand") == "" {
		env = append(env, "GIT_SSH_COMMAND=ssh -o BatchMode=yes -o StrictHostKeyChecking=accept-new")
	}
	if tok.Token != "" {
		// The token goes to git through the environment, never the command line.
		helper := `!f() { test "$1" = get && echo "username=$RC_GIT_USER" && echo "password=$RC_GIT_TOKEN"; }; f`
		args = append([]string{"-c", "credential.helper=", "-c", "credential.helper=" + helper}, args...)
		env = append(env, "RC_GIT_USER="+tok.user(), "RC_GIT_TOKEN="+tok.Token)
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir, cmd.Env = dir, env
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	hideWindow(cmd)
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return errors.New("the upstream didn't answer in time")
		}
		return explain(out.String(), push)
	}
	return nil
}

func gitConfig(dir, key string) string {
	cmd := exec.Command("git", "config", "--get", key)
	cmd.Dir = dir
	hideWindow(cmd)
	out, _ := cmd.Output()
	return strings.TrimSpace(string(out))
}

// explain turns git's output into what to do next.
func explain(out string, push bool) error {
	low := strings.ToLower(out)
	has := func(s ...string) bool {
		for _, x := range s {
			if strings.Contains(low, x) {
				return true
			}
		}
		return false
	}
	switch {
	case has("fetch first", "non-fast-forward", "[rejected]"):
		return errors.New("the upstream has commits you don't have. Pull first")
	case has("not possible to fast-forward", "diverg"):
		return errors.New("your branch and the upstream have both moved on. Merge them with git, then come back")
	case has("couldn't find remote ref") && !push:
		return errors.New("the upstream has no copy of this branch yet. Push first")
	case has("permission denied (publickey)", "host key verification failed"):
		return errors.New("the upstream refused your SSH key. Add your public key to your account there, or load it into ssh-agent")
	case has("authentication failed", "could not read username", "could not read password", "invalid username or password", "403"):
		return errors.New("the upstream wants a login. Save an access token below, or set up a git credential helper")
	case has("repository not found", "does not appear to be a git repository", "not found"):
		return errors.New("the upstream repository wasn't found. Check the address, and that your account can reach it")
	case has("could not resolve host", "network is unreachable", "connection timed out", "connection refused"):
		return errors.New("couldn't reach the upstream. Check the network")
	}
	return fmt.Errorf("git: %s", lastLine(strings.TrimSpace(out)))
}

// goSync pushes or pulls with go-git, for a machine with no git program.
func goSync(ctx context.Context, dir string, info GitInfo, push bool, tok gitToken) error {
	ref := plumbing.NewBranchReferenceName(info.Branch)
	if push {
		return goPush(ctx, dir, info, string(ref+":"+ref), tok)
	}
	repo, err := git.PlainOpen(dir)
	if err != nil {
		return err
	}
	auth, err := authFor(info.URL, tok)
	if err != nil {
		return err
	}
	var wt *git.Worktree
	if wt, err = repo.Worktree(); err == nil {
		err = wt.PullContext(ctx, &git.PullOptions{RemoteName: info.Remote, ReferenceName: ref, SingleBranch: true, Auth: auth})
	}
	return goErr(ctx, err, false)
}

// goPush pushes one refspec with go-git.
func goPush(ctx context.Context, dir string, info GitInfo, refspec string, tok gitToken) error {
	repo, err := git.PlainOpen(dir)
	if err != nil {
		return err
	}
	auth, err := authFor(info.URL, tok)
	if err != nil {
		return err
	}
	err = repo.PushContext(ctx, &git.PushOptions{RemoteName: info.Remote, RefSpecs: []config.RefSpec{config.RefSpec(refspec)}, Auth: auth})
	return goErr(ctx, err, true)
}

// goErr turns a go-git error into what to do next.
func goErr(ctx context.Context, err error, push bool) error {
	switch {
	case err == nil, errors.Is(err, git.NoErrAlreadyUpToDate):
		return nil
	case ctx.Err() != nil:
		return errors.New("the upstream didn't answer in time")
	case push && (errors.Is(err, git.ErrNonFastForwardUpdate) || strings.Contains(err.Error(), "non-fast-forward")):
		return errors.New("the upstream has commits you don't have. Pull first")
	case errors.Is(err, git.ErrNonFastForwardUpdate):
		return errors.New("your branch and the upstream have both moved on. Merge them with git, then come back")
	case errors.Is(err, transport.ErrEmptyRemoteRepository):
		return errors.New("the upstream is empty. Push first")
	case errors.Is(err, plumbing.ErrReferenceNotFound) && !push:
		return errors.New("the upstream has no copy of this branch yet. Push first")
	case errors.Is(err, transport.ErrAuthenticationRequired), errors.Is(err, transport.ErrAuthorizationFailed):
		return errors.New("the upstream wants a login. Save an access token below")
	case errors.Is(err, transport.ErrRepositoryNotFound):
		return errors.New("the upstream repository wasn't found. Check the address, and that your account can reach it")
	}
	var hostErr *hostKeyChanged
	if errors.As(err, &hostErr) {
		return hostErr
	}
	if strings.Contains(err.Error(), "unable to authenticate") {
		return errors.New("the upstream refused your SSH key. Add your public key to your account there, or load it into ssh-agent")
	}
	return fmt.Errorf("git: %w", err)
}

// authFor picks how go-git logs in to url.
func authFor(url string, tok gitToken) (transport.AuthMethod, error) {
	ep, err := transport.NewEndpoint(url)
	if err != nil {
		return nil, fmt.Errorf("the upstream address: %w", err)
	}
	switch ep.Protocol {
	case "ssh":
		user := ep.User
		if user == "" {
			user = "git"
		}
		return &gossh.PublicKeysCallback{
			User:                  user,
			Callback:              sshSigners,
			HostKeyCallbackHelper: gossh.HostKeyCallbackHelper{HostKeyCallback: acceptNewHost},
		}, nil
	case "file":
		// go-git runs git-upload-pack and git-receive-pack for a folder.
		return nil, errors.New("an upstream in a folder needs the git program. Install git, or use an SSH or https upstream")
	case "http", "https":
		if tok.Token == "" {
			return nil, nil // a public repository pulls with no login
		}
		return &gohttp.BasicAuth{Username: tok.user(), Password: tok.Token}, nil
	}
	return nil, nil
}

// sshSigners offers the agent's keys, then any key in ~/.ssh with no passphrase.
func sshSigners() ([]ssh.Signer, error) {
	var out []ssh.Signer
	if ag, conn, err := sshagent.New(); err == nil {
		if s, err := ag.Signers(); err == nil {
			out = append(out, s...)
		}
		if conn != nil {
			defer conn.Close()
		}
	}
	home, _ := os.UserHomeDir()
	for _, name := range []string{"id_ed25519", "id_ecdsa", "id_rsa"} {
		b, err := os.ReadFile(filepath.Join(home, ".ssh", name))
		if err != nil {
			continue
		}
		if s, err := ssh.ParsePrivateKey(b); err == nil {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no SSH key: start ssh-agent with your key, or make one with ssh-keygen")
	}
	return out, nil
}

type hostKeyChanged struct{ host string }

func (e *hostKeyChanged) Error() string {
	return fmt.Sprintf("%s's host key doesn't match the one in ~/.ssh/known_hosts. Check with the host before you trust the new key", e.host)
}

// acceptNewHost works like ssh's StrictHostKeyChecking=accept-new: a known host must match its
// saved key, and a new one is saved on first use.
func acceptNewHost(host string, remote net.Addr, key ssh.PublicKey) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	file := filepath.Join(home, ".ssh", "known_hosts")
	if _, err := os.Stat(file); err == nil {
		check, err := knownhosts.New(file)
		if err != nil {
			return fmt.Errorf("reading known_hosts: %w", err)
		}
		err = check(host, remote, key)
		var ke *knownhosts.KeyError
		if err == nil || !errors.As(err, &ke) {
			return err
		}
		if len(ke.Want) > 0 {
			return &hostKeyChanged{host}
		}
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintln(f, knownhosts.Line([]string{knownhosts.Normalize(host)}, key))
	return err
}

// Access tokens for HTTPS upstreams, by host. They live in their own owner-only file next to the
// settings, and never go back to the window.

type gitToken struct {
	Host  string `json:"host"`
	User  string `json:"user"`
	Token string `json:"token"`
}

// user is the login name sent with the token. GitHub and GitLab take any name with a token.
func (t gitToken) user() string {
	if t.User != "" {
		return t.User
	}
	return "git"
}

func (a *App) tokensPath() string {
	return filepath.Join(filepath.Dir(a.settings.Path()), "git-tokens.json")
}

func (a *App) tokens() []gitToken {
	var out []gitToken
	if b, err := os.ReadFile(a.tokensPath()); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

func urlHost(url string) string {
	ep, err := transport.NewEndpoint(url)
	if err != nil || (ep.Protocol != "http" && ep.Protocol != "https") {
		return ""
	}
	return strings.ToLower(ep.Host)
}

func (a *App) tokenFor(url string) gitToken {
	h := urlHost(url)
	for _, t := range a.tokens() {
		if h != "" && t.Host == h {
			return t
		}
	}
	return gitToken{}
}

// TokenInfo is the host an HTTPS upstream's token is for, and whether one is saved.
// Host is "" for an SSH or folder upstream, which need no token. Kind is the upstream's
// protocol: ssh, https, http or file.
type TokenInfo struct {
	Host  string `json:"host"`
	Saved bool   `json:"saved"`
	Kind  string `json:"kind"`
}

func (a *App) GitTokenHost(url string) TokenInfo {
	h := urlHost(url)
	t := TokenInfo{Host: h, Saved: h != "" && a.tokenFor(url).Token != ""}
	if ep, err := transport.NewEndpoint(url); err == nil {
		t.Kind = ep.Protocol
	}
	return t
}

// SaveGitToken saves an access token for url's host. An empty token removes the saved one.
func (a *App) SaveGitToken(url, user, token string) error {
	h := urlHost(url)
	if h == "" {
		return errors.New("tokens are for https upstreams. An SSH upstream uses your SSH key")
	}
	return a.saveToken(h, user, token)
}

// saveToken saves a token for a host in the owner-only tokens file. An empty token removes it.
func (a *App) saveToken(host, user, token string) error {
	var out []gitToken
	for _, t := range a.tokens() {
		if t.Host != host {
			out = append(out, t)
		}
	}
	if token = strings.TrimSpace(token); token != "" {
		out = append(out, gitToken{Host: host, User: strings.TrimSpace(user), Token: token})
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(a.tokensPath()), 0o755); err != nil {
		return err
	}
	tmp := a.tokensPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.tokensPath())
}
