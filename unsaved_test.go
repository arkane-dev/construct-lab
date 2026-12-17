package main

import (
	"strings"
	"testing"
)

func TestCloseQuestion(t *testing.T) {
	if closeQuestion(nil) != "" {
		t.Fatal("nothing unsaved: no question")
	}
	if q := closeQuestion([]string{"code/a.py"}); !strings.HasPrefix(q, "code/a.py has unsaved") {
		t.Fatal(q)
	}
	if q := closeQuestion([]string{"a", "b"}); !strings.Contains(q, "a\nb") {
		t.Fatal(q)
	}
	if q := closeQuestion(make([]string, 9)); !strings.HasPrefix(q, "9 files") {
		t.Fatal(q)
	}
	a := &App{}
	a.SetUnsaved([]string{"x"})
	if len(a.unsaved) != 1 {
		t.Fatal("SetUnsaved didn't record")
	}
}
