package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"research-companion/tracking"
)

func TestTrackingServerPerProject(t *testing.T) {
	a, root := project(t)
	defer a.tracking.stop()
	info, err := a.TrackingInfo(root)
	if err != nil {
		t.Fatal(err)
	}
	get := func(url, token string) int {
		req, _ := http.NewRequest("GET", url+"/api/2.0/mlflow/experiments/get?experiment_id=0", nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return -1
		}
		res.Body.Close()
		return res.StatusCode
	}
	if c := get(info.URI, info.Token); c != 200 {
		t.Fatalf("with the token: %d", c)
	}
	if c := get(info.URI, ""); c != 401 {
		t.Fatalf("without it: %d", c)
	}
	if _, err := os.Stat(filepath.Join(root, "runs", "mlflow.db")); err != nil {
		t.Fatal("the store is in runs/")
	}
	again, _ := a.TrackingInfo(root)
	if again.URI != info.URI {
		t.Fatal("the same project keeps its server")
	}
	// Another project: the first server stops.
	_, other := project(t)
	if _, err := a.TrackingInfo(other); err != nil {
		t.Fatal(err)
	}
	if c := get(info.URI, info.Token); c != -1 {
		t.Fatalf("the old server still answers: %d", c)
	}
	if _, err := a.TrackingInfo(t.TempDir()); err == nil {
		t.Fatal("a folder that isn't a project is refused")
	}
}

func TestRunsViewMethods(t *testing.T) {
	a, root := project(t)
	defer a.tracking.stop()
	ts, err := a.tracking.get(root)
	if err != nil {
		t.Fatal(err)
	}
	eid, _ := ts.store.CreateExperiment("sims", "", nil)
	r, _ := ts.store.CreateRun(eid, "me", "first", 0, nil)
	ts.store.LogBatch(r.Info.RunID, []tracking.Metric{{Key: "loss", Value: 0.5, Timestamp: 1}, {Key: "loss", Value: 0.2, Timestamp: 2, Step: 1}},
		[]tracking.Param{{Key: "lr", Value: "0.1"}}, nil)
	ts.store.CreateRun(eid, "me", "second", 0, nil)
	dir := filepath.Join(root, "runs", "artifacts", eid, r.Info.RunID, "artifacts", "plots")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "loss.png"), []byte("png"), 0o644)

	exps, _ := a.RunExperiments(root)
	counts := map[string]int{}
	for _, e := range exps {
		counts[e.Name] = e.Runs
	}
	if counts["sims"] != 2 || counts["Default"] != 0 {
		t.Fatalf("counts %v", counts)
	}
	runs, err := a.SearchRuns(root, []string{eid}, "params.lr = '0.1'", nil)
	if err != nil || len(runs) != 1 || runs[0].Info.RunName != "first" {
		t.Fatalf("search: %v %v", runs, err)
	}
	if _, err := a.SearchRuns(root, []string{eid}, "params.lr >", nil); err == nil {
		t.Fatal("a bad filter is an error")
	}
	m, err := ts.store.CreateLoggedModel(eid, "policy", "", r.Info.RunID, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	ts.store.LogOutputs(r.Info.RunID, []tracking.ModelOutput{{ModelID: m.Info.ModelID}})
	if ms, err := a.RunModels(root, r.Info.RunID); err != nil || len(ms) != 1 || ms[0].Info.Name != "policy" {
		t.Fatalf("models: %v %v", ms, err)
	}
	hist, _ := a.MetricHistory(root, r.Info.RunID, "loss")
	if len(hist) != 2 || hist[1].Value != 0.2 {
		t.Fatalf("history %v", hist)
	}
	top, _ := a.RunArtifacts(root, r.Info.RunID, "")
	sub, _ := a.RunArtifacts(root, r.Info.RunID, "plots")
	if len(top) != 1 || !top[0].Dir || len(sub) != 1 || sub[0].Path != "plots/loss.png" || sub[0].Size != 3 {
		t.Fatalf("artifacts %v %v", top, sub)
	}
	if _, err := a.RunArtifacts(root, r.Info.RunID, "../../../.."); err == nil {
		t.Fatal("listing outside the run is refused")
	}

	srv := fileServer{app: a}
	for path, want := range map[string]int{
		"/run-artifacts/" + r.Info.RunID + "/plots/loss.png":            200,
		"/run-artifacts/" + r.Info.RunID + "/../../../../research.toml": 404,
		"/run-artifacts/" + strings.Repeat("0", 32) + "/plots/loss.png": 404,
	} {
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != want {
			t.Errorf("%s: %d, want %d", path, w.Code, want)
		}
		if want == 200 && !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") {
			t.Error("artifacts are served sandboxed")
		}
	}
}
