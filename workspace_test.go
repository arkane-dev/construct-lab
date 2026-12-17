package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func project(t *testing.T) (*App, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "p")
	if _, err := createProjectAt(dir, "P"); err != nil {
		t.Fatal(err)
	}
	return &App{}, dir
}

func TestWorkspaceReadWriteList(t *testing.T) {
	a, root := project(t)
	os.MkdirAll(filepath.Join(root, "code", "__pycache__"), 0o755)
	os.MkdirAll(filepath.Join(root, ".venv"), 0o755)
	if _, err := a.NewFile(root, "code/train.py"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.NewFile(root, "code/train.py"); err == nil {
		t.Fatal("a second NewFile with the same name should fail")
	}
	f, err := a.ReadText(root, "code/train.py")
	if err != nil || f.Text != "" || f.Path != "code/train.py" {
		t.Fatalf("read %+v %v", f, err)
	}
	f, err = a.WriteText(root, "code/train.py", "print(1)\n", f.Mod)
	if err != nil || f.Text != "print(1)\n" {
		t.Fatalf("write %+v %v", f, err)
	}
	ls, _ := a.ListDir(root, "code")
	if len(ls) != 2 || ls[0].Name != ".gitkeep" || ls[1].Name != "train.py" {
		t.Fatalf("code/ lists %+v, want .gitkeep and train.py, no __pycache__", ls)
	}
	top, _ := a.ListDir(root, "")
	for _, e := range top {
		if e.Name == ".venv" || e.Name == ".git" {
			t.Fatalf("%s should be hidden", e.Name)
		}
	}
	if !top[0].Dir || top[len(top)-1].Dir {
		t.Fatal("folders come first")
	}
}

func TestWorkspaceConflict(t *testing.T) {
	a, root := project(t)
	f, _ := a.WriteText(root, "notes/a.md", "one", 0)
	// Someone else writes it: the editor's copy is stale.
	os.WriteFile(filepath.Join(root, "notes/a.md"), []byte("theirs"), 0o644)
	os.Chtimes(filepath.Join(root, "notes/a.md"), timeAfter(f.Mod), timeAfter(f.Mod))
	if _, err := a.WriteText(root, "notes/a.md", "mine", f.Mod); !errors.Is(err, ErrChanged) {
		t.Fatalf("got %v, want ErrChanged", err)
	}
	b, _ := os.ReadFile(filepath.Join(root, "notes/a.md"))
	if string(b) != "theirs" {
		t.Fatal("a refused save must not write")
	}
	if _, err := a.WriteText(root, "notes/a.md", "mine", 0); err != nil {
		t.Fatal("expectMod 0 overwrites on purpose:", err)
	}
}

func TestWorkspaceStaysInProject(t *testing.T) {
	a, root := project(t)
	for _, bad := range []string{"../x", "../../etc/passwd", "code/../../x"} {
		if _, err := a.ReadText(root, bad); err == nil {
			t.Errorf("%s should be refused", bad)
		}
		if _, err := a.WriteText(root, bad, "x", 0); err == nil {
			t.Errorf("write %s should be refused", bad)
		}
	}
	if _, err := a.ListDir(t.TempDir(), ""); err == nil {
		t.Error("a folder that isn't a project should be refused")
	}
	if err := a.DeletePath(root, "research.toml"); err == nil {
		t.Error("research.toml can't be deleted here")
	}
	if err := a.DeletePath(root, ""); err == nil {
		t.Error("the project can't be deleted")
	}
}

func TestWorkspaceBinaryBigRenameDelete(t *testing.T) {
	a, root := project(t)
	os.WriteFile(filepath.Join(root, "data", "x.bin"), []byte{0, 1, 2}, 0o644)
	if f, _ := a.ReadText(root, "data/x.bin"); !f.Binary || f.Text != "" {
		t.Fatal("binary files come back without text")
	}
	os.WriteFile(filepath.Join(root, "data", "big.csv"), make([]byte, MaxTextFile+1), 0o644)
	if f, _ := a.ReadText(root, "data/big.csv"); !f.TooBig {
		t.Fatal("big files are not opened")
	}
	a.WriteText(root, "code/a.py", "x", 0)
	if _, err := a.RenamePath(root, "code/a.py", "code/sim/b.py"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "code/sim/b.py")); err != nil {
		t.Fatal("renamed file missing")
	}
	a.WriteText(root, "code/c.py", "y", 0)
	if _, err := a.RenamePath(root, "code/c.py", "code/sim/b.py"); err == nil {
		t.Fatal("rename must not replace a file")
	}
	if err := a.DeletePath(root, "code/sim"); err == nil {
		t.Fatal("a folder with files is not deleted")
	}
	if err := a.DeletePath(root, "code/sim/b.py"); err != nil {
		t.Fatal(err)
	}
	if err := a.DeletePath(root, "code/sim"); err != nil {
		t.Fatal("an empty folder is deleted:", err)
	}
	// Permissions survive a save.
	os.Chmod(filepath.Join(root, "code/c.py"), 0o755)
	f, _ := a.ReadText(root, "code/c.py")
	a.WriteText(root, "code/c.py", "z", f.Mod)
	if info, _ := os.Stat(filepath.Join(root, "code/c.py")); info.Mode().Perm() != 0o755 {
		t.Fatalf("mode %v, want 0755", info.Mode().Perm())
	}
}

func timeAfter(ms int64) time.Time { return time.UnixMilli(ms + 5000) }

func TestStatPaths(t *testing.T) {
	a, root := project(t)
	f, _ := a.WriteText(root, "code/a.py", "x", 0)
	got, err := a.StatPaths(root, []string{"code/a.py", "code/gone.py", "../outside"})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Mod != f.Mod || got[0].Size != 1 || got[1].Mod != 0 || got[2].Mod != 0 {
		t.Fatalf("%+v", got)
	}
}
