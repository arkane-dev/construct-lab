//go:build !windows

package main

import (
	"encoding/base64"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type sink struct {
	mu   sync.Mutex
	out  strings.Builder
	exit chan int
}

func (s *sink) emit(name string, data any) {
	if strings.HasSuffix(name, ":exit") {
		s.exit <- data.(int)
		return
	}
	b, _ := base64.StdEncoding.DecodeString(data.(string))
	s.mu.Lock()
	s.out.Write(b)
	s.mu.Unlock()
}

func (s *sink) text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.out.String()
}

func TestTerminalRoundTrip(t *testing.T) {
	var ts terminals
	s := &sink{exit: make(chan int, 1)}
	dir := t.TempDir()
	id, err := ts.start(dir, []string{"/bin/sh"}, 80, 24, nil, s.emit)
	if err != nil {
		t.Fatal(err)
	}
	term, _ := ts.get(id)
	term.pty.Write([]byte("echo hi-$((40+2)); pwd; stty size; exit 3\n"))
	select {
	case code := <-s.exit:
		if code != 3 {
			t.Errorf("exit code %d, want 3", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the shell didn't exit")
	}
	out := s.text()
	for _, want := range []string{"hi-42", dir, "24 80"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if _, err := ts.get(id); err == nil {
		t.Error("an ended terminal should be gone")
	}
}

func TestTerminalKeepsLastOutput(t *testing.T) {
	var ts terminals
	s := &sink{exit: make(chan int, 1)}
	// Prints a lot and exits at once: nothing may be cut off.
	_, err := ts.start(t.TempDir(), []string{"/bin/sh", "-c", "seq 1 20000; echo END-OF-OUTPUT"}, 80, 24, nil, s.emit)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-s.exit:
	case <-time.After(10 * time.Second):
		t.Fatal("no exit")
	}
	if !strings.Contains(s.text(), "END-OF-OUTPUT") {
		t.Fatalf("the last line was lost; got %d bytes", len(s.text()))
	}
}

func TestTerminalClose(t *testing.T) {
	a := &App{}
	s := &sink{exit: make(chan int, 1)}
	id, err := a.terms.start(t.TempDir(), []string{"/bin/sh"}, 80, 24, nil, s.emit)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.TermClose(id); err != nil {
		t.Fatal(err)
	}
	select {
	case <-s.exit:
	case <-time.After(10 * time.Second):
		t.Fatal("closing didn't end the program")
	}
}

func TestTermStartNeedsProject(t *testing.T) {
	a := &App{}
	if _, err := a.TermStart(t.TempDir(), "shell", 80, 24); err == nil {
		t.Fatal("a folder that isn't a project should be refused")
	}
	_, root := project(t)
	if _, err := a.TermStart(root, "rm -rf", 80, 24); err == nil {
		t.Fatal("unknown kinds should be refused")
	}
}

func TestFullPath(t *testing.T) {
	abs := filepath.Join(t.TempDir(), "x")
	if got := fullPath(abs); got != abs {
		t.Errorf("an absolute path changed: %q", got)
	}
	if got := fullPath("no-such-command-here"); got != "no-such-command-here" {
		t.Errorf("an unknown name changed: %q", got)
	}
	got := fullPath("go")
	if !filepath.IsAbs(got) {
		t.Errorf("go on PATH: got %q, want a full path", got)
	}
}
