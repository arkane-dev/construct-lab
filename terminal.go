package main

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/aymanbagabas/go-pty"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// Terminals for the Code view: a shell, or Claude Code, in a pseudo-terminal in the project
// folder. Output goes to the webview as events, base64-encoded so a UTF-8 character split
// across two reads arrives intact:
//
//	term:<id>        output bytes, base64
//	term:<id>:exit   the exit code, once the program ends

type terminal struct {
	pty  pty.Pty
	cmd  *pty.Cmd
	once sync.Once
}

// end stops the program and closes the terminal. Safe to call more than once, from any goroutine.
func (t *terminal) end() {
	t.once.Do(func() {
		if t.cmd.Process != nil {
			_ = t.cmd.Process.Kill()
		}
		_ = t.pty.Close()
	})
}

type terminals struct {
	mu   sync.Mutex
	next int
	open map[string]*terminal
}

// TermKinds says what can be started here: a shell always, Claude Code if it's installed.
type TermKinds struct {
	Shell  string `json:"shell"`
	Claude string `json:"claude"` // the path of the claude command, or "" if it isn't on PATH
}

func shellCommand() []string {
	if runtime.GOOS == "windows" {
		if p, err := exec.LookPath("pwsh.exe"); err == nil {
			return []string{p, "-NoLogo"}
		}
		return []string{"powershell.exe", "-NoLogo"}
	}
	if s := os.Getenv("SHELL"); s != "" {
		return []string{s, "-l"}
	}
	for _, s := range []string{"/bin/bash", "/bin/zsh", "/bin/sh"} {
		if _, err := os.Stat(s); err == nil {
			return []string{s, "-l"}
		}
	}
	return []string{"sh"}
}

// fullPath finds a bare command name on PATH. Anything else, or a name not found, is kept.
func fullPath(name string) string {
	if filepath.IsAbs(name) || strings.ContainsAny(name, `/\`) {
		return name
	}
	if p, err := exec.LookPath(name); err == nil {
		if abs, err := filepath.Abs(p); err == nil {
			return abs
		}
		return p
	}
	return name
}

func (a *App) TermKinds() TermKinds {
	k := TermKinds{Shell: shellCommand()[0]}
	if p, err := exec.LookPath("claude"); err == nil {
		k.Claude = p
	}
	return k
}

// TermStart starts a shell ("shell") or Claude Code ("claude") in the project folder and
// returns the terminal's id.
func (a *App) TermStart(root, kind string, cols, rows int) (string, error) {
	p, err := readProject(root)
	if err != nil {
		return "", err
	}
	argv := shellCommand()
	switch kind {
	case "shell":
	case "claude":
		path, err := exec.LookPath("claude")
		if err != nil {
			return "", errors.New("Claude Code isn't installed, or isn't on PATH. See https://claude.com/claude-code")
		}
		argv = []string{path}
	default:
		return "", fmt.Errorf("unknown terminal kind %q", kind)
	}
	// Runs logged with mlflow from this terminal go to the project's tracking server.
	var extra []string
	if ts, err := a.tracking.get(p.Path); err == nil {
		extra = ts.env()
	}
	return a.terms.start(p.Path, argv, cols, rows, extra, func(name string, data any) {
		if a.ctx != nil {
			wruntime.EventsEmit(a.ctx, name, data)
		}
	})
}

func (t *terminals) start(dir string, argv []string, cols, rows int, env []string, emit func(string, any)) (string, error) {
	pt, err := pty.New()
	if err != nil {
		return "", err
	}
	if cols > 0 && rows > 0 {
		_ = pt.Resize(cols, rows)
	}
	// A full path: go-pty on Windows looks a bare name up in cmd.Dir first, and then fails
	// with "C:\\project\\powershell.exe: file does not exist".
	cmd := pt.Command(fullPath(argv[0]), argv[1:]...)
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), "TERM=xterm-256color", "COLORTERM=truecolor", "TERM_PROGRAM=research-companion"), env...)
	if err := cmd.Start(); err != nil {
		pt.Close()
		return "", err
	}
	t.mu.Lock()
	t.next++
	id := fmt.Sprintf("t%d", t.next)
	if t.open == nil {
		t.open = map[string]*terminal{}
	}
	term := &terminal{pty: pt, cmd: cmd}
	t.open[id] = term
	t.mu.Unlock()

	drained := make(chan struct{})
	go func() {
		defer close(drained)
		buf := make([]byte, 32<<10)
		for {
			n, err := pt.Read(buf)
			if n > 0 {
				emit("term:"+id, base64.StdEncoding.EncodeToString(buf[:n]))
			}
			if err != nil {
				break
			}
		}
	}()
	go func() {
		code := 0
		if err := cmd.Wait(); err != nil {
			code = -1
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				code = ee.ExitCode()
			}
		} else if cmd.ProcessState != nil {
			code = cmd.ProcessState.ExitCode()
		}
		// Let the last output through before the terminal closes. The reader may not see an
		// end of file on every OS while the terminal is open, so it gets half a second.
		select {
		case <-drained:
		case <-time.After(500 * time.Millisecond):
		}
		term.end()
		t.mu.Lock()
		delete(t.open, id)
		t.mu.Unlock()
		emit("term:"+id+":exit", code)
	}()
	return id, nil
}

func (t *terminals) get(id string) (*terminal, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if term, ok := t.open[id]; ok {
		return term, nil
	}
	return nil, fmt.Errorf("terminal %s has ended", id)
}

// TermWrite sends keystrokes (or pasted text) to the terminal.
func (a *App) TermWrite(id, data string) error {
	term, err := a.terms.get(id)
	if err != nil {
		return err
	}
	_, err = term.pty.Write([]byte(data))
	return err
}

// TermResize tells the program the terminal's new size.
func (a *App) TermResize(id string, cols, rows int) error {
	term, err := a.terms.get(id)
	if err != nil {
		return err
	}
	return term.pty.Resize(cols, rows)
}

// TermClose ends the program. The exit event still follows.
func (a *App) TermClose(id string) error {
	term, err := a.terms.get(id)
	if err != nil {
		return nil // already gone
	}
	term.end()
	return nil
}

func (t *terminals) closeAll() {
	t.mu.Lock()
	list := make([]*terminal, 0, len(t.open))
	for _, term := range t.open {
		list = append(list, term)
	}
	t.mu.Unlock()
	for _, term := range list {
		term.end()
	}
}
