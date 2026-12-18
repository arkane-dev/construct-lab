package main

import (
	"archive/tar"
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestResourcesCheck(t *testing.T) {
	good := []Resources{{}, {Partition: "gpu", Time: "1-02:00", Mem: "8g", CPUs: 4, GPUs: 1, Extra: "--qos=long\n#SBATCH --exclusive"}, {Time: "90"}}
	for _, r := range good {
		if err := r.check(); err != nil {
			t.Errorf("%+v: %v", r, err)
		}
	}
	bad := []Resources{{Partition: "a b"}, {Partition: "x\nrm -rf"}, {Time: "1h"}, {Mem: "lots"}, {CPUs: -1}, {Extra: "rm -rf /"}}
	for _, r := range bad {
		if r.check() == nil {
			t.Errorf("%+v passed", r)
		}
	}
}

func TestJobScript(t *testing.T) {
	l := Launch{ID: "L1", Script: "code/train.py", Dir: "code", Args: []string{"--name", "it's"},
		Resources: &Resources{Time: "30", Mem: "2g", GPUs: 1, Extra: "--qos=x"}}
	s := jobScript(l, Cluster{Partition: "debug", Account: "lab", Setup: "module load cuda"}, "/h/rc/p/launches/L1", "/h/rc/envs/e", "/h/rc/bin/t", "tok")
	for _, want := range []string{
		"#SBATCH --job-name=train\n", "#SBATCH --chdir=/h/rc/p/launches/L1/code\n", "#SBATCH --partition=debug\n",
		"#SBATCH --account=lab\n", "#SBATCH --time=30\n", "#SBATCH --mem=2G\n", "#SBATCH --gpus=1\n", "#SBATCH --qos=x\n",
		"module load cuda\n", `'/h/rc/envs/e/bin/python' -u "$L/code/train.py" '--name' 'it'\''s'`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("job script lacks %q:\n%s", want, s)
		}
	}
}

func TestAppState(t *testing.T) {
	for in, want := range map[string]string{"PENDING": "queued", "RUNNING": "running", "COMPLETED": "finished", "CANCELLED": "stopped", "TIMEOUT": "failed", "OUT_OF_MEMORY": "failed"} {
		if got := appState(in); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}

func TestUntarStaysInside(t *testing.T) {
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for _, n := range []string{"ok/a.txt", "../evil.txt", "/abs.txt", "ok/../../evil2.txt"} {
		tw.WriteHeader(&tar.Header{Name: n, Mode: 0o644, Size: 1, Typeflag: tar.TypeReg})
		tw.Write([]byte("x"))
	}
	tw.WriteHeader(&tar.Header{Name: "link", Linkname: "/etc/passwd", Typeflag: tar.TypeSymlink})
	tw.Close()
	dir := t.TempDir()
	dst := filepath.Join(dir, "out")
	n := 0
	if err := untar(&b, dst, &n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("wrote %d files", n)
	}
	if _, err := os.Stat(filepath.Join(dst, "ok", "a.txt")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(dir, "evil.txt"), filepath.Join(dir, "evil2.txt"), filepath.Join(dst, "link")} {
		if _, err := os.Lstat(p); err == nil {
			t.Fatalf("%s was written", p)
		}
	}
}

// A job that logs a run, a metric history and an artifact over the REST API, and writes a file.
const clusterJob = `import json, os, sys, urllib.request
uri, tok = os.environ["MLFLOW_TRACKING_URI"], os.environ["MLFLOW_TRACKING_TOKEN"]
def call(path, body, method="POST", raw=None):
    req = urllib.request.Request(uri + path, data=raw if raw is not None else json.dumps(body).encode(), method=method,
        headers={"Authorization": "Bearer " + tok, "Content-Type": "application/json"})
    out = urllib.request.urlopen(req).read()
    return json.loads(out) if out else {}
exp = call("/api/2.0/mlflow/experiments/create", {"name": "cluster-test"})["experiment_id"]
run = call("/api/2.0/mlflow/runs/create", {"experiment_id": exp, "run_name": "on-slurm"})["run"]["info"]
for step in range(3):
    call("/api/2.0/mlflow/runs/log-metric", {"run_id": run["run_id"], "key": "loss", "value": 1.0 / (step + 1), "timestamp": 1, "step": step})
rel = run["artifact_uri"].removeprefix("mlflow-artifacts:/")
call("/api/2.0/mlflow-artifacts/artifacts/" + rel + "/notes.txt", None, method="PUT", raw=b"from the cluster")
call("/api/2.0/mlflow/runs/update", {"run_id": run["run_id"], "status": "FINISHED", "end_time": 2})
os.makedirs("out", exist_ok=True)
open("out/result.txt", "w").write("done " + " ".join(sys.argv[1:]))
print("ran on", os.uname().nodename, "run", run["run_id"])
`

// TestClusterLaunch runs a job on the test cluster in dev/slurm. Opt in: start the cluster
// with dev/slurm/cluster.sh up, then RC_SLURM_TEST=1 go test -run Cluster.
func TestClusterLaunch(t *testing.T) {
	if os.Getenv("RC_SLURM_TEST") == "" {
		t.Skip("set RC_SLURM_TEST=1 with dev/slurm running")
	}
	key, _ := filepath.Abs("dev/slurm/.keys/id_ed25519")
	_, root := project(t)
	a := testApp(t)
	t.Cleanup(func() { a.remote.quit(); a.tracking.stopAll() })
	if out, err := exec.Command("uv", "venv", "--quiet", "--python", "3.12", filepath.Join(root, ".venv")).CombinedOutput(); err != nil {
		t.Fatalf("uv venv: %v %s", err, out)
	}
	os.WriteFile(filepath.Join(root, "code", "job.py"), []byte(clusterJob), 0o644)
	os.MkdirAll(filepath.Join(root, "data"), 0o755)
	os.WriteFile(filepath.Join(root, "data", "in.csv"), []byte("a,b\n1,2\n"), 0o644)
	c := Cluster{ID: "dev", Name: "dev", Host: "researcher@127.0.0.1", Port: 2222, KeyFile: key,
		WorkDir: "rc-test-" + time.Now().Format("150405")}
	s := a.settings.Load()
	s.Clusters = []Cluster{c}
	a.settings.Save(s)

	check, err := a.CheckCluster(c)
	if err != nil || len(check.Problems) > 0 {
		t.Fatalf("check: %+v %v", check, err)
	}
	l, err := a.LaunchOnCluster(root, "code/job.py", []string{"x", "y z"}, "dev", Resources{Time: "5", Mem: "500M"})
	if err != nil {
		t.Fatal(err)
	}
	got := waitRemote(t, a, root, l.ID, 4*time.Minute)
	logText, _ := os.ReadFile(filepath.Join(launchDir(root, l.ID), "output.log"))
	if got.State != "finished" || got.JobID == "" || got.ExitCode != 0 {
		t.Fatalf("launch %+v\n%s", got, logText)
	}
	if !strings.Contains(string(logText), "ran on c") {
		t.Fatalf("log:\n%s", logText)
	}
	if b, _ := os.ReadFile(filepath.Join(launchDir(root, l.ID), "outputs", "code", "out", "result.txt")); string(b) != "done x y z" {
		t.Fatalf("output %q, outputs=%d note=%q", b, got.Outputs, got.Note)
	}
	if len(got.Runs) != 1 {
		t.Fatalf("runs %v", got.Runs)
	}
	ts, _ := a.tracking.get(root)
	run, err := ts.store.GetRun(got.Runs[0])
	if err != nil {
		t.Fatal(err)
	}
	tags := map[string]string{}
	for _, tg := range run.Data.Tags {
		tags[tg.Key] = tg.Value
	}
	if run.Info.Status != "FINISHED" || tags["rc.slurm_job"] != got.JobID || tags["mlflow.source.type"] != "JOB" {
		t.Fatalf("run %+v tags %v", run.Info, tags)
	}
	hist, _ := ts.store.MetricHistory(run.Info.RunID, "loss")
	if len(hist) != 3 {
		t.Fatalf("history %v", hist)
	}
	art := filepath.Join(root, "runs", "artifacts", "1", run.Info.RunID, "artifacts", "notes.txt")
	if b, err := os.ReadFile(art); err != nil || string(b) != "from the cluster" {
		t.Fatalf("artifact %q %v (uri %s)", b, err, run.Info.ArtifactURI)
	}

	// A second launch reuses the environment and data, and stops when asked.
	os.WriteFile(filepath.Join(root, "code", "wait.py"), []byte("import time\nprint('waiting', flush=True)\ntime.sleep(300)\n"), 0o644)
	l2, err := a.LaunchOnCluster(root, "code/wait.py", nil, "dev", Resources{})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		x, _ := readLaunch(root, l2.ID)
		if x.State == "running" {
			break
		}
		time.Sleep(time.Second)
	}
	if err := a.StopLaunch(l2.ID); err != nil {
		t.Fatal(err)
	}
	got2 := waitRemote(t, a, root, l2.ID, time.Minute)
	log2, _ := os.ReadFile(filepath.Join(launchDir(root, l2.ID), "output.log"))
	if got2.State != "stopped" || !strings.Contains(string(log2), "Using the environment") || !strings.Contains(string(log2), "data/ is up to date") {
		t.Fatalf("second launch %+v\n%s", got2, log2)
	}
	// The app quits while a job runs. The next app finds it, and fetches its results.
	os.WriteFile(filepath.Join(root, "code", "short.py"), []byte("import time\ntime.sleep(15)\nprint('woke')\nopen('late.txt','w').write('x')\n"), 0o644)
	l3, err := a.LaunchOnCluster(root, "code/short.py", nil, "dev", Resources{})
	if err != nil {
		t.Fatal(err)
	}
	for time.Now().Before(deadline.Add(time.Minute)) {
		if x, _ := readLaunch(root, l3.ID); x.JobID != "" {
			break
		}
		time.Sleep(time.Second)
	}
	a.remote.quit()
	b := testApp(t)
	b.settings = a.settings
	t.Cleanup(func() { b.remote.quit(); b.tracking.stopAll() })
	got3 := waitRemote(t, b, root, l3.ID, 2*time.Minute)
	log3, _ := os.ReadFile(filepath.Join(launchDir(root, l3.ID), "output.log"))
	if got3.State != "finished" || got3.Outputs != 1 || !strings.Contains(string(log3), "woke") {
		t.Fatalf("after restart %+v\n%s", got3, log3)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	(sshClient{c}).run(ctx, "rm -rf ~/"+c.WorkDir, nil, nil)
}

func waitRemote(t *testing.T, a *App, root, id string, within time.Duration) Launch {
	t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		ls, err := a.Launches(root)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range ls {
			if l.ID == id && l.State != "preparing" && l.State != "queued" && l.State != "running" && l.State != "fetching" {
				return l
			}
		}
		time.Sleep(time.Second)
	}
	b, _ := os.ReadFile(filepath.Join(launchDir(root, id), "output.log"))
	t.Fatalf("launch %s didn't end:\n%s", id, b)
	return Launch{}
}
