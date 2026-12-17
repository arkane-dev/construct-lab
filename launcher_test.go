//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A script that makes a run over the REST API with the launch's token: no mlflow needed.
const makeRun = `import json, os, sys, urllib.request
print("hello", *sys.argv[1:])
req = urllib.request.Request(os.environ["MLFLOW_TRACKING_URI"] + "/api/2.0/mlflow/runs/create",
    data=json.dumps({"experiment_id": "0", "run_name": "from-launch", "tags": [{"key": "mlflow.source.name", "value": "/tmp/copy.py"}, {"key": "mine", "value": "1"}]}).encode(),
    headers={"Authorization": "Bearer " + os.environ["MLFLOW_TRACKING_TOKEN"], "Content-Type": "application/json"})
print(json.load(urllib.request.urlopen(req))["run"]["info"]["run_id"])
`

func launchProject(t *testing.T) (*App, string) {
	t.Helper()
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3")
	}
	a, root := project(t)
	t.Cleanup(func() { a.stopLaunches(); a.tracking.stopAll() })
	os.MkdirAll(filepath.Join(root, ".venv", "bin"), 0o755)
	if err := os.Symlink(py, venvPython(root)); err != nil {
		t.Fatal(err)
	}
	return a, root
}

func waitLaunch(t *testing.T, a *App, root, id string) Launch {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		ls, err := a.Launches(root)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range ls {
			if l.ID == id && l.State != "running" {
				return l
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("launch %s still running", id)
	return Launch{}
}

func TestLaunchRecordsAndTagsRuns(t *testing.T) {
	a, root := launchProject(t)
	os.WriteFile(filepath.Join(root, "code", "t.py"), []byte(makeRun), 0o644)
	os.WriteFile(filepath.Join(root, "code", "big.bin"), make([]byte, maxSnapFile+1), 0o644)
	l, err := a.LaunchScript(root, "code/t.py", []string{"--seed", "1"})
	if err != nil {
		t.Fatal(err)
	}
	done := waitLaunch(t, a, root, l.ID)
	if done.State != "finished" || done.ExitCode != 0 || len(done.Runs) != 1 {
		t.Fatalf("launch: %+v", done)
	}
	log, _ := a.LaunchLog(root, l.ID, 0)
	if !strings.HasPrefix(log.Text, "hello --seed 1\n") || log.State != "finished" {
		t.Fatalf("log: %+v", log)
	}
	more, _ := a.LaunchLog(root, l.ID, log.Offset)
	if more.Text != "" {
		t.Fatal("reading from the end gives nothing new")
	}
	pk, _ := a.LaunchPackages(root, l.ID)
	if !strings.HasPrefix(pk, "# Python 3.") {
		t.Fatalf("packages: %q", pk)
	}
	if _, err := os.Stat(filepath.Join(launchDir(root, l.ID), "code", "code", "t.py")); err != nil {
		t.Fatal("the code was copied")
	}
	if !strings.Contains(done.Note, "code/big.bin") {
		t.Fatalf("big files are left out, and said so: %q", done.Note)
	}

	ts, _ := a.tracking.get(root)
	run, err := ts.store.GetRun(done.Runs[0])
	if err != nil {
		t.Fatal(err)
	}
	tags := map[string]string{}
	for _, tg := range run.Data.Tags {
		tags[tg.Key] = tg.Value
	}
	// The script left its run open: it ends with the launch.
	if tags[launchTag] != l.ID || tags["mlflow.source.name"] != "code/t.py" || tags["mine"] != "1" || run.Info.Status != "FINISHED" {
		t.Fatalf("run: %v %s", tags, run.Info.Status)
	}

	// Run again: the copy runs, not today's file.
	os.WriteFile(filepath.Join(root, "code", "t.py"), []byte("print('changed')\n"), 0o644)
	again, err := a.RerunLaunch(root, l.ID)
	if err != nil {
		t.Fatal(err)
	}
	r2 := waitLaunch(t, a, root, again.ID)
	log2, _ := a.LaunchLog(root, again.ID, 0)
	if r2.From != l.ID || !strings.HasPrefix(log2.Text, "hello --seed 1") || len(r2.Runs) != 1 {
		t.Fatalf("rerun: %+v %q", r2, log2.Text)
	}
	run2, _ := ts.store.GetRun(r2.Runs[0])
	found := false
	for _, tg := range run2.Data.Tags {
		found = found || (tg.Key == "rc.rerun_of" && tg.Value == l.ID)
	}
	if !found {
		t.Fatal("the rerun's run says what it reran")
	}
	if _, ok := a.tracking.reg.LaunchTags("x"); ok {
		t.Fatal("unknown tokens have no tags")
	}
}

func TestLaunchFailsAndStops(t *testing.T) {
	a, root := launchProject(t)
	os.WriteFile(filepath.Join(root, "code", "bad.py"), []byte("import sys\nsys.exit(3)\n"), 0o644)
	os.WriteFile(filepath.Join(root, "code", "slow.py"), []byte("import time\nprint('start', flush=True)\ntime.sleep(60)\n"), 0o644)
	l, err := a.LaunchScript(root, "code/bad.py", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := waitLaunch(t, a, root, l.ID); got.State != "failed" || got.ExitCode != 3 {
		t.Fatalf("failed launch: %+v", got)
	}
	s, _ := a.LaunchScript(root, "code/slow.py", nil)
	if !a.tracking.reg.busy(root) {
		t.Fatal("the project is busy while it runs")
	}
	time.Sleep(300 * time.Millisecond)
	start := time.Now()
	a.StopLaunch(s.ID)
	if got := waitLaunch(t, a, root, s.ID); got.State != "stopped" || time.Since(start) > 5*time.Second {
		t.Fatalf("stop: %+v after %v", got, time.Since(start))
	}
	if _, err := a.LaunchScript(root, "../outside.py", nil); err == nil {
		t.Fatal("scripts outside the project are refused")
	}
	if _, err := a.LaunchScript(root, "code/missing.py", nil); err == nil {
		t.Fatal("a missing script is an error")
	}
	if _, err := a.LaunchLog(root, "../../x", 0); err == nil {
		t.Fatal("launch ids can't climb out")
	}
}

func TestServerKeptWhileLaunchRuns(t *testing.T) {
	a, root := launchProject(t)
	os.WriteFile(filepath.Join(root, "code", "slow.py"), []byte("import time\ntime.sleep(60)\n"), 0o644)
	first, _ := a.tracking.get(root)
	l, err := a.LaunchScript(root, "code/slow.py", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, other := project(t)
	a.tracking.get(other) // switch projects: the first server stays for the launch
	if again, _ := a.tracking.get(root); again != first {
		t.Fatal("switching back reuses the kept server")
	}
	a.tracking.get(other)
	a.StopLaunch(l.ID)
	waitLaunch(t, a, root, l.ID) // Launches switches to root again; fine
	a.tracking.get(other)
	a.tracking.release()
	a.tracking.mu.Lock()
	n := len(a.tracking.old)
	a.tracking.mu.Unlock()
	if n != 0 {
		t.Fatalf("%d servers kept after the launch ended", n)
	}
}

func TestLaunchDrift(t *testing.T) {
	a, root := launchProject(t)
	os.WriteFile(filepath.Join(root, "code", "t.py"), []byte("print('ok')\n"), 0o644)
	os.WriteFile(filepath.Join(root, "data", "d.csv"), []byte("1\n"), 0o644)
	l, err := a.LaunchScript(root, "code/t.py", nil)
	if err != nil {
		t.Fatal(err)
	}
	done := waitLaunch(t, a, root, l.ID)
	if done.DataFiles != 1 || done.DataBytes != 2 {
		t.Fatalf("data at launch: %+v", done)
	}
	d, err := a.LaunchDrift(root, l.ID)
	if err != nil || !d.DataRecorded || len(d.Changed)+len(d.Added)+len(d.Removed) != 0 || !d.PackagesOK || len(d.Packages) != 0 {
		t.Fatalf("no drift yet: %+v %v", d, err)
	}
	os.WriteFile(filepath.Join(root, "data", "d.csv"), []byte("2\n"), 0o644)
	if d, _ := a.LaunchDrift(root, l.ID); strings.Join(d.Changed, ",") != "data/d.csv" {
		t.Fatalf("drift: %+v", d)
	}
}
