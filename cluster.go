package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A cluster is a Slurm cluster the app reaches over SSH. The app runs the system's ssh, so
// ~/.ssh/config, keys, the agent and jump hosts work as they do in a terminal. Logins
// must not ask for a password: BatchMode is on, and a prompt would hang a background job.

type Cluster struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Host      string `json:"host"`      // ssh destination: an alias from ~/.ssh/config, or user@host
	Port      int    `json:"port"`      // 0: ssh's default, or the config's
	KeyFile   string `json:"keyFile"`   // "": ssh's default keys and the agent
	WorkDir   string `json:"workDir"`   // on the cluster. "": ~/research-companion
	Partition string `json:"partition"` // default for new launches. "": the cluster's default
	Account   string `json:"account"`   // sbatch --account, if the cluster needs one
	Setup     string `json:"setup"`     // shell lines run before the script, such as module load
}

func (a *App) cluster(id string) (Cluster, error) {
	for _, c := range a.settings.Load().Clusters {
		if c.ID == id {
			return c, nil
		}
	}
	return Cluster{}, fmt.Errorf("no cluster %q in settings", id)
}

// q quotes a string for a POSIX shell.
func q(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

type sshClient struct {
	c Cluster
}

func (s sshClient) args() []string {
	// accept-new: a host seen for the first time is trusted and remembered, as a first
	// login in a terminal would after "yes". A host whose key changed is refused.
	a := []string{"-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=accept-new", "-o", "ConnectTimeout=20", "-o", "ServerAliveInterval=30"}
	if s.c.Port > 0 {
		a = append(a, "-p", strconv.Itoa(s.c.Port))
	}
	if s.c.KeyFile != "" {
		a = append(a, "-i", expandHome(s.c.KeyFile), "-o", "IdentitiesOnly=yes")
	}
	// One connection serves every call for a few minutes. Windows' OpenSSH can't share one.
	if runtime.GOOS != "windows" {
		dir := filepath.Join("/tmp", "rc-ssh-"+strconv.Itoa(os.Getuid()))
		if os.MkdirAll(dir, 0o700) == nil {
			a = append(a, "-o", "ControlMaster=auto", "-o", "ControlPath="+filepath.Join(dir, "%C"), "-o", "ControlPersist=300")
		}
	}
	return append(a, "--", s.c.Host)
}

// run runs a bash script on the cluster. A login shell, so module systems and PATH
// additions in the user's profile hold, as they would in a terminal.
func (s sshClient) run(ctx context.Context, script string, stdin io.Reader, stdout io.Writer) error {
	return s.exec(ctx, "bash -lc "+q(script), stdin, stdout)
}

// plain runs a command without a login shell, for byte streams such as tar that a
// chatty profile must not mix into.
func (s sshClient) plain(ctx context.Context, cmd string, stdin io.Reader, stdout io.Writer) error {
	return s.exec(ctx, cmd, stdin, stdout)
}

func (s sshClient) exec(ctx context.Context, cmd string, stdin io.Reader, stdout io.Writer) error {
	if s.c.Host == "" {
		return errors.New("the cluster has no host")
	}
	c := exec.CommandContext(ctx, "ssh", append(s.args(), cmd)...)
	hideWindow(c)
	c.Stdin = stdin
	c.Stdout = stdout
	var stderr bytes.Buffer
	if stdout == nil {
		c.Stdout = io.Discard
	}
	c.Stderr = &limited{w: &stderr, n: 8 << 10}
	if err := c.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if errors.Is(err, exec.ErrNotFound) {
			return errors.New("ssh isn't installed on this machine")
		}
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == 255 && msg != "" {
			return fmt.Errorf("ssh to %s: %s", s.c.Host, lastLine(msg))
		}
		if msg != "" {
			return fmt.Errorf("%w: %s", err, lastLine(msg))
		}
		return err
	}
	return nil
}

func (s sshClient) output(ctx context.Context, script string) (string, error) {
	var out bytes.Buffer
	err := s.run(ctx, script, nil, &out)
	return out.String(), err
}

type limited struct {
	w io.Writer
	n int
}

func (l *limited) Write(p []byte) (int, error) {
	if l.n > 0 {
		k := min(len(p), l.n)
		l.w.Write(p[:k])
		l.n -= k
	}
	return len(p), nil
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

func expandHome(p string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	return p
}

// ClusterCheck is what a connection test found.
type ClusterCheck struct {
	Home       string   `json:"home"`
	Arch       string   `json:"arch"` // uname -m
	Slurm      string   `json:"slurm"`
	Partitions []string `json:"partitions"` // the default one has a trailing *
	UV         string   `json:"uv"`         // path, or "" if not found
	Python     string   `json:"python"`     // python3 -V, or ""
	Problems   []string `json:"problems"`
}

const checkScript = `echo "home=$HOME"
echo "arch=$(uname -m)"
echo "slurm=$(sinfo -V 2>/dev/null)"
echo "parts=$(sinfo -h -o '%P' 2>/dev/null | sort -u | tr '\n' ' ')"
echo "uv=$(command -v uv 2>/dev/null || ls "$HOME/.local/bin/uv" "$HOME/.cargo/bin/uv" 2>/dev/null | head -1)"
echo "python=$(python3 -V 2>&1 | grep -i '^python')"
echo "sbatch=$(command -v sbatch)"`

// CheckCluster connects to a cluster and reports what the app needs from it.
func (a *App) CheckCluster(c Cluster) (ClusterCheck, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	out, err := sshClient{c}.output(ctx, checkScript)
	if err != nil {
		return ClusterCheck{}, err
	}
	kv := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			kv[k] = strings.TrimSpace(v)
		}
	}
	r := ClusterCheck{Home: kv["home"], Arch: kv["arch"], Slurm: kv["slurm"], UV: kv["uv"], Python: kv["python"], Partitions: strings.Fields(kv["parts"])}
	if kv["sbatch"] == "" {
		r.Problems = append(r.Problems, "sbatch isn't on PATH in a login shell. Is this a Slurm login node?")
	}
	if trackingdFor(r.Arch) == "" {
		r.Problems = append(r.Problems, fmt.Sprintf("The app has no tracking server for %s machines.", r.Arch))
	}
	if r.UV == "" && r.Python == "" {
		r.Problems = append(r.Problems, "Neither uv nor python3 is on the login node. Jobs need one to make their environment.")
	}
	if r.Partitions == nil {
		r.Partitions = []string{}
	}
	if r.Problems == nil {
		r.Problems = []string{}
	}
	return r, nil
}

// remoteHome finds the user's home on a cluster once per cluster and host.
var homes struct {
	sync.Mutex
	m map[string]string
}

func (s sshClient) workDir(ctx context.Context) (string, error) {
	key := s.c.Host + ":" + strconv.Itoa(s.c.Port)
	homes.Lock()
	home := homes.m[key]
	homes.Unlock()
	if home == "" {
		out, err := s.output(ctx, `echo "$HOME"`)
		if err != nil {
			return "", err
		}
		home = lastLine(out)
		if !strings.HasPrefix(home, "/") {
			return "", fmt.Errorf("the cluster gave %q as the home folder", home)
		}
		homes.Lock()
		if homes.m == nil {
			homes.m = map[string]string{}
		}
		homes.m[key] = home
		homes.Unlock()
	}
	dir := s.c.WorkDir
	if dir == "" {
		dir = "~/research-companion"
	}
	if rest, ok := strings.CutPrefix(dir, "~/"); ok {
		dir = home + "/" + rest
	} else if !strings.HasPrefix(dir, "/") {
		dir = home + "/" + dir
	}
	return strings.TrimRight(dir, "/"), nil
}
