package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"research-companion/tracking"
)

// A launch is one program the app started to make runs: a Python script with its arguments.
// It records what is needed to run it again: the command, a copy of code/, the Python
// packages and the git commit. Its output goes to a log file.
//
// Each launch gets its own tracking token. Every run the program creates with it gets the
// tag rc.launch, so the script can call set_experiment and start_run as it likes, make
// one run or a sweep of them, and each still links back to its launch.
//
// Files: runs/launches/<id>/launch.json, output.log, requirements.txt, data.json, code/.

type Launch struct {
	ID        string   `json:"id"`
	Script    string   `json:"script"` // relative to the project, forward slashes
	Args      []string `json:"args"`
	Dir       string   `json:"dir"`              // working folder, relative to the project
	From      string   `json:"from"`             // the launch whose copy of the code ran, for a rerun
	Python    string   `json:"python"`           // version
	Commit    string   `json:"commit,omitempty"` // git HEAD, when the project is a repo
	Dirty     bool     `json:"dirty"`            // uncommitted changes then
	Started   int64    `json:"started"`          // unix ms
	Ended     int64    `json:"ended"`
	State     string   `json:"state"` // running, finished, failed, stopped
	ExitCode  int      `json:"exitCode"`
	Note      string   `json:"note,omitempty"` // what the copy of the code left out
	DataFiles int      `json:"dataFiles"`      // files in data/ at launch
	DataBytes int64    `json:"dataBytes"`
	Runs      []string `json:"runs"` // run ids, filled when read

	// On a cluster. Cluster is "" for a launch on this machine.
	Cluster     string     `json:"cluster,omitempty"` // cluster id from settings
	ClusterName string     `json:"clusterName,omitempty"`
	Resources   *Resources `json:"resources,omitempty"`
	JobID       string     `json:"jobId,omitempty"`     // Slurm's
	RemoteDir   string     `json:"remoteDir,omitempty"` // the launch's folder on the cluster
	LogOffset   int64      `json:"logOffset,omitempty"` // bytes of the job's output copied here
	Outputs     int        `json:"outputs,omitempty"`   // files fetched into outputs/
}

const (
	launchTag     = "rc.launch"
	maxSnapFile   = 2 << 20  // files over this stay out of the copy: data, not code
	maxSnapTotal  = 50 << 20 // and the copy stops here
	maxLogRead    = 256 << 10
	launchHistory = 100
)

type liveLaunch struct {
	root    string
	cmd     *exec.Cmd
	token   string
	tags    []tracking.Tag
	stopped bool
	done    chan struct{}
}

// launches is the registry of running programs, shared by every tracking server.
type launches struct {
	mu   sync.Mutex
	live map[string]*liveLaunch // by launch id
}

func (l *launches) LaunchTags(token string) ([]tracking.Tag, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, x := range l.live {
		if token != "" && x.token == token {
			return x.tags, true
		}
	}
	return nil, false
}

// busy says whether a project has launches running.
func (l *launches) busy(root string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, x := range l.live {
		if x.root == root {
			return true
		}
	}
	return false
}

func launchDir(root, id string) string { return filepath.Join(root, "runs", "launches", id) }

func venvPython(root string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(root, ".venv", "Scripts", "python.exe")
	}
	return filepath.Join(root, ".venv", "bin", "python")
}

// LaunchScript runs a Python file of the project as a recorded launch.
func (a *App) LaunchScript(root, script string, args []string) (Launch, error) {
	p, err := readProject(root)
	if err != nil {
		return Launch{}, err
	}
	full, err := inside(p.Path, script)
	if err != nil {
		return Launch{}, err
	}
	if info, err := os.Stat(full); err != nil || info.IsDir() {
		return Launch{}, fmt.Errorf("%s is not a file", script)
	}
	rel := filepath.ToSlash(mustRel(p.Path, full))
	l := Launch{Script: rel, Args: args, Dir: filepath.ToSlash(filepath.Dir(rel))}
	return a.launch(p.Path, l)
}

// LaunchOnCluster runs a Python file of the project as a Slurm job on a cluster from settings.
func (a *App) LaunchOnCluster(root, script string, args []string, cluster string, res Resources) (Launch, error) {
	p, err := readProject(root)
	if err != nil {
		return Launch{}, err
	}
	full, err := inside(p.Path, script)
	if err != nil {
		return Launch{}, err
	}
	if info, err := os.Stat(full); err != nil || info.IsDir() {
		return Launch{}, fmt.Errorf("%s is not a file", script)
	}
	if err := res.check(); err != nil {
		return Launch{}, err
	}
	rel := filepath.ToSlash(mustRel(p.Path, full))
	l := Launch{Script: rel, Args: args, Dir: filepath.ToSlash(filepath.Dir(rel)), Cluster: cluster, Resources: &res}
	return a.launch(p.Path, l)
}

// RerunLaunch runs a launch again: its copy of the code, the same arguments and folder.
func (a *App) RerunLaunch(root, id string) (Launch, error) {
	p, err := readProject(root)
	if err != nil {
		return Launch{}, err
	}
	old, err := readLaunch(p.Path, id)
	if err != nil {
		return Launch{}, err
	}
	src := old.ID
	if old.From != "" {
		src = old.From // a rerun of a rerun runs the first copy
	}
	snap := filepath.Join(launchDir(p.Path, src), "code", filepath.FromSlash(old.Script))
	if _, err := os.Stat(snap); err != nil {
		return Launch{}, fmt.Errorf("the copy of %s from launch %s is gone", old.Script, src)
	}
	l := Launch{Script: old.Script, Args: old.Args, Dir: old.Dir, From: src, Cluster: old.Cluster, Resources: old.Resources}
	return a.launch(p.Path, l)
}

// record makes the launch's folder and its record: a copy of the code, the packages, the
// git commit and what data/ held. It returns the folder that mirrors the project for the
// run: this launch's copy, or for a rerun the first launch's.
func record(root string, l *Launch) (codeDir string, err error) {
	py := venvPython(root)
	if _, err := os.Stat(py); err != nil {
		return "", errors.New("this project has no .venv yet. Run a file in the Code view once to make it")
	}
	l.ID = time.Now().UTC().Format("20060102-150405") + "-" + newToken()[:6]
	l.Started = time.Now().UnixMilli()
	l.Runs = []string{}
	dir := launchDir(root, l.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	codeDir = filepath.Join(launchDir(root, l.From), "code")
	if l.From == "" {
		codeDir = filepath.Join(dir, "code")
		l.Note = snapshot(root, l.Script, codeDir)
	}
	l.Python, _ = freeze(py, filepath.Join(dir, "requirements.txt"))
	l.Commit, l.Dirty = gitState(root)
	if files, err := dataManifest(root); err == nil {
		b, _ := json.Marshal(files)
		os.WriteFile(filepath.Join(dir, "data.json"), b, 0o644)
		l.DataFiles = len(files)
		for _, f := range files {
			l.DataBytes += f.Size
		}
	}
	return codeDir, nil
}

func (a *App) launch(root string, l Launch) (Launch, error) {
	if l.Cluster != "" {
		return a.launchRemote(root, l)
	}
	ts, err := a.tracking.get(root)
	if err != nil {
		return Launch{}, err
	}
	codeDir, err := record(root, &l)
	if err != nil {
		return Launch{}, err
	}
	l.State = "running"
	dir := launchDir(root, l.ID)
	py := venvPython(root)
	scriptPath := filepath.Join(codeDir, filepath.FromSlash(l.Script))

	tags := []tracking.Tag{
		{Key: launchTag, Value: l.ID},
		{Key: "mlflow.source.name", Value: l.Script},
		{Key: "mlflow.source.type", Value: "LOCAL"},
	}
	if l.Commit != "" {
		tags = append(tags, tracking.Tag{Key: "mlflow.source.git.commit", Value: l.Commit})
	}
	if l.From != "" {
		tags = append(tags, tracking.Tag{Key: "rc.rerun_of", Value: l.From})
	}

	logf, err := os.Create(filepath.Join(dir, "output.log"))
	if err != nil {
		return Launch{}, err
	}
	// -u: unbuffered, so output shows as it happens.
	cmd := exec.Command(py, append([]string{"-u", scriptPath}, l.Args...)...)
	cmd.Dir = filepath.Join(root, filepath.FromSlash(l.Dir))
	token := newToken()
	cmd.Env = append(os.Environ(), "MLFLOW_TRACKING_URI="+ts.url, "MLFLOW_TRACKING_TOKEN="+token,
		"PYTHONUNBUFFERED=1", "RC_LAUNCH_ID="+l.ID,
		// UTF-8 output, as the log is read. On Windows Python would write the log in the
		// ANSI code page, and mlflow's run-end emoji then crashes the script.
		"PYTHONUTF8=1", "PYTHONIOENCODING=utf-8")
	cmd.Stdout, cmd.Stderr = logf, logf
	ownGroup(cmd)
	hideWindow(cmd)
	if err := cmd.Start(); err != nil {
		logf.Close()
		return Launch{}, err
	}
	live := &liveLaunch{root: root, cmd: cmd, token: token, tags: tags, done: make(chan struct{})}
	a.tracking.reg.mu.Lock()
	if a.tracking.reg.live == nil {
		a.tracking.reg.live = map[string]*liveLaunch{}
	}
	a.tracking.reg.live[l.ID] = live
	a.tracking.reg.mu.Unlock()
	if err := writeLaunch(root, l); err != nil {
		return Launch{}, err
	}

	go func() {
		err := cmd.Wait()
		logf.Close()
		a.tracking.reg.mu.Lock()
		stopped := live.stopped
		a.tracking.reg.mu.Unlock()
		l.Ended = time.Now().UnixMilli()
		l.ExitCode = cmd.ProcessState.ExitCode()
		switch {
		case stopped:
			l.State = "stopped"
		case err == nil:
			l.State = "finished"
		default:
			l.State = "failed"
		}
		// Runs the program left open end with it.
		status := map[string]string{"stopped": "KILLED", "failed": "FAILED", "finished": "FINISHED"}[l.State]
		if runs, err := launchRuns(ts.store, l.ID); err == nil {
			for _, r := range runs {
				if r.Info.Status == "RUNNING" {
					end := l.Ended
					ts.store.UpdateRun(r.Info.RunID, status, &end, "")
				}
			}
		}
		// The record first, then out of the live list: a reader never sees a launch that is
		// neither running nor ended.
		writeLaunch(root, l)
		a.tracking.reg.mu.Lock()
		delete(a.tracking.reg.live, l.ID)
		a.tracking.reg.mu.Unlock()
		close(live.done)
		a.tracking.release()
	}()
	return l, nil
}

// StopLaunch ends a running launch and the processes it started.
func (a *App) StopLaunch(id string) error {
	if a.remote.has(id) {
		return a.stopRemote(id)
	}
	a.tracking.reg.mu.Lock()
	live := a.tracking.reg.live[id]
	if live != nil {
		live.stopped = true
	}
	a.tracking.reg.mu.Unlock()
	if live == nil {
		return nil
	}
	killGroup(live.cmd, live.done)
	select {
	case <-live.done:
	case <-time.After(5 * time.Second):
	}
	return nil
}

// Launches lists the project's launches, newest first, with the runs each made.
func (a *App) Launches(root string) ([]Launch, error) {
	p, err := readProject(root)
	if err != nil {
		return nil, err
	}
	items, err := os.ReadDir(filepath.Join(p.Path, "runs", "launches"))
	if errors.Is(err, fs.ErrNotExist) {
		return []Launch{}, nil
	}
	if err != nil {
		return nil, err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name() > items[j].Name() })
	ts, err := a.tracking.get(p.Path)
	if err != nil {
		return nil, err
	}
	byLaunch := map[string][]string{}
	if runs, err := launchRuns(ts.store, ""); err == nil {
		for _, r := range runs {
			for _, t := range r.Data.Tags {
				if t.Key == launchTag {
					byLaunch[t.Value] = append(byLaunch[t.Value], r.Info.RunID)
				}
			}
		}
	}
	out := []Launch{}
	for _, it := range items {
		if len(out) == launchHistory {
			break
		}
		l, err := readLaunch(p.Path, it.Name())
		if err != nil {
			continue
		}
		if l.Cluster != "" {
			l.State = a.remoteState(p.Path, l)
		} else if l.State == "running" && !a.isLive(l.ID) {
			l.State = "lost" // the app quit while it ran
		}
		l.Runs = byLaunch[l.ID]
		if l.Runs == nil {
			l.Runs = []string{}
		}
		out = append(out, l)
	}
	return out, nil
}

func (a *App) isLive(id string) bool {
	a.tracking.reg.mu.Lock()
	defer a.tracking.reg.mu.Unlock()
	return a.tracking.reg.live[id] != nil
}

type LogChunk struct {
	Text   string `json:"text"`
	Offset int64  `json:"offset"` // where the next read starts
	State  string `json:"state"`
}

// LaunchLog reads a launch's output from offset on.
func (a *App) LaunchLog(root, id string, offset int64) (LogChunk, error) {
	l, err := readLaunch(root, id)
	if err != nil {
		return LogChunk{}, err
	}
	state := l.State
	if l.Cluster != "" {
		state = a.remoteState(root, l)
	} else if a.isLive(id) {
		state = "running"
	} else if state == "running" {
		state = "lost"
	}
	f, err := os.Open(filepath.Join(launchDir(root, id), "output.log"))
	if err != nil {
		return LogChunk{State: state, Offset: offset}, nil
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return LogChunk{}, err
	}
	b, err := io.ReadAll(io.LimitReader(f, maxLogRead))
	if err != nil {
		return LogChunk{}, err
	}
	return LogChunk{Text: string(b), Offset: offset + int64(len(b)), State: state}, nil
}

// LaunchPackages is the pip-style package list recorded at launch.
func (a *App) LaunchPackages(root, id string) (string, error) {
	if _, err := readLaunch(root, id); err != nil {
		return "", err
	}
	b, err := os.ReadFile(filepath.Join(launchDir(root, id), "requirements.txt"))
	return string(b), err
}

func readLaunch(root, id string) (Launch, error) {
	if id == "" || strings.ContainsAny(id, `/\.`) {
		return Launch{}, fmt.Errorf("no launch %q", id)
	}
	b, err := os.ReadFile(filepath.Join(launchDir(root, id), "launch.json"))
	if err != nil {
		return Launch{}, fmt.Errorf("no launch %q", id)
	}
	var l Launch
	return l, json.Unmarshal(b, &l)
}

func writeLaunch(root string, l Launch) error {
	l.Runs = nil
	b, _ := json.MarshalIndent(l, "", "  ")
	path := filepath.Join(launchDir(root, l.ID), "launch.json")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// launchRuns finds the runs a launch made, in every experiment, deleted ones too.
// An empty id finds every launched run.
func launchRuns(st *tracking.Store, id string) ([]tracking.Run, error) {
	exps, _, err := st.SearchExperiments("", "ALL", 50000, nil, "")
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, e := range exps {
		ids = append(ids, e.ExperimentID)
	}
	filter := "tags.`" + launchTag + "` != ''"
	if id != "" {
		filter = "tags.`" + launchTag + "` = '" + id + "'"
	}
	var all []tracking.Run
	token := ""
	for {
		runs, next, err := st.SearchRuns(ids, filter, "ALL", 50000, nil, token)
		if err != nil {
			return nil, err
		}
		all = append(all, runs...)
		if next == "" {
			return all, nil
		}
		token = next
	}
}

// snapshot copies code/ (and the script, if it lives elsewhere) into dst. Big files and
// tool folders stay out. Returns a note on what was left out, or "".
func snapshot(root, script, dst string) string {
	var total int64
	var skipped []string
	full := false
	copyFile := func(src, rel string) {
		info, err := os.Stat(src)
		if err != nil {
			return
		}
		if info.Size() > maxSnapFile {
			skipped = append(skipped, rel)
			return
		}
		if total+info.Size() > maxSnapTotal {
			full = true
			return
		}
		b, err := os.ReadFile(src)
		if err != nil {
			return
		}
		out := filepath.Join(dst, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(out), 0o755)
		if os.WriteFile(out, b, info.Mode().Perm()) == nil {
			total += info.Size()
		}
	}
	code := filepath.Join(root, "code")
	filepath.WalkDir(code, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if hiddenNames[d.Name()] || (d.IsDir() && strings.HasPrefix(d.Name(), ".") && path != code) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.IsDir() && d.Type().IsRegular() {
			copyFile(path, filepath.ToSlash(mustRel(root, path)))
		}
		return nil
	})
	if !strings.HasPrefix(script, "code/") {
		copyFile(filepath.Join(root, filepath.FromSlash(script)), script)
	}
	var note []string
	if len(skipped) > 0 {
		if len(skipped) > 5 {
			skipped = append(skipped[:5], "…")
		}
		note = append(note, "Files over 2 MB were left out of the copy: "+strings.Join(skipped, ", ")+".")
	}
	if full {
		note = append(note, "The copy stopped at 50 MB.")
	}
	return strings.Join(note, " ")
}

//go:embed freeze.py
var freezeCode string

// freeze writes the environment's packages, and returns the Python version.
func freeze(py, dst string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	freeze := exec.CommandContext(ctx, py, "-c", freezeCode)
	hideWindow(freeze)
	out, err := freeze.Output()
	if err != nil {
		return "", err
	}
	version, rest, _ := strings.Cut(string(out), "\n")
	return strings.TrimSpace(version), os.WriteFile(dst, []byte("# Python "+strings.TrimSpace(version)+"\n"+rest), 0o644)
}

func gitState(root string) (commit string, dirty bool) {
	if _, err := exec.LookPath("git"); err != nil {
		return headState(root) // no git program: go-git reads the repo
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	git := func(args ...string) ([]byte, error) {
		c := exec.CommandContext(ctx, "git", append([]string{"-C", root}, args...)...)
		hideWindow(c)
		return c.Output()
	}
	out, err := git("rev-parse", "HEAD")
	if err != nil {
		return "", false
	}
	st, _ := git("status", "--porcelain")
	return strings.TrimSpace(string(out)), len(bytes.TrimSpace(st)) > 0
}

// inside joins rel onto root and refuses paths that leave it.
func inside(root, rel string) (string, error) {
	full := filepath.Join(root, filepath.FromSlash(rel))
	back, err := filepath.Rel(root, full)
	if err != nil || back == ".." || strings.HasPrefix(back, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%q is outside the project", rel)
	}
	return full, nil
}

func mustRel(base, path string) string {
	r, err := filepath.Rel(base, path)
	if err != nil {
		return path
	}
	return r
}

// stopLaunches stops every running launch: the app is quitting.
func (a *App) stopLaunches() {
	a.tracking.reg.mu.Lock()
	ids := make([]string, 0, len(a.tracking.reg.live))
	for id := range a.tracking.reg.live {
		ids = append(ids, id)
	}
	a.tracking.reg.mu.Unlock()
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func(id string) { defer wg.Done(); a.StopLaunch(id) }(id)
	}
	wg.Wait()
}

func (l *launches) count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.live)
}
