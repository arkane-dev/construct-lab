package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// Python language support for the Code view: basedpyright, run as a language server over
// stdio, one per open project. It comes in the Python service's environment, so it needs no
// install of its own. Messages go to the webview as events, one JSON-RPC body each:
//
//	lsp:<id>        a message from the server
//	lsp:<id>:exit   once the server ends

type langServer struct {
	id   string
	root string
	cmd  *exec.Cmd
	in   io.WriteCloser
	wmu  sync.Mutex // one message at a time on stdin
	done chan struct{}
}

type langServers struct {
	mu     sync.Mutex
	next   int
	byID   map[string]*langServer
	byRoot map[string]*langServer
}

// LspInfo tells the webview how to talk to a project's server.
type LspInfo struct {
	ID     string `json:"id"`
	Root   string `json:"root"`   // the project folder, as the server sees it
	Python string `json:"python"` // the project's Python, or "" if it has no .venv
}

func langServerPath() (string, error) {
	data, err := dataDir()
	if err != nil {
		return "", err
	}
	name := filepath.Join(data, "sidecar", "env", "bin", "basedpyright-langserver")
	if runtime.GOOS == "windows" {
		name = filepath.Join(data, "sidecar", "env", "Scripts", "basedpyright-langserver.exe")
	}
	if _, err := os.Stat(name); err != nil {
		return "", errors.New("Python language support comes with the Python service, which isn't installed yet. Start it in Settings")
	}
	return name, nil
}

// LspStart starts the language server for a project, or returns the one already running.
func (a *App) LspStart(root string) (LspInfo, error) {
	p, err := readProject(root)
	if err != nil {
		return LspInfo{}, err
	}
	py := venvPython(p.Path)
	if _, err := os.Stat(py); err != nil {
		py = ""
	}
	s := &a.lsp
	s.mu.Lock()
	defer s.mu.Unlock()
	if ls := s.byRoot[p.Path]; ls != nil {
		return LspInfo{ID: ls.id, Root: p.Path, Python: py}, nil
	}
	bin, err := langServerPath()
	if err != nil {
		return LspInfo{}, err
	}
	cmd := exec.Command(bin, "--stdio")
	cmd.Dir = p.Path
	hideWindow(cmd)
	cmd.Env = os.Environ()
	if py != "" {
		// Lets the server find the project's packages even before it reads its settings.
		cmd.Env = append(cmd.Env, "VIRTUAL_ENV="+filepath.Join(p.Path, ".venv"))
	}
	ownGroup(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return LspInfo{}, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return LspInfo{}, err
	}
	cmd.Stderr = &lineLog{prefix: "lsp: "}
	if err := cmd.Start(); err != nil {
		return LspInfo{}, fmt.Errorf("starting the Python language server: %w", err)
	}
	if s.byID == nil {
		s.byID, s.byRoot = map[string]*langServer{}, map[string]*langServer{}
	}
	s.next++
	ls := &langServer{id: strconv.Itoa(s.next), root: p.Path, cmd: cmd, in: in, done: make(chan struct{})}
	s.byID[ls.id], s.byRoot[p.Path] = ls, ls

	go func() {
		readFrames(out, func(body []byte) {
			if a.ctx != nil {
				wruntime.EventsEmit(a.ctx, "lsp:"+ls.id, string(body))
			}
		})
		_ = cmd.Wait()
		close(ls.done)
		s.mu.Lock()
		if s.byID[ls.id] == ls {
			delete(s.byID, ls.id)
		}
		if s.byRoot[ls.root] == ls {
			delete(s.byRoot, ls.root)
		}
		s.mu.Unlock()
		if a.ctx != nil {
			wruntime.EventsEmit(a.ctx, "lsp:"+ls.id+":exit", nil)
		}
	}()
	return LspInfo{ID: ls.id, Root: p.Path, Python: py}, nil
}

// LspSend passes one JSON-RPC message to the server.
func (a *App) LspSend(id, msg string) error {
	a.lsp.mu.Lock()
	ls := a.lsp.byID[id]
	a.lsp.mu.Unlock()
	if ls == nil {
		return errors.New("the Python language server isn't running")
	}
	return ls.send([]byte(msg))
}

func (ls *langServer) send(body []byte) error {
	ls.wmu.Lock()
	defer ls.wmu.Unlock()
	if _, err := fmt.Fprintf(ls.in, "Content-Length: %d\r\n\r\n", len(body)); err != nil {
		return err
	}
	_, err := ls.in.Write(body)
	return err
}

// LspStop ends a project's server.
func (a *App) LspStop(id string) {
	a.lsp.mu.Lock()
	ls := a.lsp.byID[id]
	a.lsp.mu.Unlock()
	if ls != nil {
		ls.stop()
	}
}

func (ls *langServer) stop() {
	_ = ls.in.Close()
	killGroup(ls.cmd, ls.done)
}

func (s *langServers) stopAll() {
	s.mu.Lock()
	all := make([]*langServer, 0, len(s.byID))
	for _, ls := range s.byID {
		all = append(all, ls)
	}
	s.mu.Unlock()
	for _, ls := range all {
		ls.stop()
	}
}

// readFrames reads LSP messages: headers, a blank line, then Content-Length bytes of body.
func readFrames(r io.Reader, each func([]byte)) {
	br := bufio.NewReaderSize(r, 64*1024)
	for {
		length := -1
		for {
			line, err := br.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				break
			}
			if k, v, ok := strings.Cut(line, ":"); ok && strings.EqualFold(strings.TrimSpace(k), "Content-Length") {
				if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
					length = n
				}
			}
		}
		if length < 0 {
			continue // headers without a length: skip to the next message
		}
		body := make([]byte, length)
		if _, err := io.ReadFull(br, body); err != nil {
			return
		}
		each(body)
	}
}

// lineLog sends a program's stderr to the app's log, a line at a time.
type lineLog struct {
	prefix string
	buf    []byte
}

func (l *lineLog) Write(p []byte) (int, error) {
	l.buf = append(l.buf, p...)
	for {
		i := strings.IndexByte(string(l.buf), '\n')
		if i < 0 {
			break
		}
		log.Print(l.prefix + string(l.buf[:i]))
		l.buf = l.buf[i+1:]
	}
	if len(l.buf) > 4096 {
		log.Print(l.prefix + string(l.buf))
		l.buf = l.buf[:0]
	}
	return len(p), nil
}
