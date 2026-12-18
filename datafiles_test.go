package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDataManifestAndDiff(t *testing.T) {
	_, root := project(t)
	write := func(rel, text string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
	}
	write("data/a.csv", "x,y\n1,2\n")
	write("data/sub/b.txt", "b")
	write("data/.venv/skip", "tool folder")
	then, err := dataManifest(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(then) != 2 || then[0].Path != "data/a.csv" || len(then[0].Hash) != 64 {
		t.Fatalf("manifest: %+v", then)
	}
	// Same content, new time: unchanged, because the hash decides.
	future := time.Now().Add(time.Hour)
	os.Chtimes(filepath.Join(root, "data", "a.csv"), future, future)
	write("data/sub/b.txt", "B")
	write("data/c.json", "{}")
	os.Remove(filepath.Join(root, "data", "sub", "b.txt"))
	write("data/sub/b2.txt", "b")
	now, _ := dataManifest(root)
	changed, added, removed := diffData(then, now)
	if strings.Join(changed, ",") != "" || strings.Join(added, ",") != "data/c.json,data/sub/b2.txt" || strings.Join(removed, ",") != "data/sub/b.txt" {
		t.Fatalf("diff: changed %v added %v removed %v", changed, added, removed)
	}
	write("data/a.csv", "x,y\n1,3\n")
	now, _ = dataManifest(root)
	if changed, _, _ := diffData(then, now); strings.Join(changed, ",") != "data/a.csv" {
		t.Fatalf("an edit is a change: %v", changed)
	}
	if _, err := os.Stat(hashCachePath(root)); err != nil {
		t.Fatal("hashes are cached")
	}
}

func TestDiffPackages(t *testing.T) {
	then := "# Python 3.12.1\nnumpy==1.26.4\nmlflow-skinny==3.18.2\nOld==1\n"
	now := "# Python 3.12.1\nnumpy==2.1.0\nMLflow-Skinny==3.18.2\nnew==0.1\n"
	got := diffPackages(then, now)
	want := []PackageChange{{"new", "", "0.1"}, {"numpy", "1.26.4", "2.1.0"}, {"old", "1", ""}}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%d: %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestParsePackagesSkipsMarkers(t *testing.T) {
	got := parsePackages("# Python 3.12.1\nnumpy==2.1.0\npywin32==312 ; (sys_platform == 'win32')\n")
	if got["numpy"] != "2.1.0" || got["pywin32"] != "312" || len(got) != 2 {
		t.Errorf("got %v", got)
	}
}
