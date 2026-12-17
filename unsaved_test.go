package main

import (
	"strings"
	"testing"
)

func TestCloseQuestion(t *testing.T) {
	if closeQuestion(nil, 0) != "" {
		t.Fatal("nothing unsaved: no question")
	}
	if q := closeQuestion([]string{"code/a.py"}, 0); !strings.HasPrefix(q, "code/a.py has unsaved") {
		t.Fatal(q)
	}
	if q := closeQuestion([]string{"a", "b"}, 0); !strings.Contains(q, "a\nb") {
		t.Fatal(q)
	}
	if q := closeQuestion(make([]string, 9), 0); !strings.HasPrefix(q, "9 files") {
		t.Fatal(q)
	}
	a := &App{}
	a.SetUnsaved([]string{"x"})
	if len(a.unsaved) != 1 {
		t.Fatal("SetUnsaved didn't record")
	}
	if q := closeQuestion(nil, 2); !strings.HasPrefix(q, "2 launches are still running") || !strings.HasSuffix(q, "Quit anyway?") {
		t.Fatalf("launches only: %q", q)
	}
	if q := closeQuestion([]string{"a.py"}, 1); !strings.Contains(q, "A launch is still running") || !strings.Contains(q, "a.py has unsaved") {
		t.Fatalf("both: %q", q)
	}
}
