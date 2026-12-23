package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

// The Code view's file access: list, read, write, create, rename and delete inside a project.
// Every call names the project folder, which must hold research.toml, and a path relative to it.
// Paths can't climb out of the project. Symlinks the user made inside it are followed: a
// data folder linked to another disk is theirs to use.

// MaxTextFile is the largest file the editor opens.
const MaxTextFile = 5 << 20

// Folders that are never shown: tools' caches and environments, not the user's work.
var hiddenNames = map[string]bool{
	".git": true, ".venv": true, "venv": true, "node_modules": true, "__pycache__": true, ".mypy_cache": true,
	".pytest_cache": true, ".ruff_cache": true, ".ipynb_checkpoints": true, ".DS_Store": true, ".svelte-kit": true,
}

type FileEntry struct {
	Name string `json:"name"`
	Path string `json:"path"` // relative to the project, with forward slashes
	Dir  bool   `json:"dir"`
	Size int64  `json:"size"`
	Mod  int64  `json:"mod"` // unix milliseconds
}

type FileText struct {
	Path   string `json:"path"`
	Text   string `json:"text"`
	Mod    int64  `json:"mod"`
	Size   int64  `json:"size"`
	Binary bool   `json:"binary"` // not shown: it isn't UTF-8 text
	TooBig bool   `json:"tooBig"` // not shown: larger than MaxTextFile
	// "windows-1252": not shown, but text in that older encoding, which ConvertToUTF8 fixes.
	Encoding string `json:"encoding,omitempty"`
}

// ErrChanged: the file changed on disk since it was opened. Saving would lose that change.
var ErrChanged = errors.New("the file changed on disk since you opened it")

func resolveIn(root, rel string) (string, error) {
	if _, err := readProject(root); err != nil {
		return "", err
	}
	root = filepath.Clean(root)
	rel = filepath.FromSlash(strings.TrimPrefix(rel, "/"))
	full := filepath.Join(root, rel)
	back, err := filepath.Rel(root, full)
	if err != nil || back == ".." || strings.HasPrefix(back, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%q is outside the project", rel)
	}
	return full, nil
}

func relOf(root, full string) string {
	r, _ := filepath.Rel(filepath.Clean(root), full)
	if r == "." {
		return ""
	}
	return filepath.ToSlash(r)
}

// ListDir lists a folder: folders first, then files, each by name.
func (a *App) ListDir(root, rel string) ([]FileEntry, error) {
	dir, err := resolveIn(root, rel)
	if err != nil {
		return nil, err
	}
	items, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := []FileEntry{}
	for _, it := range items {
		if hiddenNames[it.Name()] {
			continue
		}
		full := filepath.Join(dir, it.Name())
		info, err := os.Stat(full) // follows symlinks
		if err != nil {
			continue
		}
		out = append(out, FileEntry{Name: it.Name(), Path: relOf(root, full), Dir: info.IsDir(), Size: info.Size(),
			Mod: info.ModTime().UnixMilli()})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// ReadText opens a file for the editor. Binary and very large files come back without text.
func (a *App) ReadText(root, rel string) (FileText, error) {
	full, err := resolveIn(root, rel)
	if err != nil {
		return FileText{}, err
	}
	info, err := os.Stat(full)
	if err != nil {
		return FileText{}, err
	}
	if info.IsDir() {
		return FileText{}, fmt.Errorf("%s is a folder", rel)
	}
	out := FileText{Path: relOf(root, full), Mod: info.ModTime().UnixMilli(), Size: info.Size()}
	if info.Size() > MaxTextFile {
		out.TooBig = true
		return out, nil
	}
	b, err := os.ReadFile(full)
	if err != nil {
		return FileText{}, err
	}
	if bytes.IndexByte(b, 0) >= 0 || !utf8.Valid(b) {
		out.Binary = true
		if _, ok := legacyText(b); ok {
			out.Encoding = legacyEncoding
		}
		return out, nil
	}
	out.Text = string(b)
	return out, nil
}

// WriteText saves a file, replacing it in one step so a crash never leaves half a file.
// expectMod is the Mod from when the file was read (0 for a new file): if the file has
// changed since, nothing is written and the error is ErrChanged.
func (a *App) WriteText(root, rel, text string, expectMod int64) (FileText, error) {
	full, err := resolveIn(root, rel)
	if err != nil {
		return FileText{}, err
	}
	mode := os.FileMode(0o644)
	if info, err := os.Stat(full); err == nil {
		if info.IsDir() {
			return FileText{}, fmt.Errorf("%s is a folder", rel)
		}
		if expectMod != 0 && info.ModTime().UnixMilli() != expectMod {
			return FileText{}, ErrChanged
		}
		mode = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(full), "."+filepath.Base(full)+".*.tmp")
	if err != nil {
		return FileText{}, err
	}
	_, werr := tmp.WriteString(text)
	cerr := tmp.Close()
	if werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Chmod(tmp.Name(), mode)
	}
	if werr == nil {
		// Keep a symlinked file a symlink: write through to its target.
		target := full
		if t, err := filepath.EvalSymlinks(full); err == nil {
			target = t
		}
		werr = os.Rename(tmp.Name(), target)
	}
	if werr != nil {
		os.Remove(tmp.Name())
		return FileText{}, werr
	}
	info, _ := os.Stat(full)
	return FileText{Path: relOf(root, full), Text: text, Mod: info.ModTime().UnixMilli(), Size: info.Size()}, nil
}

// NewFile makes an empty file. It fails if the name is taken.
func (a *App) NewFile(root, rel string) (FileEntry, error) {
	full, err := resolveIn(root, rel)
	if err != nil {
		return FileEntry{}, err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return FileEntry{}, err
	}
	f, err := os.OpenFile(full, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return FileEntry{}, fmt.Errorf("%s already exists", rel)
		}
		return FileEntry{}, err
	}
	f.Close()
	info, _ := os.Stat(full)
	return FileEntry{Name: filepath.Base(full), Path: relOf(root, full), Mod: info.ModTime().UnixMilli()}, nil
}

// NewFolder makes a folder, and any missing parents.
func (a *App) NewFolder(root, rel string) (FileEntry, error) {
	full, err := resolveIn(root, rel)
	if err != nil {
		return FileEntry{}, err
	}
	if _, err := os.Stat(full); err == nil {
		return FileEntry{}, fmt.Errorf("%s already exists", rel)
	}
	if err := os.MkdirAll(full, 0o755); err != nil {
		return FileEntry{}, err
	}
	return FileEntry{Name: filepath.Base(full), Path: relOf(root, full), Dir: true}, nil
}

// RenamePath moves a file or folder within the project. It never replaces something already there.
func (a *App) RenamePath(root, from, to string) (FileEntry, error) {
	src, err := resolveIn(root, from)
	if err != nil {
		return FileEntry{}, err
	}
	dst, err := resolveIn(root, to)
	if err != nil {
		return FileEntry{}, err
	}
	if src == filepath.Clean(root) {
		return FileEntry{}, errors.New("the project folder itself can't be renamed here")
	}
	if _, err := os.Lstat(dst); err == nil {
		return FileEntry{}, fmt.Errorf("%s already exists", to)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return FileEntry{}, err
	}
	if err := os.Rename(src, dst); err != nil {
		return FileEntry{}, err
	}
	info, _ := os.Stat(dst)
	return FileEntry{Name: filepath.Base(dst), Path: relOf(root, dst), Dir: info != nil && info.IsDir()}, nil
}

// DeletePath removes a file, a symlink or an empty folder. Folders with files in them are
// refused: deleting those is a job for the file manager, where it can be undone.
func (a *App) DeletePath(root, rel string) error {
	full, err := resolveIn(root, rel)
	if err != nil {
		return err
	}
	if full == filepath.Clean(root) || filepath.Base(full) == projectFile {
		return errors.New("that is the project itself")
	}
	info, err := os.Lstat(full)
	if err != nil {
		return err
	}
	if info.IsDir() {
		items, err := os.ReadDir(full)
		if err != nil {
			return err
		}
		if len(items) > 0 {
			return fmt.Errorf("%s isn't empty", rel)
		}
	}
	return os.Remove(full)
}

// StatPaths reports each path's size and mod time, for noticing changes made outside the editor
// (by Claude Code in a terminal, say). A missing file comes back with Mod 0.
func (a *App) StatPaths(root string, paths []string) ([]FileEntry, error) {
	if _, err := readProject(root); err != nil {
		return nil, err
	}
	out := make([]FileEntry, 0, len(paths))
	for _, rel := range paths {
		e := FileEntry{Name: filepath.Base(rel), Path: rel}
		if full, err := resolveIn(root, rel); err == nil {
			if info, err := os.Stat(full); err == nil {
				e.Dir, e.Size, e.Mod = info.IsDir(), info.Size(), info.ModTime().UnixMilli()
			}
		}
		out = append(out, e)
	}
	return out, nil
}
