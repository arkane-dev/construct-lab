package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Data copies at lock. A lock always records data/ by SHA-256. A project can also keep a copy
// of the data as locked, so it can be checked against the lock and restored later.
//
// The copies sit in a folder you pick, outside the project, stored by content:
//
//   <folder>/blobs/sha256/ab/abcdef…          one file per distinct content, read-only
//   <folder>/locks/<project id>/prereg-vN.json the lock record and what each path hashed to
//
// So one folder can serve many projects, and a file that didn't change between locks is
// stored once. Where the copies go is a setting of this computer, not of the study, so it's
// kept in .git/research-companion/, out of the commits, like the push status.
//
// S3 and its archive classes come later, once AWS access is set.

// DataCopySettings says where a project's data copies go.
type DataCopySettings struct {
	Kind   string `json:"kind"`   // "none" or "local"
	Folder string `json:"folder"` // for "local": an absolute path outside the project
}

func copySettingsPath(dir string) string {
	return filepath.Join(dir, ".git", "research-companion", "data-copies.json")
}

func readCopySettings(dir string) DataCopySettings {
	s := DataCopySettings{Kind: "none"}
	if b, err := os.ReadFile(copySettingsPath(dir)); err == nil {
		json.Unmarshal(b, &s)
	}
	if s.Kind == "" {
		s.Kind = "none"
	}
	return s
}

// DataCopySettings returns where this project keeps copies of locked data.
func (a *App) DataCopySettings(root string) (DataCopySettings, error) {
	pr, err := readProject(root)
	if err != nil {
		return DataCopySettings{}, err
	}
	return readCopySettings(pr.Path), nil
}

// SetDataCopySettings saves where this project keeps copies of locked data.
func (a *App) SetDataCopySettings(root string, s DataCopySettings) (DataCopySettings, error) {
	pr, err := readProject(root)
	if err != nil {
		return DataCopySettings{}, err
	}
	dir := pr.Path
	switch s.Kind {
	case "none":
		s.Folder = strings.TrimSpace(s.Folder) // kept, so switching back is easy
	case "local":
		f := strings.TrimSpace(s.Folder)
		if f == "" {
			return s, errors.New("pick a folder for the copies")
		}
		if !filepath.IsAbs(f) {
			return s, errors.New("the folder needs a full path")
		}
		f = filepath.Clean(f)
		if rel, err := filepath.Rel(dir, f); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return s, errors.New("pick a folder outside the project. Inside it, the copies would end up in git or in data/")
		}
		if err := os.MkdirAll(f, 0o755); err != nil {
			return s, fmt.Errorf("can't use that folder: %w", err)
		}
		s.Folder = f
	default:
		return s, fmt.Errorf("unknown kind of copy %q", s.Kind)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return s, errors.New("data copies need a git repo. Make one on the Project page")
	}
	b, _ := json.MarshalIndent(s, "", "  ")
	os.MkdirAll(filepath.Dir(copySettingsPath(dir)), 0o755)
	if err := writeAtomic(copySettingsPath(dir), append(b, '\n')); err != nil {
		return s, err
	}
	return s, nil
}

func blobPath(folder, hash string) string {
	return filepath.Join(folder, "blobs", "sha256", hash[:2], hash)
}

// copyIndex is what <folder>/locks/<project>/<tag>.json holds.
type copyIndex struct {
	Project string          `json:"project"` // the project's name when copied
	Tag     string          `json:"tag"`
	Copied  string          `json:"copied"` // RFC 3339
	Files   []DataFile      `json:"files"`  // every hash filled in, big files included
	Lock    json.RawMessage `json:"lock"`   // analysis/locks/vN.json as committed
}

func indexPath(folder, projectID, tag string) string {
	return filepath.Join(folder, "locks", projectID, tag+".json")
}

// copyInto copies src to dst through a temporary file, hashing as it goes. It returns the
// hash. When want isn't "", a different hash is an error and nothing is left behind.
func copyInto(src, dst, want string, mode os.FileMode) (string, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".copy-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmp, h), in); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if want != "" && got != want {
		return got, errMismatch
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return "", err
	}
	if err := os.Rename(tmp.Name(), dst); err != nil {
		return "", err
	}
	return got, nil
}

var errMismatch = errors.New("the content doesn't match the hash")

// copyLockData copies the data a lock recorded into the folder, and records the outcome.
func copyLockData(dir string, l Lock, folder string) (int, error) {
	meta, err := readMeta(dir)
	if err != nil {
		return 0, err
	}
	rec, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(locksDir), fmt.Sprintf("v%d.json", l.Version)))
	if err != nil {
		return 0, fmt.Errorf("reading the lock record: %w", err)
	}
	idx := copyIndex{Project: meta.Name, Tag: l.Tag, Copied: time.Now().UTC().Format(time.RFC3339), Lock: rec, Files: []DataFile{}}
	copied := 0
	var problems []string
	for _, f := range l.Data {
		src := filepath.Join(dir, filepath.FromSlash(f.Path))
		hash := f.Hash
		if hash != "" {
			if st, err := os.Stat(blobPath(folder, hash)); err == nil && st.Size() == f.Size {
				idx.Files = append(idx.Files, f)
				continue // stored already, by an earlier lock or another project
			}
		}
		if hash == "" {
			// Too big to hash at the lock: compare by size and time, then hash while copying.
			st, err := os.Stat(src)
			if err != nil || st.Size() != f.Size || st.ModTime().UnixMilli() != f.Mod {
				problems = append(problems, "The file "+f.Path+" changed or went missing since the lock")
				continue
			}
		}
		tmpDst := filepath.Join(folder, "blobs", "incoming", filepath.Base(f.Path))
		if hash != "" {
			tmpDst = blobPath(folder, hash)
		}
		got, err := copyInto(src, tmpDst, hash, 0o444)
		switch {
		case errors.Is(err, errMismatch):
			problems = append(problems, "The file "+f.Path+" changed since the lock, so its locked version can't be copied")
			continue
		case errors.Is(err, os.ErrNotExist):
			problems = append(problems, "The file "+f.Path+" is gone from data/")
			continue
		case err != nil:
			return copied, err
		}
		if hash == "" {
			final := blobPath(folder, got)
			os.MkdirAll(filepath.Dir(final), 0o755)
			if err := os.Rename(tmpDst, final); err != nil {
				return copied, err
			}
			f.Hash = got
		}
		idx.Files = append(idx.Files, f)
		copied++
	}
	b, _ := json.MarshalIndent(idx, "", "  ")
	ip := indexPath(folder, meta.ID, l.Tag)
	os.MkdirAll(filepath.Dir(ip), 0o755)
	if err := writeAtomic(ip, append(b, '\n')); err != nil {
		return copied, err
	}
	writeStoreReadme(folder)
	if len(problems) > 0 {
		return copied, fmt.Errorf("%s. The rest is copied", strings.Join(problems, ". "))
	}
	return copied, nil
}

func writeStoreReadme(folder string) {
	p := filepath.Join(folder, "README.txt")
	if _, err := os.Stat(p); err == nil {
		return
	}
	os.WriteFile(p, []byte(`Research Companion keeps copies of locked data here.

blobs/sha256/  one read-only file per distinct content, named by its SHA-256
locks/         one folder per project, one record per lock: which path held which content

Check a file with: sha256sum <file>. Restore from the app's Plan tab, or copy a blob back
under the name the lock record gives it.
`), 0o644)
}

// recordCopy runs a copy for a lock and keeps the outcome in the local lock status.
func recordCopy(dir string, l Lock, folder string) {
	n, err := copyLockData(dir, l, folder)
	st := readLockStatus(dir)[l.Tag]
	st.CopiedTo = folder
	st.CopiedFiles = n
	if err != nil {
		st.CopyErr = sentence(err)
	} else {
		st.CopyErr = ""
		st.Copied = time.Now().UTC().Format(time.RFC3339)
	}
	writeLockStatus(dir, l.Tag, st)
}

// CopyLockData copies the data of a lock now: for a lock made before copies were set, or to
// try again after a failure.
func (a *App) CopyLockData(root, tag string) (PlanState, error) {
	pr, err := readProject(root)
	if err != nil {
		return PlanState{}, err
	}
	s := readCopySettings(pr.Path)
	if s.Kind != "local" {
		return PlanState{}, errors.New("pick where copies go first")
	}
	l, err := findLock(pr.Path, tag)
	if err != nil {
		return PlanState{}, err
	}
	recordCopy(pr.Path, l, s.Folder)
	return planState(pr.Path)
}

func findLock(dir, tag string) (Lock, error) {
	locks, err := readLocks(dir)
	if err != nil {
		return Lock{}, err
	}
	for _, l := range locks {
		if l.Tag == tag {
			return l, nil
		}
	}
	return Lock{}, fmt.Errorf("no lock %s", tag)
}

// DataCheckFile is one file of a lock: how data/ and the copy stand against it.
type DataCheckFile struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
	Hash string `json:"hash"`
	Now  string `json:"now"`  // in data/: same, changed or missing
	Copy string `json:"copy"` // the copy: ok, missing, damaged, or "" when copies are off
}

// DataCheck is a lock's data checked against data/ and the copies.
type DataCheck struct {
	Tag    string          `json:"tag"`
	Folder string          `json:"folder"`
	Files  []DataCheckFile `json:"files"`
	Note   string          `json:"note"`
}

// CheckLockData compares a lock's data with data/ now, and checks each copy's hash.
func (a *App) CheckLockData(root, tag string) (DataCheck, error) {
	pr, err := readProject(root)
	if err != nil {
		return DataCheck{}, err
	}
	return checkLockData(pr.Path, tag)
}

func checkLockData(dir, tag string) (DataCheck, error) {
	l, err := findLock(dir, tag)
	if err != nil {
		return DataCheck{}, err
	}
	s := readCopySettings(dir)
	folder := ""
	if st := readLockStatus(dir)[tag]; st.CopiedTo != "" {
		folder = st.CopiedTo
	} else if s.Kind == "local" {
		folder = s.Folder
	}
	known := map[string]string{} // path → hash, from the copy index for files too big to hash
	if folder != "" {
		if meta, err := readMeta(dir); err == nil {
			if b, err := os.ReadFile(indexPath(folder, meta.ID, tag)); err == nil {
				var idx copyIndex
				if json.Unmarshal(b, &idx) == nil {
					for _, f := range idx.Files {
						known[f.Path] = f.Hash
					}
				}
			}
		}
	}
	now, err := dataManifest(dir)
	if err != nil {
		return DataCheck{}, err
	}
	cur := map[string]DataFile{}
	for _, f := range now {
		cur[f.Path] = f
	}
	out := DataCheck{Tag: tag, Folder: folder, Files: []DataCheckFile{}}
	if len(l.Data) == 0 {
		out.Note = "data/ was empty at this lock."
	}
	for _, f := range l.Data {
		hash := f.Hash
		if hash == "" {
			hash = known[f.Path]
		}
		c := DataCheckFile{Path: f.Path, Size: f.Size, Hash: hash, Now: "missing"}
		if n, ok := cur[f.Path]; ok {
			c.Now = "changed"
			if sameFile(DataFile{Size: f.Size, Mod: f.Mod, Hash: hash}, n) {
				c.Now = "same"
			}
		}
		if folder != "" {
			c.Copy = "missing"
			if hash != "" {
				if got, err := hashFile(blobPath(folder, hash)); err == nil {
					c.Copy = "ok"
					if got != hash {
						c.Copy = "damaged"
					}
				}
			}
		}
		out.Files = append(out.Files, c)
	}
	return out, nil
}

// RestoreLockData puts the locked version of each missing file back into data/ from the
// copies. Files that changed since are put back only when overwrite is set.
func (a *App) RestoreLockData(root, tag string, overwrite bool) (DataCheck, error) {
	pr, err := readProject(root)
	if err != nil {
		return DataCheck{}, err
	}
	dir := pr.Path
	chk, err := checkLockData(dir, tag)
	if err != nil {
		return chk, err
	}
	if chk.Folder == "" {
		return chk, errors.New("this lock has no copies to restore from")
	}
	var problems []string
	for _, f := range chk.Files {
		if f.Now == "same" || (f.Now == "changed" && !overwrite) {
			continue
		}
		if f.Copy != "ok" {
			problems = append(problems, fmt.Sprintf("The copy of %s is %s", f.Path, f.Copy))
			continue
		}
		dst := filepath.Join(dir, filepath.FromSlash(f.Path))
		if _, err := copyInto(blobPath(chk.Folder, f.Hash), dst, f.Hash, 0o644); err != nil {
			problems = append(problems, fmt.Sprintf("Restoring %s: %v", f.Path, err))
		}
	}
	chk, err = checkLockData(dir, tag)
	if err != nil {
		return chk, err
	}
	if len(problems) > 0 {
		return chk, errors.New(strings.Join(problems, ". "))
	}
	return chk, nil
}
