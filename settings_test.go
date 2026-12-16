package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/arkane-dev/neondeck/llm"
)

func TestSettingsRoundTrip(t *testing.T) {
	s := &SettingsStore{path: filepath.Join(t.TempDir(), "x", "settings.json")}
	got := s.Load()
	if len(got.Providers) != 1 || got.Providers[0].ID != "ollama" || got.DefaultProvider != "ollama" {
		t.Fatalf("missing file should load defaults with Ollama, got %+v", got)
	}
	want := Settings{
		Accent: "jade", GlowSize: 0.5, Scanlines: true,
		Providers:      []llm.Config{{ID: "c", Kind: llm.Anthropic, Name: "Claude", APIKey: "secret"}},
		RecentProjects: []string{"/tmp/p"},
	}
	if err := s.Save(want); err != nil {
		t.Fatal(err)
	}
	if got := s.Load(); !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip: got %+v want %+v", got, want)
	}
	fi, err := os.Stat(s.path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("settings hold API keys, so the file must be 0600, got %v", fi.Mode().Perm())
	}
}
