package main

// Figures drawn by the app from a run's metric history. They're paper sources like copied
// files: recorded in paper/sources.json, with Metric set and Artifact empty. DataSHA is the
// hash of the plotted values, so a change in the run's history shows as "changed".

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"

	"construct-lab/tracking"
)

// metricSeries is a run's history of one metric, as the plot needs it, and its hash.
func (a *App) metricSeries(root, runID, key string) (*tracking.Run, string, []float64, []float64, string, error) {
	ts, err := a.tracking.get(root)
	if err != nil {
		return nil, "", nil, nil, "", err
	}
	run, err := ts.store.GetRun(runID)
	if err != nil {
		return nil, "", nil, nil, "", fmt.Errorf("no run %s", shortID(runID))
	}
	hist, err := ts.store.MetricHistory(runID, key)
	if err != nil {
		return nil, "", nil, nil, "", err
	}
	var xs, ys []float64
	for _, m := range hist {
		v := float64(m.Value)
		if math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		xs, ys = append(xs, float64(m.Step)), append(ys, v)
	}
	if len(xs) == 0 {
		return nil, "", nil, nil, "", fmt.Errorf("run %s has no values for %s", shortID(runID), key)
	}
	b, _ := json.Marshal([2][]float64{xs, ys})
	h := sha256.Sum256(b)
	exp := ""
	if e, err := ts.store.GetExperiment(run.Info.ExperimentID); err == nil {
		exp = e.Name
	}
	return run, exp, xs, ys, hex.EncodeToString(h[:]), nil
}

// drawMetric has the Python service draw the plot to dst and returns the file's hash.
func (a *App) drawMetric(dst, key string, xs, ys []float64) (string, error) {
	body, _ := json.Marshal(map[string]any{
		"path":   dst,
		"series": []map[string]any{{"label": key, "x": xs, "y": ys}},
		"xlabel": "Step",
		"ylabel": key,
	})
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", err
	}
	if _, err := libraryCall(a, "POST", "/paper/plot", string(body)); err != nil {
		return "", fmt.Errorf("couldn't draw the plot: %w", err)
	}
	return fileSHA(dst)
}

// AddMetricPlot draws a run's metric history as a PDF figure in paper/figures/ and records it.
// The same metric from the same run keeps its place.
func (a *App) AddMetricPlot(root, runID, key string) (SourceStatus, error) {
	pr, err := readProject(root)
	if err != nil {
		return SourceStatus{}, err
	}
	root = pr.Path
	run, exp, xs, ys, dataSHA, err := a.metricSeries(root, runID, key)
	if err != nil {
		return SourceStatus{}, err
	}
	ss, err := readSources(root)
	if err != nil {
		return SourceStatus{}, err
	}
	rec := PaperSource{Kind: "figure", RunID: runID, RunName: run.Info.RunName, Experiment: exp, Metric: key}
	at := -1
	for i, s := range ss {
		if s.RunID == runID && s.Metric == key {
			at, rec.Path = i, s.Path
		}
	}
	if at >= 0 {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rec.Path))); err == nil {
			return a.sourceStatus(root, ss[at], nil), nil
		}
	}
	if rec.Path == "" {
		stem := slugify(key)
		if name := slugify(run.Info.RunName); name != "" {
			stem = name + "-" + stem
		}
		rec.Path = freePath(root, ss, "paper/figures/", stem, ".pdf")
	}
	if rec.SHA256, err = a.drawMetric(filepath.Join(root, filepath.FromSlash(rec.Path)), key, xs, ys); err != nil {
		return SourceStatus{}, err
	}
	rec.DataSHA = dataSHA
	rec.Copied = time.Now().UTC().Format(time.RFC3339)
	if at >= 0 {
		ss[at] = rec
	} else {
		ss = append(ss, rec)
	}
	if err := writeSources(root, ss); err != nil {
		return SourceStatus{}, err
	}
	return a.sourceStatus(root, rec, nil), nil
}

// freePath is dir+stem+ext, or with -2, -3 and on, whichever no source records and no file holds.
func freePath(root string, ss []PaperSource, dir, stem, ext string) string {
	if stem == "" {
		stem = "figure"
	}
	taken := map[string]bool{}
	for _, s := range ss {
		taken[s.Path] = true
	}
	for n := 1; ; n++ {
		p := dir + stem + ext
		if n > 1 {
			p = fmt.Sprintf("%s%s-%d%s", dir, stem, n, ext)
		}
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(p))); !taken[p] && errors.Is(err, os.ErrNotExist) {
			return p
		}
	}
}
