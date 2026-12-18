package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"research-companion/tracking"
)

// Launches on a Slurm cluster. The app copies the launch's code to the cluster, makes a
// Python environment there from the launch's package list, and submits a job. The job runs
// its own tracking server (trackingd, the same server the app runs) beside the script, so
// mlflow logs as it does on this machine. When the job ends, the app copies its runs into
// the project's store and its new files into the launch's outputs/ folder.
//
// On the cluster, under the work folder (~/research-companion by default):
//
//	bin/trackingd-<hash>             the tracking server, sent once per version
//	envs/<hash>/                     environments, one per package list, shared by projects
//	projects/<name>-<hash>/data/     the project's data/, sent again only where it changed
//	projects/<name>-<hash>/launches/<id>/   the code, job.sh, output.log, runs/ and outputs
//
// The jobs keep running when the app quits. The app looks for them again when the
// project's launches are next listed.

// The tracking server for Linux clusters, built by `make trackingd`.
//
//go:embed remote
var remoteFS embed.FS

func trackingdFor(arch string) string {
	goarch := map[string]string{"x86_64": "amd64", "amd64": "amd64", "aarch64": "arm64", "arm64": "arm64"}[arch]
	if goarch == "" {
		return ""
	}
	name := "remote/trackingd-linux-" + goarch + ".gz"
	if _, err := fs.Stat(remoteFS, name); err != nil {
		return ""
	}
	return name
}

// Resources are the job's sbatch options.
type Resources struct {
	Partition string `json:"partition"`
	Time      string `json:"time"`  // --time: minutes, HH:MM:SS or D-HH:MM
	Nodes     int    `json:"nodes"` // 0 or 1: one node
	CPUs      int    `json:"cpus"`  // --cpus-per-task
	Mem       string `json:"mem"`   // --mem, per node: 8G
	GPUs      int    `json:"gpus"`  // --gpus
	Extra     string `json:"extra"` // more sbatch options, one per line
}

var (
	partRe = regexp.MustCompile(`^[\w.,-]*$`)
	timeRe = regexp.MustCompile(`^(\d+-)?\d+(:\d+){0,2}$`)
	memRe  = regexp.MustCompile(`^\d+[KMGT]?$`)
)

func (r Resources) check() error {
	switch {
	case !partRe.MatchString(r.Partition):
		return fmt.Errorf("%q isn't a partition name", r.Partition)
	case r.Time != "" && !timeRe.MatchString(r.Time):
		return fmt.Errorf("time limit %q: use minutes, HH:MM:SS or D-HH:MM", r.Time)
	case r.Mem != "" && !memRe.MatchString(strings.ToUpper(r.Mem)):
		return fmt.Errorf("memory %q: use a number with K, M, G or T, such as 8G", r.Mem)
	case r.Nodes < 0 || r.CPUs < 0 || r.GPUs < 0:
		return errors.New("counts can't be negative")
	}
	for _, line := range strings.Split(r.Extra, "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "#SBATCH"))
		if line != "" && !strings.HasPrefix(line, "-") {
			return fmt.Errorf("extra option %q: each line is an sbatch option, such as --qos=long", line)
		}
	}
	return nil
}

// ---- the registry ----

type remoteJob struct {
	root    string
	l       Launch
	c       Cluster
	cancel  context.CancelFunc // while preparing
	stopped bool               // the user asked to stop it
	busy    bool               // the watcher is fetching its results
}

type remotes struct {
	mu      sync.Mutex
	jobs    map[string]*remoteJob // by launch id
	wake    chan struct{}
	running bool
	done    chan struct{}
}

func (r *remotes) has(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.jobs[id] != nil
}

func (r *remotes) quit() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, j := range r.jobs {
		if j.cancel != nil {
			j.cancel()
		}
	}
	if r.done != nil {
		close(r.done)
		r.done = nil
	}
}

// save writes the launch record. Call with r.mu held.
func (j *remoteJob) save() { writeLaunch(j.root, j.l) }

func (a *App) remoteState(root string, l Launch) string {
	a.remote.mu.Lock()
	j := a.remote.jobs[l.ID]
	var state string
	if j != nil {
		state = j.l.State
	}
	a.remote.mu.Unlock()
	if j != nil {
		return state
	}
	switch l.State {
	case "preparing":
		return "lost" // the app quit before the job went in
	case "queued", "running", "fetching":
		if l.JobID != "" {
			a.watch(root, l)
		}
	}
	return l.State
}

// watch adds a submitted job to the watcher.
func (a *App) watch(root string, l Launch) {
	c, err := a.cluster(l.Cluster)
	if err != nil {
		return // the cluster left settings: nothing to ask
	}
	a.remote.mu.Lock()
	if a.remote.jobs == nil {
		a.remote.jobs = map[string]*remoteJob{}
	}
	if a.remote.jobs[l.ID] == nil {
		a.remote.jobs[l.ID] = &remoteJob{root: root, l: l, c: c}
	}
	a.startWatcher()
	a.remote.mu.Unlock()
	a.poke()
}

func (a *App) poke() {
	a.remote.mu.Lock()
	w := a.remote.wake
	a.remote.mu.Unlock()
	if w != nil {
		select {
		case w <- struct{}{}:
		default:
		}
	}
}

// ---- launching ----

func (a *App) launchRemote(root string, l Launch) (Launch, error) {
	c, err := a.cluster(l.Cluster)
	if err != nil {
		return Launch{}, err
	}
	if l.Resources == nil {
		l.Resources = &Resources{}
	}
	if err := l.Resources.check(); err != nil {
		return Launch{}, err
	}
	l.ClusterName = c.Name
	codeDir, err := record(root, &l)
	if err != nil {
		return Launch{}, err
	}
	l.State = "preparing"
	if err := os.WriteFile(filepath.Join(launchDir(root, l.ID), "output.log"), nil, 0o644); err != nil {
		return Launch{}, err
	}
	if err := writeLaunch(root, l); err != nil {
		return Launch{}, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &remoteJob{root: root, l: l, c: c, cancel: cancel}
	a.remote.mu.Lock()
	if a.remote.jobs == nil {
		a.remote.jobs = map[string]*remoteJob{}
	}
	a.remote.jobs[l.ID] = j
	a.remote.mu.Unlock()
	go a.submit(ctx, j, codeDir)
	return l, nil
}

// logTo appends a line of the app's own to a launch's output.
func logTo(root, id, format string, args ...any) {
	f, err := os.OpenFile(filepath.Join(launchDir(root, id), "output.log"), os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "[research-companion] "+format+"\n", args...)
}

func (a *App) submit(ctx context.Context, j *remoteJob, codeDir string) {
	root, id := j.root, j.l.ID
	fail := func(err error) {
		a.remote.mu.Lock()
		defer a.remote.mu.Unlock()
		if j.stopped || ctx.Err() != nil {
			j.l.State = "stopped"
			logTo(root, id, "Stopped before the job was submitted.")
		} else {
			j.l.State = "failed"
			logTo(root, id, "%s", err)
		}
		j.l.Ended = time.Now().UnixMilli()
		j.l.ExitCode = -1
		j.save()
		delete(a.remote.jobs, id)
	}
	ssh := sshClient{j.c}
	logTo(root, id, "Connecting to %s (%s).", j.c.Name, j.c.Host)
	base, err := ssh.workDir(ctx)
	if err != nil {
		fail(err)
		return
	}
	archOut, err := ssh.output(ctx, "uname -m")
	if err != nil {
		fail(err)
		return
	}
	tracker, err := sendTrackingd(ctx, ssh, base, lastLine(archOut))
	if err != nil {
		fail(err)
		return
	}
	proj := base + "/projects/" + projectSlug(root)
	L := proj + "/launches/" + id
	a.remote.mu.Lock()
	j.l.RemoteDir = L
	j.save()
	a.remote.mu.Unlock()

	if err := syncData(ctx, ssh, root, proj, func(s string) { logTo(root, id, "%s", s) }); err != nil {
		fail(fmt.Errorf("sending data/: %w", err))
		return
	}

	reqs, err := os.ReadFile(filepath.Join(launchDir(root, id), "requirements.txt"))
	if err != nil {
		fail(err)
		return
	}
	sum := sha256.Sum256(reqs)
	env := base + "/envs/" + hex.EncodeToString(sum[:])[:16]
	token := newToken()
	job := jobScript(j.l, j.c, L, env, tracker, token)
	logTo(root, id, "Sending the code.")
	if err := sendLaunch(ctx, ssh, codeDir, L, map[string][]byte{"requirements.txt": reqs, "job.sh": []byte(job)}); err != nil {
		fail(fmt.Errorf("sending the code: %w", err))
		return
	}

	logTo(root, id, "Making the Python environment, unless one with these packages exists.")
	logf, err := os.OpenFile(filepath.Join(launchDir(root, id), "output.log"), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		fail(err)
		return
	}
	err = ssh.run(ctx, envScript(env, L+"/requirements.txt", pythonMinor(j.l.Python)), nil, logf)
	logf.Close()
	if err != nil {
		fail(fmt.Errorf("making the environment: %w", err))
		return
	}

	out, err := ssh.output(ctx, "cd "+q(L)+" && touch .rc-start && sbatch --parsable job.sh")
	if err != nil {
		fail(fmt.Errorf("sbatch: %w", err))
		return
	}
	jobID, _, _ := strings.Cut(lastLine(out), ";") // "id;cluster" on federated clusters
	if _, err := strconv.Atoi(jobID); err != nil {
		fail(fmt.Errorf("sbatch said %q, not a job id", lastLine(out)))
		return
	}
	logTo(root, id, "Submitted as Slurm job %s. Waiting for it to start.", jobID)
	a.remote.mu.Lock()
	j.l.JobID = jobID
	j.l.State = "queued"
	j.cancel = nil
	j.save()
	a.startWatcher()
	stop := j.stopped
	a.remote.mu.Unlock()
	if stop {
		a.stopRemote(id)
	}
	a.poke()
}

func projectSlug(root string) string {
	name := regexp.MustCompile(`[^\w.-]+`).ReplaceAllString(filepath.Base(root), "-")
	sum := sha256.Sum256([]byte(root))
	return strings.Trim(name, "-.") + "-" + hex.EncodeToString(sum[:])[:8]
}

func pythonMinor(v string) string {
	parts := strings.Split(v, ".")
	if len(parts) >= 2 {
		return parts[0] + "." + parts[1]
	}
	return "3"
}

// sendTrackingd puts the tracking server on the cluster once per build, and returns its path.
func sendTrackingd(ctx context.Context, ssh sshClient, base, arch string) (string, error) {
	name := trackingdFor(arch)
	if name == "" {
		return "", fmt.Errorf("the app has no tracking server for %s machines. Build it with make trackingd", arch)
	}
	gz, err := remoteFS.ReadFile(name)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(gz)
	dst := base + "/bin/trackingd-" + hex.EncodeToString(sum[:])[:12]
	if ssh.plain(ctx, "test -x "+q(dst), nil, nil) == nil {
		return dst, nil
	}
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return "", err
	}
	tmp := dst + ".tmp"
	cmd := fmt.Sprintf("mkdir -p %s && cat > %s && chmod 755 %s && mv %s %s", q(base+"/bin"), q(tmp), q(tmp), q(tmp), q(dst))
	if err := ssh.plain(ctx, cmd, zr, nil); err != nil {
		return "", fmt.Errorf("sending the tracking server: %w", err)
	}
	return dst, nil
}

// syncData sends the files of data/ that the cluster's copy lacks or has in another
// version, and removes files that left data/. The cluster keeps a list of what it holds.
func syncData(ctx context.Context, ssh sshClient, root, proj string, say func(string)) error {
	files, err := dataManifest(root)
	if err != nil {
		return err
	}
	var held []DataFile
	if out, err := ssh.output(ctx, "cat "+q(proj+"/data.json")+" 2>/dev/null || true"); err == nil {
		json.Unmarshal([]byte(strings.TrimSpace(out)), &held)
	}
	have := map[string]DataFile{}
	for _, f := range held {
		have[f.Path] = f
	}
	var send []DataFile
	var sendBytes int64
	keep := map[string]bool{}
	for _, f := range files {
		keep[f.Path] = true
		if h, ok := have[f.Path]; ok && h.Size == f.Size && h.Hash == f.Hash && (f.Hash != "" || h.Mod == f.Mod) {
			continue
		}
		send = append(send, f)
		sendBytes += f.Size
	}
	var gone []string
	for _, f := range held {
		if !keep[f.Path] {
			gone = append(gone, f.Path)
		}
	}
	if len(send) == 0 && len(gone) == 0 && len(held) == len(files) {
		if len(files) > 0 {
			say(fmt.Sprintf("data/ is up to date on the cluster (%s).", plural(len(files), "file")))
		}
		return ssh.plain(ctx, "mkdir -p "+q(proj+"/data"), nil, nil)
	}
	if len(send) > 0 {
		say(fmt.Sprintf("Sending %s of data/ (%s).", plural(len(send), "file"), sizeText(sendBytes)))
		paths := make([]string, len(send))
		for i, f := range send {
			paths[i] = f.Path
		}
		if err := sendTar(ctx, ssh, proj, func(tw *tar.Writer) error {
			for _, p := range paths {
				if err := addFile(tw, filepath.Join(root, filepath.FromSlash(p)), p); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	if len(gone) > 0 {
		say(fmt.Sprintf("Removing %s that left data/.", plural(len(gone), "file")))
		list := strings.Join(gone, "\x00")
		if err := ssh.plain(ctx, "cd "+q(proj)+" && xargs -0 rm -f --", strings.NewReader(list), nil); err != nil {
			return err
		}
	}
	b, _ := json.Marshal(files)
	return ssh.plain(ctx, "mkdir -p "+q(proj+"/data")+" && cat > "+q(proj+"/data.json"), bytes.NewReader(b), nil)
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}

func sizeText(n int64) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	case n < 1<<30:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%.2f GB", float64(n)/(1<<30))
}

// sendTar streams a tar made by fill into dir on the cluster.
func sendTar(ctx context.Context, ssh sshClient, dir string, fill func(*tar.Writer) error) error {
	pr, pw := io.Pipe()
	go func() {
		tw := tar.NewWriter(pw)
		err := fill(tw)
		if err == nil {
			err = tw.Close()
		}
		pw.CloseWithError(err)
	}()
	err := ssh.plain(ctx, "mkdir -p "+q(dir)+" && tar -x -m -f - -C "+q(dir), pr, nil)
	pr.Close()
	return err
}

func addFile(tw *tar.Writer, src, name string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: int64(info.Mode().Perm()), Size: info.Size(), ModTime: info.ModTime(), Typeflag: tar.TypeReg}); err != nil {
		return err
	}
	_, err = io.Copy(tw, f)
	return err
}

// sendLaunch sends the launch's copy of the project, and the extra files, into L. data
// links to the project's data/ on the cluster.
func sendLaunch(ctx context.Context, ssh sshClient, codeDir, L string, extra map[string][]byte) error {
	err := sendTar(ctx, ssh, L, func(tw *tar.Writer) error {
		err := filepath.WalkDir(codeDir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !d.Type().IsRegular() {
				return err
			}
			return addFile(tw, p, filepath.ToSlash(mustRel(codeDir, p)))
		})
		if err != nil {
			return err
		}
		names := make([]string, 0, len(extra))
		for n := range extra {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			mode := int64(0o644)
			if strings.HasSuffix(n, ".sh") {
				mode = 0o755
			}
			if err := tw.WriteHeader(&tar.Header{Name: n, Mode: mode, Size: int64(len(extra[n])), ModTime: time.Now(), Typeflag: tar.TypeReg}); err != nil {
				return err
			}
			if _, err := tw.Write(extra[n]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return ssh.plain(ctx, "ln -sfn ../../data "+q(L+"/data"), nil, nil)
}

// envScript makes the environment once per package list. A lock keeps two launches from
// making the same one at once. uv when the cluster has it, else python3 -m venv and pip.
func envScript(env, reqs, python string) string {
	// No exit in here: exit in a login shell runs ~/.bash_logout, whose status can replace it.
	return fmt.Sprintf(`set -e
E=%s
mkdir -p "$(dirname "$E")"
exec 9>"$E.lock"
flock 9
if [ -f "$E/.ready" ]; then
  echo "Using the environment $E."
else
rm -rf "$E"
UV=$(command -v uv || ls "$HOME/.local/bin/uv" "$HOME/.cargo/bin/uv" 2>/dev/null | head -1 || true)
if [ -n "$UV" ]; then
  echo "uv: Python %s and the launch's packages into $E."
  "$UV" venv --quiet --python %s "$E"
  "$UV" pip install --python "$E/bin/python" -r %s
else
  echo "No uv on the cluster: python3 -m venv and pip into $E. The Python version may differ from this machine's."
  python3 -m venv "$E"
  "$E/bin/python" -m pip install --quiet -r %s
fi
touch "$E/.ready"
fi`, q(env), python, q(python), q(reqs), q(reqs))
}

// jobScript is the batch script: sbatch options, the tracking server, then the program.
func jobScript(l Launch, c Cluster, L, env, tracker, token string) string {
	r := Resources{}
	if l.Resources != nil {
		r = *l.Resources
	}
	if r.Partition == "" {
		r.Partition = c.Partition
	}
	var b strings.Builder
	b.WriteString("#!/bin/bash\n")
	opt := func(format string, args ...any) { fmt.Fprintf(&b, "#SBATCH "+format+"\n", args...) }
	opt("--job-name=%s", strings.TrimSuffix(path.Base(l.Script), ".py"))
	opt("--output=%s/output.log", L)
	opt("--chdir=%s/%s", L, l.Dir)
	if r.Partition != "" {
		opt("--partition=%s", r.Partition)
	}
	if c.Account != "" && partRe.MatchString(c.Account) {
		opt("--account=%s", c.Account)
	}
	if r.Time != "" {
		opt("--time=%s", r.Time)
	}
	if r.Nodes > 1 {
		opt("--nodes=%d", r.Nodes)
	}
	if r.CPUs > 0 {
		opt("--cpus-per-task=%d", r.CPUs)
	}
	if r.Mem != "" {
		opt("--mem=%s", strings.ToUpper(r.Mem))
	}
	if r.GPUs > 0 {
		opt("--gpus=%d", r.GPUs)
	}
	for _, line := range strings.Split(r.Extra, "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "#SBATCH"))
		if line != "" {
			opt("%s", line)
		}
	}
	args := make([]string, len(l.Args))
	for i, a := range l.Args {
		args[i] = q(a)
	}
	fmt.Fprintf(&b, `
# Written by research-companion for launch %s.
L=%s
%s
# The job's own tracking server. The app copies its runs into the project when the job ends.
mkdir -p "$L/runs/artifacts"
rm -f "$L/runs/port"
export MLFLOW_TRACKING_TOKEN=%s
%s -db "$L/runs/mlflow.db" -artifacts "$L/runs/artifacts" -addr 0.0.0.0:0 -portfile "$L/runs/port" 2>>"$L/runs/trackingd.log" &
T=$!
for _ in $(seq 200); do [ -s "$L/runs/port" ] && break; sleep 0.1; done
if [ ! -s "$L/runs/port" ]; then echo "The tracking server didn't start. See $L/runs/trackingd.log." >&2; exit 1; fi
export MLFLOW_TRACKING_URI="http://$(hostname):$(cat "$L/runs/port")"
export RC_LAUNCH_ID=%s PYTHONUNBUFFERED=1
%s -u "$L/%s" %s
rc=$?
echo $rc > "$L/exit"
kill $T 2>/dev/null
wait $T 2>/dev/null
exit $rc
`, l.ID, q(L), c.Setup, token, q(tracker), l.ID, q(env+"/bin/python"), l.Script, strings.Join(args, " "))
	return b.String()
}

// ---- stopping ----

func (a *App) stopRemote(id string) error {
	a.remote.mu.Lock()
	j := a.remote.jobs[id]
	if j == nil {
		a.remote.mu.Unlock()
		return nil
	}
	j.stopped = true
	if j.cancel != nil {
		j.cancel()
		a.remote.mu.Unlock()
		return nil
	}
	c, jobID := j.c, j.l.JobID
	a.remote.mu.Unlock()
	if jobID == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := (sshClient{c}).run(ctx, "scancel "+jobID, nil, nil); err != nil {
		return err
	}
	a.poke()
	return nil
}

// ---- watching ----

const watchEvery = 10 * time.Second

// startWatcher starts the loop that asks clusters about their jobs. Call with r.mu held.
func (a *App) startWatcher() {
	if a.remote.running {
		return
	}
	a.remote.running = true
	a.remote.wake = make(chan struct{}, 1)
	a.remote.done = make(chan struct{})
	go a.watchLoop(a.remote.wake, a.remote.done)
}

func (a *App) watchLoop(wake, done chan struct{}) {
	t := time.NewTicker(watchEvery)
	defer t.Stop()
	for {
		a.checkJobs()
		select {
		case <-done:
			return
		case <-t.C:
		case <-wake:
		}
	}
}

type jobState struct {
	state string // Slurm's
	exit  int
	known bool
}

// checkJobs asks each cluster about its jobs in one call, copies new output, and fetches
// the results of jobs that ended.
func (a *App) checkJobs() {
	a.remote.mu.Lock()
	byCluster := map[string][]*remoteJob{}
	for _, j := range a.remote.jobs {
		if j.l.JobID != "" && !j.busy {
			byCluster[j.c.ID] = append(byCluster[j.c.ID], j)
		}
	}
	a.remote.mu.Unlock()
	for _, jobs := range byCluster {
		a.checkCluster(jobs)
	}
}

func (a *App) checkCluster(jobs []*remoteJob) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	ssh := sshClient{jobs[0].c}
	ids := make([]string, len(jobs))
	var exits strings.Builder
	for i, j := range jobs {
		ids[i] = j.l.JobID
		fmt.Fprintf(&exits, "printf '%%s|%%s\\n' %s \"$(cat %s 2>/dev/null)\"\n", j.l.JobID, q(j.l.RemoteDir+"/exit"))
	}
	list := strings.Join(ids, ",")
	script := "sacct -n -P -X -j " + list + " -o JobID,State,ExitCode 2>/dev/null | sed 's/^/A|/'\n" +
		"squeue -h -j " + list + " -o '%i|%T' 2>/dev/null | sed 's/^/Q|/'\n" +
		exits.String()
	out, err := ssh.output(ctx, script)
	if err != nil {
		return // the network or the cluster is away. Ask again next time.
	}
	acct, queue, exit := map[string]jobState{}, map[string]string{}, map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimSpace(line), "|")
		switch {
		case len(f) == 4 && f[0] == "A":
			code, _, _ := strings.Cut(f[3], ":")
			n, _ := strconv.Atoi(code)
			acct[f[1]] = jobState{state: strings.Fields(f[2] + " ")[0], exit: n, known: true}
		case len(f) == 3 && f[0] == "Q":
			queue[f[1]] = f[2]
		case len(f) == 2:
			exit[f[0]] = f[1]
		}
	}
	for _, j := range jobs {
		st := acct[j.l.JobID]
		if !st.known {
			if s, ok := queue[j.l.JobID]; ok {
				st = jobState{state: s, known: true}
			} else if e, ok := exit[j.l.JobID]; ok && e != "" {
				n, _ := strconv.Atoi(e)
				st = jobState{state: "COMPLETED", exit: n, known: true}
				if n != 0 {
					st.state = "FAILED"
				}
			}
		}
		a.jobUpdate(ctx, j, st)
	}
}

func appState(slurm string) string {
	switch slurm {
	case "PENDING", "REQUEUED", "REQUEUE_HOLD", "REQUEUE_FED", "RESIZING", "SUSPENDED", "STOPPED":
		return "queued"
	case "RUNNING", "COMPLETING", "CONFIGURING", "STAGE_OUT", "SIGNALING":
		return "running"
	case "COMPLETED":
		return "finished"
	case "CANCELLED":
		return "stopped"
	}
	return "failed" // FAILED, TIMEOUT, OUT_OF_MEMORY, NODE_FAIL, BOOT_FAIL, DEADLINE, PREEMPTED
}

func (a *App) jobUpdate(ctx context.Context, j *remoteJob, st jobState) {
	a.remote.mu.Lock()
	state := j.l.State
	stopped := j.stopped
	a.remote.mu.Unlock()
	next := state
	switch {
	case st.known:
		next = appState(st.state)
	case stopped:
		next = "stopped"
	default:
		// Not in accounting, not in the queue, no exit file: the job ended without
		// running the script to its end. A cluster with no accounting forgets jobs.
		next = "failed"
		st.state = "gone from the queue"
	}
	if next == "running" || next == "queued" {
		if next == "running" {
			a.copyLog(ctx, j)
		}
		if next != state {
			a.remote.mu.Lock()
			j.l.State = next
			j.save()
			a.remote.mu.Unlock()
		}
		return
	}
	// It ended: fetch what it made, then let it go.
	a.remote.mu.Lock()
	j.busy = true
	j.l.State = "fetching"
	j.save()
	a.remote.mu.Unlock()
	go func() {
		fctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
		defer cancel()
		a.copyLog(fctx, j)
		if next == "failed" && st.state != "FAILED" {
			logTo(j.root, j.l.ID, "Slurm: %s.", st.state)
		}
		note := a.fetchResults(fctx, j, next)
		a.remote.mu.Lock()
		j.l.State = next
		j.l.ExitCode = st.exit
		if next == "stopped" && st.exit == 0 {
			j.l.ExitCode = -1
		}
		j.l.Ended = time.Now().UnixMilli()
		if note != "" {
			j.l.Note = strings.TrimSpace(j.l.Note + " " + note)
		}
		j.save()
		delete(a.remote.jobs, j.l.ID)
		a.remote.mu.Unlock()
	}()
}

const maxLogChunk = 4 << 20

// copyLog appends what the job wrote since the last copy to the launch's output.log.
func (a *App) copyLog(ctx context.Context, j *remoteJob) {
	a.remote.mu.Lock()
	off, L, root, id := j.l.LogOffset, j.l.RemoteDir, j.root, j.l.ID
	a.remote.mu.Unlock()
	for {
		var buf bytes.Buffer
		cmd := fmt.Sprintf("tail -c +%d %s 2>/dev/null | head -c %d", off+1, q(L+"/output.log"), maxLogChunk)
		if err := (sshClient{j.c}).plain(ctx, cmd, nil, &buf); err != nil || buf.Len() == 0 {
			return
		}
		f, err := os.OpenFile(filepath.Join(launchDir(root, id), "output.log"), os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644)
		if err != nil {
			return
		}
		f.Write(buf.Bytes())
		f.Close()
		off += int64(buf.Len())
		a.remote.mu.Lock()
		j.l.LogOffset = off
		j.save()
		a.remote.mu.Unlock()
		if buf.Len() < maxLogChunk {
			return
		}
	}
}

const maxOutputs = 1 << 30

// fetchResults copies the job's runs into the project's store and its new files into
// outputs/. It returns a note for the launch record on anything that didn't come back.
func (a *App) fetchResults(ctx context.Context, j *remoteJob, final string) string {
	ssh := sshClient{j.c}
	root, l := j.root, j.l
	dir := launchDir(root, l.ID)
	var notes []string

	// Runs.
	tmp := filepath.Join(dir, ".fetch")
	os.RemoveAll(tmp)
	defer os.RemoveAll(tmp)
	var tb bytes.Buffer
	err := ssh.plain(ctx, "cd "+q(l.RemoteDir)+" && if [ -f runs/mlflow.db ]; then tar -c -f - runs; fi", nil, &tb)
	if err == nil && tb.Len() > 0 {
		err = untar(&tb, tmp, nil)
	}
	if err == nil {
		if _, serr := os.Stat(filepath.Join(tmp, "runs", "mlflow.db")); serr == nil {
			var n int
			n, err = a.mergeRuns(root, l, filepath.Join(tmp, "runs"), final)
			if err == nil && n > 0 {
				logTo(root, l.ID, "Copied %s into the project.", plural(n, "run"))
			}
		}
	}
	if err != nil {
		notes = append(notes, "Its runs didn't come back: "+err.Error()+".")
		logTo(root, l.ID, "Copying the runs failed: %s", err)
	}

	// Outputs: files the job made or changed.
	var list bytes.Buffer
	find := "cd " + q(l.RemoteDir) + " && find . -newer .rc-start -type f ! -path './runs/*' ! -name output.log ! -name exit -printf '%s\\t%P\\0'"
	if err := ssh.plain(ctx, find, nil, &list); err != nil {
		return strings.Join(append(notes, "Its outputs weren't listed: "+err.Error()+"."), " ")
	}
	var names []string
	var total int64
	var left int
	for _, rec := range strings.Split(list.String(), "\x00") {
		size, name, ok := strings.Cut(rec, "\t")
		if !ok || name == "" {
			continue
		}
		n, _ := strconv.ParseInt(size, 10, 64)
		if total+n > maxOutputs {
			left++
			continue
		}
		total += n
		names = append(names, name)
	}
	if len(names) > 0 {
		logTo(root, l.ID, "Copying %s (%s) into runs/launches/%s/outputs.", plural(len(names), "new file"), sizeText(total), l.ID)
		pr, pw := io.Pipe()
		go func() {
			pw.CloseWithError(ssh.plain(ctx, "cd "+q(l.RemoteDir)+" && tar -c -f - --null -T -", strings.NewReader(strings.Join(names, "\x00")+"\x00"), pw))
		}()
		count := 0
		if err := untar(pr, filepath.Join(dir, "outputs"), &count); err != nil {
			notes = append(notes, "Copying its outputs failed: "+err.Error()+".")
		}
		pr.Close()
		a.remote.mu.Lock()
		j.l.Outputs = count
		a.remote.mu.Unlock()
	}
	if left > 0 {
		notes = append(notes, fmt.Sprintf("%s stayed on the cluster in %s: past the 1 GB copy limit.", plural(left, "output file"), l.RemoteDir))
	}
	return strings.Join(notes, " ")
}

// untar writes a tar stream under dst. Entries that would land outside it, and links, are skipped.
func untar(r io.Reader, dst string, count *int) error {
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := path.Clean(strings.TrimPrefix(h.Name, "./"))
		if name == "." || strings.HasPrefix(name, "../") || name == ".." || path.IsAbs(name) {
			continue
		}
		out := filepath.Join(dst, filepath.FromSlash(name))
		switch h.Typeflag {
		case tar.TypeDir:
			os.MkdirAll(out, 0o755)
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(out, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, os.FileMode(h.Mode).Perm()|0o600)
			if err != nil {
				return err
			}
			_, err = io.Copy(f, tr)
			f.Close()
			if err != nil {
				return err
			}
			os.Chtimes(out, h.ModTime, h.ModTime)
			if count != nil {
				*count++
			}
		}
	}
}

// mergeRuns copies a job's store into the project's, with the launch's tags on each run,
// and moves the artifacts across. Runs the job left open end with it.
func (a *App) mergeRuns(root string, l Launch, runsDir, final string) (int, error) {
	dst, err := tracking.Open(filepath.Join(root, "runs", "mlflow.db"))
	if err != nil {
		return 0, err
	}
	defer dst.Close()
	tags := []tracking.Tag{
		{Key: launchTag, Value: l.ID},
		{Key: "mlflow.source.name", Value: l.Script},
		{Key: "mlflow.source.type", Value: "JOB"},
		{Key: "rc.cluster", Value: l.ClusterName},
		{Key: "rc.slurm_job", Value: l.JobID},
	}
	if l.Commit != "" {
		tags = append(tags, tracking.Tag{Key: "mlflow.source.git.commit", Value: l.Commit})
	}
	if l.From != "" {
		tags = append(tags, tracking.Tag{Key: "rc.rerun_of", Value: l.From})
	}
	m, err := dst.Merge(filepath.Join(runsDir, "mlflow.db"), tags)
	if err != nil {
		return 0, err
	}
	art := filepath.Join(root, "runs", "artifacts")
	for _, mv := range m.Moves {
		from := tracking.ArtifactDir(filepath.Join(runsDir, "artifacts"), mv.From)
		to := tracking.ArtifactDir(art, mv.To)
		if from == "" || to == "" {
			continue
		}
		if _, err := os.Stat(from); err != nil {
			continue
		}
		os.RemoveAll(to)
		os.MkdirAll(filepath.Dir(to), 0o755)
		if err := os.Rename(from, to); err != nil {
			return 0, err
		}
	}
	status := map[string]string{"stopped": "KILLED", "failed": "FAILED", "finished": "FINISHED"}[final]
	end := time.Now().UnixMilli()
	for _, id := range m.Runs {
		if r, err := dst.GetRun(id); err == nil && r.Info.Status == "RUNNING" {
			dst.UpdateRun(id, status, &end, "")
		}
	}
	return len(m.Runs), nil
}
