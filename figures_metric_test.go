package main

import (
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"

	"construct-lab/tracking"
)

func TestMetricPlot(t *testing.T) {
	a, root := project(t)
	defer a.tracking.stop()
	// The Python service draws the PDF. Here a stand-in writes the values it was sent.
	calls := 0
	old := libraryCall
	libraryCall = func(_ *App, method, path, body string) (string, error) {
		calls++
		var req struct {
			Path   string           `json:"path"`
			Series []map[string]any `json:"series"`
		}
		if path != "/paper/plot" || json.Unmarshal([]byte(body), &req) != nil {
			t.Fatalf("call %s %s", path, body)
		}
		b, _ := json.Marshal(req.Series)
		return "{}", os.WriteFile(req.Path, append([]byte("%PDF "), b...), 0o644)
	}
	defer func() { libraryCall = old }()

	ts, err := a.tracking.get(root)
	if err != nil {
		t.Fatal(err)
	}
	eid, _ := ts.store.CreateExperiment("sims", "", nil)
	r1, _ := ts.store.CreateRun(eid, "me", "baseline", 1000, nil)
	log := func(id string, ms ...tracking.Metric) {
		if err := ts.store.LogBatch(id, ms, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	log(r1.Info.RunID, tracking.Metric{Key: "loss", Value: 0.9, Timestamp: 1}, tracking.Metric{Key: "loss", Value: tracking.Float(math.NaN()), Timestamp: 2, Step: 1},
		tracking.Metric{Key: "loss", Value: 0.5, Timestamp: 3, Step: 2})

	if _, err := a.AddMetricPlot(root, r1.Info.RunID, "accuracy"); err == nil {
		t.Error("a metric the run never logged was drawn")
	}
	fig, err := a.AddMetricPlot(root, r1.Info.RunID, "loss")
	if err != nil {
		t.Fatal(err)
	}
	if fig.Path != "paper/figures/baseline-loss.pdf" || fig.State != "ok" || fig.Metric != "loss" || fig.DataSHA == "" {
		t.Fatalf("%+v", fig)
	}
	if !strings.Contains(fig.Snippet, "\\caption{baseline: loss by step.}") || !strings.Contains(fig.Snippet, "metric loss") {
		t.Errorf("snippet:\n%s", fig.Snippet)
	}
	b, _ := os.ReadFile(root + "/paper/figures/baseline-loss.pdf")
	if strings.Contains(string(b), "NaN") || !strings.Contains(string(b), "[0,2]") {
		t.Errorf("plotted %s", b) // NaN left out: steps 0 and 2
	}
	// Asked again: the same file, not drawn again.
	if again, _ := a.AddMetricPlot(root, r1.Info.RunID, "loss"); again.Path != fig.Path || calls != 1 {
		t.Errorf("again: %+v, %d calls", again, calls)
	}

	stateOf := func() SourceStatus {
		ss, _ := a.PaperSources(root)
		for _, s := range ss {
			if s.Path == fig.Path {
				return s
			}
		}
		t.Fatal("not listed")
		return SourceStatus{}
	}
	// More values in the run: changed. Updating draws it again.
	log(r1.Info.RunID, tracking.Metric{Key: "loss", Value: 0.3, Timestamp: 4, Step: 3})
	if s := stateOf(); s.State != "changed" {
		t.Fatalf("after more values: %+v", s)
	}
	if s, err := a.UpdatePaperSource(root, fig.Path, false); err != nil || s.State != "ok" || calls != 2 {
		t.Fatalf("update: %+v %v", s, err)
	}
	// A newer run of the same name with the metric: redone, and updating follows it.
	r2, _ := ts.store.CreateRun(eid, "me", "baseline", 2000, nil)
	log(r2.Info.RunID, tracking.Metric{Key: "loss", Value: 0.1, Timestamp: 5})
	if s := stateOf(); s.State != "redone" || s.Newer != r2.Info.RunID {
		t.Fatalf("after a newer run: %+v", s)
	}
	if s, err := a.UpdatePaperSource(root, fig.Path, false); err != nil || s.RunID != r2.Info.RunID || s.State != "ok" {
		t.Fatalf("follow: %+v %v", s, err)
	}
}
