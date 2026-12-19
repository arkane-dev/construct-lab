package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDataCopies(t *testing.T) {
	a, root := project(t)
	defer a.tracking.stop()
	data := filepath.Join(root, "data")
	os.MkdirAll(filepath.Join(data, "raw"), 0o755)
	os.WriteFile(filepath.Join(data, "raw", "a.csv"), []byte("x\n1\n"), 0o644)
	os.WriteFile(filepath.Join(data, "b.csv"), []byte("y\n2\n"), 0o644)

	if s, _ := a.DataCopySettings(root); s.Kind != "none" {
		t.Errorf("default %+v", s)
	}
	if _, err := a.SetDataCopySettings(root, DataCopySettings{Kind: "local", Folder: filepath.Join(root, "copies")}); err == nil {
		t.Error("accepted a folder inside the project")
	}
	if _, err := a.SetDataCopySettings(root, DataCopySettings{Kind: "local", Folder: "relative/path"}); err == nil {
		t.Error("accepted a relative folder")
	}
	store := filepath.Join(t.TempDir(), "copies")
	if _, err := a.SetDataCopySettings(root, DataCopySettings{Kind: "local", Folder: store}); err != nil {
		t.Fatal(err)
	}

	plan := readyPlan()
	plan.Study.DataStatus, plan.Study.DataNote = "unseen", "Collected, not opened."
	a.SavePlan(root, plan)
	st, err := a.LockPlan(root, "", false)
	if err != nil {
		t.Fatal(err)
	}
	l := st.Locks[0]
	if l.Copied == "" || l.CopiedTo != store || l.CopyErr != "" {
		t.Fatalf("lock copy status: %+v", l)
	}
	for _, f := range l.Data {
		info, err := os.Stat(blobPath(store, f.Hash))
		if err != nil || info.Mode().Perm()&0o222 != 0 {
			t.Errorf("blob for %s: %v, mode %v", f.Path, err, info)
		}
	}
	meta, _ := readMeta(root)
	if _, err := os.Stat(indexPath(store, meta.ID, "prereg-v1")); err != nil {
		t.Errorf("no index: %v", err)
	}

	// A second lock with the same data stores nothing new.
	plan.Hypotheses[0].SESOI = 0.25
	a.SavePlan(root, plan)
	if _, err := a.LockPlan(root, "A smaller effect matters.", false); err != nil {
		t.Fatal(err)
	}
	blobs := 0
	filepath.WalkDir(filepath.Join(store, "blobs"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			blobs++
		}
		return nil
	})
	if blobs != 2 {
		t.Errorf("%d blobs, want 2", blobs)
	}

	// Change one file, delete the other.
	os.WriteFile(filepath.Join(data, "b.csv"), []byte("y\n3\n"), 0o644)
	os.Remove(filepath.Join(data, "raw", "a.csv"))
	chk, err := a.CheckLockData(root, "prereg-v1")
	if err != nil {
		t.Fatal(err)
	}
	now := map[string]string{}
	for _, f := range chk.Files {
		now[f.Path] = f.Now + "/" + f.Copy
	}
	if now["data/raw/a.csv"] != "missing/ok" || now["data/b.csv"] != "changed/ok" {
		t.Errorf("check: %v", now)
	}

	// Restore puts back the missing file and leaves the changed one, unless told to overwrite.
	if _, err := a.RestoreLockData(root, "prereg-v1", false); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(data, "raw", "a.csv")); string(b) != "x\n1\n" {
		t.Errorf("a.csv restored as %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(data, "b.csv")); string(b) != "y\n3\n" {
		t.Errorf("b.csv overwritten without asking: %q", b)
	}
	chk, err = a.RestoreLockData(root, "prereg-v1", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range chk.Files {
		if f.Now != "same" {
			t.Errorf("after restore: %+v", f)
		}
	}
	if info, _ := os.Stat(filepath.Join(data, "b.csv")); info.Mode().Perm()&0o200 == 0 {
		t.Error("a restored file is read-only")
	}

	// A damaged copy shows up in the check.
	var bHash string
	for _, f := range chk.Files {
		if f.Path == "data/b.csv" {
			bHash = f.Hash
		}
	}
	bp := blobPath(store, bHash)
	os.Chmod(bp, 0o644)
	os.WriteFile(bp, []byte("garbage"), 0o444)
	chk, _ = a.CheckLockData(root, "prereg-v1")
	for _, f := range chk.Files {
		if f.Path == "data/b.csv" && f.Copy != "damaged" {
			t.Errorf("damaged copy reported as %q", f.Copy)
		}
	}

	// Copying a lock whose data changed since records the problem, and copies the rest.
	os.WriteFile(filepath.Join(data, "raw", "a.csv"), []byte("changed\n"), 0o644)
	os.RemoveAll(filepath.Join(store, "blobs"))
	st, err = a.CopyLockData(root, "prereg-v2")
	if err != nil {
		t.Fatal(err)
	}
	if l := st.Locks[1]; !strings.Contains(l.CopyErr, "data/raw/a.csv changed since the lock") {
		t.Errorf("copy error %q", l.CopyErr)
	}
}
