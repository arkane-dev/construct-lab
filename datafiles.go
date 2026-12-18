package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// What data/ held when a launch started: every file's size, time and SHA-256. Kept as
// data.json beside the launch, so a later look can say what changed since.
//
// Hashing big data again each launch would be slow, so hashes are cached by path, size and
// modification time in runs/launches/.hashes.json. Files over maxHashed are compared by
// size and time only.

type DataFile struct {
	Path string `json:"path"` // relative to the project, forward slashes
	Size int64  `json:"size"`
	Mod  int64  `json:"mod"`            // unix ms
	Hash string `json:"hash,omitempty"` // sha256 hex, "" if not hashed
}

const maxHashed = 4 << 30

var hashMu sync.Mutex // one launch at a time updates the cache

type hashKey struct {
	Size int64  `json:"size"`
	Mod  int64  `json:"mod"`
	Hash string `json:"hash"`
}

func hashCachePath(root string) string {
	return filepath.Join(root, "runs", "launches", ".hashes.json")
}

// dataManifest lists data/ now, hashing what the cache doesn't know.
func dataManifest(root string) ([]DataFile, error) {
	hashMu.Lock()
	defer hashMu.Unlock()
	cache := map[string]hashKey{}
	if b, err := os.ReadFile(hashCachePath(root)); err == nil {
		json.Unmarshal(b, &cache)
	}
	data := filepath.Join(root, "data")
	out := []DataFile{}
	seen := map[string]hashKey{}
	err := filepath.WalkDir(data, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) && path == data {
				return filepath.SkipAll
			}
			return nil
		}
		if hiddenNames[d.Name()] {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() || !d.Type().IsRegular() || d.Name() == ".gitkeep" {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		rel := filepath.ToSlash(mustRel(root, path))
		f := DataFile{Path: rel, Size: info.Size(), Mod: info.ModTime().UnixMilli()}
		if c, ok := cache[rel]; ok && c.Size == f.Size && c.Mod == f.Mod {
			f.Hash = c.Hash
		} else if f.Size <= maxHashed {
			f.Hash, _ = hashFile(path)
		}
		if f.Hash != "" {
			seen[rel] = hashKey{f.Size, f.Mod, f.Hash}
		}
		out = append(out, f)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	// The cache holds only files that still exist, so it doesn't grow without end.
	if b, err := json.Marshal(seen); err == nil {
		os.MkdirAll(filepath.Dir(hashCachePath(root)), 0o755)
		os.WriteFile(hashCachePath(root), b, 0o644)
	}
	return out, nil
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func sameFile(a, b DataFile) bool {
	if a.Hash != "" && b.Hash != "" {
		return a.Hash == b.Hash
	}
	return a.Size == b.Size && a.Mod == b.Mod
}

// Drift is what changed since a launch: in data/ and in the project's packages.
type Drift struct {
	DataRecorded bool            `json:"dataRecorded"` // older launches have no data.json
	Changed      []string        `json:"changed"`
	Added        []string        `json:"added"`
	Removed      []string        `json:"removed"`
	Packages     []PackageChange `json:"packages"`
	PackagesOK   bool            `json:"packagesOk"` // false if they couldn't be read
	Python       [2]string       `json:"python"`     // then, now
}

type PackageChange struct {
	Name string `json:"name"`
	Then string `json:"then"` // "" if added since
	Now  string `json:"now"`  // "" if removed since
}

// LaunchDrift says what changed in data/ and the packages since a launch started.
func (a *App) LaunchDrift(root, id string) (Drift, error) {
	l, err := readLaunch(root, id)
	if err != nil {
		return Drift{}, err
	}
	d := Drift{Changed: []string{}, Added: []string{}, Removed: []string{}, Packages: []PackageChange{}}
	if b, err := os.ReadFile(filepath.Join(launchDir(root, id), "data.json")); err == nil {
		var then []DataFile
		if json.Unmarshal(b, &then) == nil {
			now, err := dataManifest(root)
			if err != nil {
				return Drift{}, err
			}
			d.DataRecorded = true
			d.Changed, d.Added, d.Removed = diffData(then, now)
		}
	}
	thenPk, err := os.ReadFile(filepath.Join(launchDir(root, id), "requirements.txt"))
	if err == nil {
		tmp, err := os.CreateTemp("", "rc-freeze-*.txt")
		if err == nil {
			tmp.Close()
			defer os.Remove(tmp.Name())
			if v, err := freeze(venvPython(root), tmp.Name()); err == nil {
				nowPk, _ := os.ReadFile(tmp.Name())
				d.Packages = diffPackages(string(thenPk), string(nowPk))
				d.Python = [2]string{l.Python, v}
				d.PackagesOK = true
			}
		}
	}
	return d, nil
}

func diffData(then, now []DataFile) (changed, added, removed []string) {
	changed, added, removed = []string{}, []string{}, []string{}
	old := map[string]DataFile{}
	for _, f := range then {
		old[f.Path] = f
	}
	for _, f := range now {
		if o, ok := old[f.Path]; !ok {
			added = append(added, f.Path)
		} else if !sameFile(o, f) {
			changed = append(changed, f.Path)
		}
		delete(old, f.Path)
	}
	for p := range old {
		removed = append(removed, p)
	}
	sort.Strings(removed)
	return
}

func parsePackages(text string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line, _, _ = strings.Cut(line, ";") // a platform marker, from freeze.py
		name, ver, _ := strings.Cut(strings.TrimSpace(line), "==")
		out[strings.ToLower(name)] = strings.TrimSpace(ver)
	}
	return out
}

func diffPackages(then, now string) []PackageChange {
	a, b := parsePackages(then), parsePackages(now)
	out := []PackageChange{}
	for n, v := range a {
		if w := b[n]; w != v {
			out = append(out, PackageChange{Name: n, Then: v, Now: w})
		}
	}
	for n, w := range b {
		if _, ok := a[n]; !ok {
			out = append(out, PackageChange{Name: n, Now: w})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
