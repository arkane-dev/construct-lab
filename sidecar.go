package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// The Python service ships inside the app binary as source. On start it's unpacked to the
// app's data folder (once per version), and uv runs it in a locked environment. uv installs
// Python 3.12 and the packages itself, so the machine needs only uv.
//
// Explicit patterns: a directory pattern would skip files that start with "_", like __init__.py.
//
//go:embed sidecar/pyproject.toml sidecar/uv.lock sidecar/src/rc_sidecar/*.py sidecar/src/rc_sidecar/library/*.py sidecar/src/rc_sidecar/groups/*.py sidecar/src/rc_sidecar/index/*.py sidecar/src/rc_sidecar/qa/*.py sidecar/src/rc_sidecar/review/*.py sidecar/src/rc_sidecar/paper/*.py sidecar/src/rc_sidecar/kernels/*.py sidecar/src/rc_sidecar/stats/*.py sidecar/src/rc_sidecar/data/*.py sidecar/src/cyberpunk_shared/*.py sidecar/src/cyberpunk_shared/phrases/*.py
var sidecarFS embed.FS

type SidecarStatus struct {
	State string   `json:"state"` // starting | ready | error | stopped
	Port  int      `json:"port"`
	Error string   `json:"error"`
	Log   []string `json:"log"` // the last lines the service and uv wrote, for the UI
}

type Sidecar struct {
	app *App

	mu     sync.Mutex
	status SidecarStatus
	token  string
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	done   chan struct{}
}

const sidecarLogLines = 200

// dataDir is where the app keeps large, rebuildable things: the service and its environment.
func dataDir() (string, error) {
	switch runtime.GOOS {
	case "linux":
		if d := os.Getenv("XDG_DATA_HOME"); d != "" {
			return filepath.Join(d, appName), nil
		}
		home, err := os.UserHomeDir()
		return filepath.Join(home, ".local", "share", appName), err
	case "windows":
		return filepath.Join(os.Getenv("LOCALAPPDATA"), appName), nil
	default: // darwin
		d, err := os.UserConfigDir() // ~/Library/Application Support
		return filepath.Join(d, appName), err
	}
}

// unpack writes the embedded service to <data>/sidecar/src-<hash>, if it isn't there yet.
func unpackSidecar(root string) (string, error) {
	h := sha256.New()
	var files []string
	_ = fs.WalkDir(sidecarFS, ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, p)
		}
		return nil
	})
	for _, f := range files {
		b, _ := sidecarFS.ReadFile(f)
		h.Write([]byte(f))
		h.Write(b)
	}
	dir := filepath.Join(root, "sidecar", "src-"+hex.EncodeToString(h.Sum(nil))[:12])
	if _, err := os.Stat(filepath.Join(dir, ".complete")); err == nil {
		return dir, nil
	}
	for _, f := range files {
		b, _ := sidecarFS.ReadFile(f)
		out := filepath.Join(dir, strings.TrimPrefix(f, "sidecar/"))
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(out, b, 0o644); err != nil {
			return "", err
		}
	}
	return dir, os.WriteFile(filepath.Join(dir, ".complete"), nil, 0o644)
}

// findUV looks on PATH, then where uv's installers put it. An app opened from the desktop
// may not get the shell's PATH (macOS), so the usual folders are checked by name.
func findUV(root string) (string, error) {
	if p, err := exec.LookPath("uv"); err == nil {
		return p, nil
	}
	for _, p := range uvPlaces(root) {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p, nil
		}
	}
	return "", errors.New(uvMissing)
}

const uvMissing = "uv isn't installed. The app needs it to run Python. " +
	"Install it from https://docs.astral.sh/uv/getting-started/installation/ and restart the app"

func uvPlaces(root string) []string {
	name := "uv"
	if runtime.GOOS == "windows" {
		name = "uv.exe"
	}
	dirs := []string{filepath.Join(root, "bin")}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".local", "bin"), filepath.Join(home, ".cargo", "bin"))
	}
	if v := os.Getenv("XDG_BIN_HOME"); v != "" {
		dirs = append(dirs, v)
	}
	if runtime.GOOS == "darwin" {
		dirs = append(dirs, "/opt/homebrew/bin", "/usr/local/bin")
	}
	if runtime.GOOS == "windows" {
		if v := os.Getenv("LOCALAPPDATA"); v != "" {
			dirs = append(dirs, filepath.Join(v, "Microsoft", "WinGet", "Links"))
		}
	}
	out := make([]string, len(dirs))
	for i, d := range dirs {
		out[i] = filepath.Join(d, name)
	}
	return out
}

func newToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Sidecar) set(f func(*SidecarStatus)) {
	s.mu.Lock()
	f(&s.status)
	st := s.snapshot()
	s.mu.Unlock()
	if s.app.ctx != nil {
		wruntime.EventsEmit(s.app.ctx, "sidecar:status", st)
	}
}

// snapshot copies the status. Call with s.mu held.
func (s *Sidecar) snapshot() SidecarStatus {
	st := s.status
	st.Log = append([]string(nil), s.status.Log...)
	return st
}

func (s *Sidecar) logLine(line string) {
	s.set(func(st *SidecarStatus) {
		st.Log = append(st.Log, line)
		if len(st.Log) > sidecarLogLines {
			st.Log = st.Log[len(st.Log)-sidecarLogLines:]
		}
	})
}

func (s *Sidecar) fail(err error) {
	s.set(func(st *SidecarStatus) { st.State, st.Error, st.Port = "error", err.Error(), 0 })
}

// Start launches the service and waits for it to answer. Safe to call again after a stop.
func (s *Sidecar) Start() {
	s.mu.Lock()
	if s.cmd != nil {
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	s.set(func(st *SidecarStatus) { *st = SidecarStatus{State: "starting"} })

	root, err := dataDir()
	if err != nil {
		s.fail(err)
		return
	}
	src, err := unpackSidecar(root)
	if err != nil {
		s.fail(fmt.Errorf("unpacking the service: %w", err))
		return
	}
	uv, err := findUV(root)
	if err != nil {
		s.fail(err)
		return
	}
	token := newToken()
	cmd := exec.Command(uv, "run", "--frozen", "--no-dev", "--project", src, "--python", "3.12", "python", "-m", "rc_sidecar")
	cmd.Dir = src
	// Without this, Windows opens a console window for uv, and its children share it.
	hideWindow(cmd)
	cmd.Env = append(os.Environ(),
		"RC_TOKEN="+token,
		"PYTHONPATH="+filepath.Join(src, "src"),
		"PYTHONUNBUFFERED=1",
		"PYTHONUTF8=1", // the log pipe in UTF-8 on Windows too
		// One environment for every version of the service: uv syncs it to the lock on start.
		"UV_PROJECT_ENVIRONMENT="+filepath.Join(root, "sidecar", "env"),
		"RC_LIBRARY="+s.app.libraryRoot(),
		"RC_DATA="+root,
		"RC_UV="+uv, // kernels make project environments with the same uv
	)
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	stderr, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		s.fail(fmt.Errorf("starting the service: %w", err))
		return
	}
	done := make(chan struct{})
	s.mu.Lock()
	s.cmd, s.stdin, s.token, s.done = cmd, stdin, token, done
	s.mu.Unlock()

	ready := make(chan int, 1)
	go s.pipe(stderr, nil)
	go s.pipe(stdout, ready)
	go func() {
		err := cmd.Wait()
		s.mu.Lock()
		s.cmd, s.stdin = nil, nil
		wasReady := s.status.State == "ready"
		starting := s.status.State == "starting"
		s.mu.Unlock()
		close(done)
		msg := "the service stopped"
		if err != nil {
			msg = fmt.Sprintf("the service exited: %v", err)
		}
		if wasReady || starting {
			s.fail(errors.New(msg))
		}
	}()

	// The first start installs Python and the packages, so allow it time.
	select {
	case port := <-ready:
		if err := s.waitHealthy(port, 30*time.Second); err != nil {
			s.fail(err)
			s.Stop()
			return
		}
		s.set(func(st *SidecarStatus) { st.State, st.Port, st.Error = "ready", port, "" })
	case <-done:
	case <-time.After(10 * time.Minute):
		s.fail(errors.New("the service took more than 10 minutes to start"))
		s.Stop()
	}
}

// pipe copies a stream into the log. On stdout it also watches for the ready line.
func (s *Sidecar) pipe(r io.Reader, ready chan<- int) {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := sc.Text()
		var port int
		if ready != nil {
			if _, err := fmt.Sscanf(line, "RC_READY %d", &port); err == nil {
				ready <- port
				ready = nil
				continue
			}
		}
		s.logLine(line)
	}
}

func (s *Sidecar) waitHealthy(port int, within time.Duration) error {
	deadline := time.Now().Add(within)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, err := s.get(ctx, port, "/health")
		cancel()
		if err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the service didn't answer: %w", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (s *Sidecar) get(ctx context.Context, port int, path string) ([]byte, error) {
	return s.request(ctx, port, http.MethodGet, path, "")
}

func (s *Sidecar) request(ctx context.Context, port int, method, path, body string) ([]byte, error) {
	s.mu.Lock()
	token := s.token
	s.mu.Unlock()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, fmt.Sprintf("http://127.0.0.1:%d%s", port, path), r)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if res.StatusCode < 200 || res.StatusCode > 299 { // 202 Accepted starts background work
		return nil, fmt.Errorf("%s", serviceError(res.Status, b))
	}
	return b, err
}

// serviceError pulls FastAPI's {"detail": "..."} message out of an error response.
func serviceError(status string, body []byte) string {
	var e struct {
		Detail any    `json:"detail"`
		Error  string `json:"error"`
	}
	if json.Unmarshal(body, &e) == nil {
		if d, ok := e.Detail.(string); ok && d != "" {
			return d
		}
		if e.Error != "" {
			return e.Error
		}
	}
	return status + ": " + strings.TrimSpace(string(body))
}

// Stop closes the service's stdin, which makes it exit, then kills it if it hasn't.
func (s *Sidecar) Stop() {
	s.mu.Lock()
	cmd, stdin, done := s.cmd, s.stdin, s.done
	s.mu.Unlock()
	if cmd == nil {
		return
	}
	s.set(func(st *SidecarStatus) { st.State, st.Port = "stopped", 0 })
	_ = stdin.Close()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		_ = cmd.Process.Kill()
		<-done
	}
	s.set(func(st *SidecarStatus) { st.State, st.Port, st.Error = "stopped", 0, "" })
}

// Bindings.

func (a *App) SidecarStatus() SidecarStatus {
	a.sidecar.mu.Lock()
	defer a.sidecar.mu.Unlock()
	return a.sidecar.snapshot()
}

func (a *App) SidecarRestart() {
	a.sidecar.Stop()
	go a.sidecar.Start()
}

// Call sends one request to the Python service and returns its JSON (or text) answer.
// Long imports and lookups are allowed two minutes.
func (a *App) Call(method, path, body string) (string, error) {
	st := a.SidecarStatus()
	if st.State != "ready" {
		return "", fmt.Errorf("the Python service is %s", st.State)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	b, err := a.sidecar.request(ctx, st.Port, method, path, body)
	return string(b), err
}

// SidecarHealth asks the running service for its health report, as JSON.
func (a *App) SidecarHealth() (string, error) {
	st := a.SidecarStatus()
	if st.State != "ready" {
		return "", fmt.Errorf("the service is %s", st.State)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	b, err := a.sidecar.get(ctx, st.Port, "/health")
	return string(b), err
}

// libraryRoot is the paper library's folder, from the settings or the default.
func (a *App) libraryRoot() string {
	if p := a.settings.Load().LibraryPath; p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Research", "library")
}

func (a *App) LibraryRoot() string { return a.libraryRoot() }
