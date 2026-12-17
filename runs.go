package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"research-companion/tracking"
)

// Each open project gets its own MLflow-compatible tracking server on a random local port.
// Runs go in <project>/runs/mlflow.db and artifacts in <project>/runs/artifacts. Code in the
// app's terminals and kernels finds it through MLFLOW_TRACKING_URI and MLFLOW_TRACKING_TOKEN.

type trackingServer struct {
	root  string
	store *tracking.Store
	srv   *http.Server
	url   string
	token string
}

type trackers struct {
	mu  sync.Mutex
	cur *trackingServer
	// Servers of other projects whose launches still run. They stop when the last one ends.
	old []*trackingServer
	reg launches // the programs the app started, across projects
}

// TrackingInfo is how code reaches the open project's tracking server.
type TrackingInfo struct {
	URI   string `json:"uri"`
	Token string `json:"token"`
	Store string `json:"store"` // the SQLite file
}

func (t *trackers) get(root string) (*trackingServer, error) {
	p, err := readProject(root)
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.cur != nil && t.cur.root == p.Path {
		return t.cur, nil
	}
	t.stopLocked()
	for i, o := range t.old {
		if o.root == p.Path {
			t.old = append(t.old[:i], t.old[i+1:]...)
			t.cur = o
			return o, nil
		}
	}
	dir := filepath.Join(p.Path, "runs")
	if err := os.MkdirAll(filepath.Join(dir, "artifacts"), 0o755); err != nil {
		return nil, err
	}
	store, err := tracking.Open(filepath.Join(dir, "mlflow.db"))
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		store.Close()
		return nil, err
	}
	ts := &trackingServer{root: p.Path, store: store, url: "http://" + ln.Addr().String(), token: newToken()}
	ts.srv = &http.Server{
		Handler:           &tracking.Server{Store: store, Artifacts: filepath.Join(dir, "artifacts"), Token: ts.token, Launches: t.launchTags()},
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		if err := ts.srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			println("tracking server:", err.Error())
		}
	}()
	t.cur = ts
	return ts, nil
}

func (t *trackers) launchTags() tracking.Launches { return &t.reg }

// stopLocked stops the current server, or keeps it for its running launches.
func (t *trackers) stopLocked() {
	if t.cur == nil {
		return
	}
	if t.reg.busy(t.cur.root) {
		t.old = append(t.old, t.cur)
	} else {
		t.cur.shutdown()
	}
	t.cur = nil
}

func (ts *trackingServer) shutdown() {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ts.srv.Shutdown(ctx)
	ts.store.Close()
}

// release stops kept servers whose launches have all ended.
func (t *trackers) release() {
	t.mu.Lock()
	defer t.mu.Unlock()
	keep := t.old[:0]
	for _, o := range t.old {
		if t.reg.busy(o.root) {
			keep = append(keep, o)
		} else {
			o.shutdown()
		}
	}
	t.old = keep
}

// stop stops the current server: the project closed. Kept servers carry on.
func (t *trackers) stop() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.stopLocked()
}

// stopAll stops every server: the app is quitting.
func (t *trackers) stopAll() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.cur != nil {
		t.cur.shutdown()
		t.cur = nil
	}
	for _, o := range t.old {
		o.shutdown()
	}
	t.old = nil
}

// env is what a program needs to log runs to the project.
func (ts *trackingServer) env() []string {
	return []string{"MLFLOW_TRACKING_URI=" + ts.url, "MLFLOW_TRACKING_TOKEN=" + ts.token}
}

// TrackingInfo starts the project's tracking server if it isn't running, and says how to reach it.
func (a *App) TrackingInfo(root string) (TrackingInfo, error) {
	ts, err := a.tracking.get(root)
	if err != nil {
		return TrackingInfo{}, err
	}
	return TrackingInfo{URI: ts.url, Token: ts.token, Store: filepath.Join(ts.root, "runs", "mlflow.db")}, nil
}

// ---- the Runs view: Go reads the store directly ----

type ExperimentSummary struct {
	tracking.Experiment
	Runs int `json:"runs"`
}

// RunExperiments lists the project's active experiments, with how many runs each has.
func (a *App) RunExperiments(root string) ([]ExperimentSummary, error) {
	ts, err := a.tracking.get(root)
	if err != nil {
		return nil, err
	}
	list, _, err := ts.store.SearchExperiments("", "ACTIVE_ONLY", 1000, []string{"name"}, "")
	if err != nil {
		return nil, err
	}
	counts, err := ts.store.RunCounts()
	if err != nil {
		return nil, err
	}
	out := []ExperimentSummary{}
	for _, e := range list {
		out = append(out, ExperimentSummary{e, counts[e.ExperimentID]})
	}
	return out, nil
}

// SearchRuns runs MLflow's search in the given experiments. Errors in the filter come back
// in MLflow's words, so the view can show them.
func (a *App) SearchRuns(root string, experimentIDs []string, filter string, orderBy []string) ([]tracking.Run, error) {
	ts, err := a.tracking.get(root)
	if err != nil {
		return nil, err
	}
	runs, _, err := ts.store.SearchRuns(experimentIDs, filter, "ACTIVE_ONLY", 5000, orderBy, "")
	if runs == nil {
		runs = []tracking.Run{}
	}
	return runs, err
}

// MetricHistory is every value of one metric in one run, for its chart.
func (a *App) MetricHistory(root, runID, key string) ([]tracking.Metric, error) {
	ts, err := a.tracking.get(root)
	if err != nil {
		return nil, err
	}
	ms, err := ts.store.MetricHistory(runID, key)
	if ms == nil {
		ms = []tracking.Metric{}
	}
	return ms, err
}

type ArtifactEntry struct {
	Path string `json:"path"` // relative to the run's artifact folder
	Dir  bool   `json:"dir"`
	Size int64  `json:"size"`
}

// RunArtifacts lists one folder of a run's artifacts. "" is the top.
func (a *App) RunArtifacts(root, runID, dir string) ([]ArtifactEntry, error) {
	base, err := a.runArtifactDir(root, runID)
	if err != nil || base == "" {
		return []ArtifactEntry{}, err
	}
	full, err := within(base, dir)
	if err != nil {
		return nil, err
	}
	items, err := os.ReadDir(full)
	if errors.Is(err, os.ErrNotExist) {
		return []ArtifactEntry{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []ArtifactEntry{}
	for _, it := range items {
		if strings.HasPrefix(it.Name(), ".upload-") {
			continue
		}
		e := ArtifactEntry{Path: filepath.ToSlash(filepath.Join(dir, it.Name())), Dir: it.IsDir()}
		if info, err := it.Info(); err == nil && !it.IsDir() {
			e.Size = info.Size()
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return out[i].Path < out[j].Path
	})
	return out, nil
}

func (a *App) runArtifactDir(root, runID string) (string, error) {
	ts, err := a.tracking.get(root)
	if err != nil {
		return "", err
	}
	run, err := ts.store.GetRun(runID)
	if err != nil {
		return "", err
	}
	return tracking.ArtifactDir(filepath.Join(ts.root, "runs", "artifacts"), run.Info.ArtifactURI), nil
}

// within joins rel onto base and refuses anything that climbs out.
func within(base, rel string) (string, error) {
	full := filepath.Join(base, filepath.FromSlash(rel))
	back, err := filepath.Rel(base, full)
	if err != nil || back == ".." || strings.HasPrefix(back, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%q is outside the run's artifacts", rel)
	}
	return full, nil
}

// artifactFile is the file behind /run-artifacts/<run id>/<path>, for the webview to show.
// Only the open project's runs.
func (a *App) artifactFile(runID, rel string) (string, bool) {
	a.tracking.mu.Lock()
	cur := a.tracking.cur
	a.tracking.mu.Unlock()
	if cur == nil {
		return "", false
	}
	base, err := a.runArtifactDir(cur.root, runID)
	if err != nil || base == "" {
		return "", false
	}
	full, err := within(base, rel)
	if err != nil {
		return "", false
	}
	if info, err := os.Stat(full); err != nil || info.IsDir() {
		return "", false
	}
	return full, true
}

// RunModels lists the logged models a run made: its outputs, and models naming it as their source.
func (a *App) RunModels(root, runID string) ([]tracking.LoggedModel, error) {
	ts, err := a.tracking.get(root)
	if err != nil {
		return nil, err
	}
	run, err := ts.store.GetRun(runID)
	if err != nil {
		return nil, err
	}
	out := []tracking.LoggedModel{}
	seen := map[string]bool{}
	for _, o := range run.Outputs.ModelOutputs {
		if m, err := ts.store.GetLoggedModel(o.ModelID); err == nil && !seen[m.Info.ModelID] {
			seen[m.Info.ModelID] = true
			out = append(out, *m)
		}
	}
	more, _, err := ts.store.SearchLoggedModels([]string{run.Info.ExperimentID}, "source_run_id = '"+runID+"'", nil, 1000, nil, "")
	if err != nil {
		return nil, err
	}
	for _, m := range more {
		if !seen[m.Info.ModelID] {
			seen[m.Info.ModelID] = true
			out = append(out, m)
		}
	}
	return out, nil
}
