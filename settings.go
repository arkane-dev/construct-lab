package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/arkane-dev/neondeck/llm"
)

// Settings are user preferences, stored as JSON in the OS config dir
// (~/.config/<app>/settings.json on Linux). Add fields freely; missing fields get defaults.
type Settings struct {
	Accent    string  `json:"accent"`    // NEONDECK accent: magenta | cyan | yellow | red | violet | jade | gold
	GlowSize  float64 `json:"glowSize"`  // multiplies --nd-glow-size; 0 = off
	Scanlines bool    `json:"scanlines"` // CRT overlay on the whole window
	// AutoUpdate checks GitHub for a new release once a day at startup. Updating is always the user's call.
	AutoUpdate      bool   `json:"autoUpdate"`
	LastUpdateCheck string `json:"lastUpdateCheck"` // RFC 3339, set by the app

	// Models. Providers hold API keys, so the settings file is written owner-only (0600).
	Providers       []llm.Config `json:"providers"`
	DefaultProvider string       `json:"defaultProvider"` // a provider id
	DefaultModel    string       `json:"defaultModel"`
	// Claim checks in Q&A and reviews. Empty means the default provider and model. A second model
	// that didn't write the text is a fairer judge of it.
	CheckProvider string `json:"checkProvider"`
	CheckModel    string `json:"checkModel"`
	// Paper edits and section drafts. Empty means the default provider and model.
	WriteProvider string `json:"writeProvider"`
	WriteModel    string `json:"writeModel"`

	// Projects, most recent first. Paths to project folders.
	RecentProjects []string `json:"recentProjects"`
	// LibraryPath is the paper library's folder. Empty means ~/Research/library.
	LibraryPath string `json:"libraryPath"`
	LastProject string `json:"lastProject"`

	// Slurm clusters for launches, reached over SSH.
	Clusters []Cluster `json:"clusters"`
}

func defaultSettings() Settings {
	return Settings{
		Accent: "magenta", GlowSize: 1, Scanlines: false, AutoUpdate: true,
		// Ollama on this machine works with no key, so a new install can try a model at once.
		Providers:       []llm.Config{{ID: "ollama", Kind: llm.OpenAI, Name: "Ollama (this machine)", BaseURL: "http://localhost:11434/v1"}},
		DefaultProvider: "ollama",
	}
}

type SettingsStore struct {
	mu   sync.Mutex
	path string
}

func NewSettingsStore(app string) *SettingsStore {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return &SettingsStore{path: filepath.Join(dir, app, "settings.json")}
}

func (s *SettingsStore) Path() string { return s.path }

// Load returns saved settings, or defaults if none exist or the file is unreadable.
func (s *SettingsStore) Load() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := defaultSettings()
	b, err := os.ReadFile(s.path)
	if err != nil {
		return out
	}
	// Lists replace the defaults whole. Unmarshalling into a default list would merge the saved
	// entries into the default ones, field by field.
	def := out.Providers
	out.Providers = nil
	_ = json.Unmarshal(b, &out) // keep defaults for anything missing or malformed
	var keys map[string]json.RawMessage
	if json.Unmarshal(b, &keys) == nil {
		if _, saved := keys["providers"]; !saved {
			out.Providers = def
		}
	}
	if out.Providers == nil {
		out.Providers = []llm.Config{}
	}
	if out.RecentProjects == nil {
		out.RecentProjects = []string{}
	}
	return out
}

// Save writes atomically (temp file + rename) so a crash never leaves half a file.
func (s *SettingsStore) Save(v Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
