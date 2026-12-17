package tracking

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newServer(t *testing.T) (*httptest.Server, *Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "mlflow.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	srv := httptest.NewServer(&Server{Store: st, Artifacts: filepath.Join(dir, "art"), Token: "tok"})
	t.Cleanup(srv.Close)
	return srv, st
}

func call(t *testing.T, srv *httptest.Server, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, srv.URL+path, rd)
	req.Header.Set("Authorization", "Bearer tok")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]any{}
	json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func TestTokenIsRequired(t *testing.T) {
	srv, _ := newServer(t)
	res, _ := http.Get(srv.URL + "/api/2.0/mlflow/experiments/get?experiment_id=0")
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no token: %d, want 401", res.StatusCode)
	}
}

func TestRunLifecycleOverHTTP(t *testing.T) {
	srv, _ := newServer(t)
	code, out := call(t, srv, "POST", "/api/2.0/mlflow/experiments/create", map[string]any{"name": "e"})
	if code != 200 || out["experiment_id"] != "1" {
		t.Fatalf("create experiment: %d %v", code, out)
	}
	code, out = call(t, srv, "POST", "/api/2.0/mlflow/experiments/create", map[string]any{"name": "e"})
	if code != 400 || out["error_code"] != ResourceAlreadyExists {
		t.Fatalf("duplicate: %d %v", code, out)
	}
	// int64 fields arrive as numbers or strings; both work.
	_, out = call(t, srv, "POST", "/api/2.0/mlflow/runs/create", map[string]any{"experiment_id": "1", "start_time": "1700000000000", "run_name": "r"})
	run := out["run"].(map[string]any)["info"].(map[string]any)
	id := run["run_id"].(string)
	if len(id) != 32 || run["status"] != "RUNNING" || run["artifact_uri"] != "mlflow-artifacts:/1/"+id+"/artifacts" {
		t.Fatalf("run: %v", run)
	}
	for _, m := range []map[string]any{
		{"run_id": id, "key": "loss", "value": 0.5, "timestamp": 1, "step": 0},
		{"run_id": id, "key": "loss", "value": 0.25, "timestamp": "2", "step": "1"},
		{"run_id": id, "key": "odd", "value": "NaN", "timestamp": 1, "step": 0},
	} {
		if code, out := call(t, srv, "POST", "/api/2.0/mlflow/runs/log-metric", m); code != 200 {
			t.Fatalf("log-metric %v: %d %v", m, code, out)
		}
	}
	code, out = call(t, srv, "POST", "/api/2.0/mlflow/runs/log-parameter", map[string]any{"run_id": id, "key": "lr", "value": "0.1"})
	code, out = call(t, srv, "POST", "/api/2.0/mlflow/runs/log-parameter", map[string]any{"run_id": id, "key": "lr", "value": "0.2"})
	if code != 400 || out["error_code"] != InvalidParameterValue {
		t.Fatalf("changed param: %d %v", code, out)
	}
	_, out = call(t, srv, "GET", "/api/2.0/mlflow/runs/get?run_id="+id, nil)
	data := out["run"].(map[string]any)["data"].(map[string]any)
	metrics := map[string]any{}
	for _, m := range data["metrics"].([]any) {
		mm := m.(map[string]any)
		metrics[mm["key"].(string)] = mm["value"]
	}
	if metrics["loss"] != 0.25 || metrics["odd"] != "NaN" {
		t.Fatalf("latest metrics: %v", metrics)
	}
	_, out = call(t, srv, "GET", "/api/2.0/mlflow/metrics/get-history?run_id="+id+"&metric_key=loss", nil)
	if n := len(out["metrics"].([]any)); n != 2 {
		t.Fatalf("history has %d values, want 2", n)
	}
	code, out = call(t, srv, "POST", "/api/2.0/mlflow/runs/update", map[string]any{"run_id": id, "status": "FINISHED", "end_time": 5})
	if code != 200 || out["run_info"].(map[string]any)["status"] != "FINISHED" {
		t.Fatalf("update: %d %v", code, out)
	}
	code, out = call(t, srv, "GET", "/api/2.0/mlflow/runs/get?run_id="+strings.Repeat("0", 32), nil)
	if code != 404 || out["error_code"] != ResourceDoesNotExist {
		t.Fatalf("missing run: %d %v", code, out)
	}
	code, _ = call(t, srv, "GET", "/api/2.0/mlflow/nope", nil)
	if code != 404 {
		t.Fatalf("unknown endpoint: %d", code)
	}
}

func TestSearch(t *testing.T) {
	_, st := newServer(t)
	mk := func(name, lr string, loss float64, tags ...Tag) string {
		r, err := st.CreateRun("0", "u", name, 0, tags)
		if err != nil {
			t.Fatal(err)
		}
		ms := []Metric{}
		if !math.IsInf(loss, 0) {
			ms = append(ms, Metric{Key: "loss", Value: Float(loss), Timestamp: 1})
		}
		if err := st.LogBatch(r.Info.RunID, ms, []Param{{Key: "lr", Value: lr}}, nil); err != nil {
			t.Fatal(err)
		}
		return r.Info.RunID
	}
	a := mk("a", "0.01", 0.3, Tag{Key: "game", Value: "trust"})
	mk("b", "0.1", 0.7, Tag{Key: "game", Value: "Ultimatum"})
	c := mk("c", "0.001", math.NaN())
	d := mk("d", "0.5", math.Inf(1)) // no loss at all
	st.UpdateRun(c, "FAILED", nil, "")
	names := func(filter string, order ...string) string {
		runs, _, err := st.SearchRuns([]string{"0"}, filter, "", 0, order, "")
		if err != nil {
			return "error: " + err.Error()
		}
		var out []string
		for _, r := range runs {
			out = append(out, r.Info.RunName)
		}
		return strings.Join(out, ",")
	}
	cases := []struct{ filter, order, want string }{
		{"metrics.loss < 0.5", "", "a"},
		{"metrics.loss != 0.3", "run_name", "b,c"}, // NaN is unequal to everything, as in MLflow; no metric never matches
		{"metrics.loss > -1", "run_name", "a,b"},   // and fails every other comparison
		{"params.lr = '0.1'", "", "b"},
		{`params.lr LIKE "0.0%"`, "attributes.run_name", "a,c"},
		{"tags.game ILIKE 'ULT%'", "", "b"},
		{"tags.`mlflow.runName` = 'd'", "", "d"},
		{"attributes.status = 'FAILED'", "", "c"},
		{"run_name = 'a' AND params.lr = '0.01'", "", "a"},
		{"params.game IS NULL and tags.game IS NOT NULL", "run_name DESC", "b,a"},
		{"attributes.run_id IN ('" + a + "', '" + d + "')", "run_name", "a,d"},
		{"", "metrics.loss ASC", "a,b,c,d"},  // NaN after numbers, missing last
		{"", "metrics.loss DESC", "b,a,c,d"}, // in either direction
		{"", "params.lr DESC", "d,b,a,c"},
		{"params.lr > '1'", "", "error: INVALID_PARAMETER_VALUE: Invalid comparator '>' not one of '[!= = ILIKE IS NOT NULL IS NULL LIKE]'"},
		{"params.lr = '1' or params.lr = '2'", "", "error: INVALID_PARAMETER_VALUE: Invalid filter 'params.lr = '1' or params.lr = '2''. Only the 'AND' operator is supported."},
		{"attributes.nope = 'x'", "", "error: INVALID_PARAMETER_VALUE: Invalid attribute key 'nope' specified. Valid keys are '[artifact_uri end_time run_id run_name start_time status user_id]'"},
	}
	for _, tc := range cases {
		var order []string
		if tc.order != "" {
			order = []string{tc.order}
		}
		if got := names(tc.filter, order...); got != tc.want {
			t.Errorf("filter %q order %q: got %q, want %q", tc.filter, tc.order, got, tc.want)
		}
	}
	// Pages of two, in a stable order, then no token.
	p1, tok, _ := st.SearchRuns([]string{"0"}, "", "", 2, []string{"run_name"}, "")
	p2, tok2, _ := st.SearchRuns([]string{"0"}, "", "", 2, []string{"run_name"}, tok)
	if len(p1) != 2 || tok == "" || len(p2) != 2 || tok2 != "" || p2[0].Info.RunName != "c" {
		t.Fatalf("paging: %d %q %d %q", len(p1), tok, len(p2), tok2)
	}
	if _, _, err := st.SearchRuns([]string{"0"}, "", "", 0, nil, "!!"); err == nil {
		t.Fatal("a bad page token is an error")
	}
}

func TestLikeAndTokens(t *testing.T) {
	for _, c := range []struct {
		s, p string
		fold bool
		want bool
	}{{"abc", "a%", false, true}, {"abc", "A%", false, false}, {"abc", "A%", true, true}, {"abc", "a_c", false, true},
		{"a.c", "a.c", false, true}, {"abc", "a.c", false, false}, {"x(y)", "x(%", false, true}} {
		if like(c.s, c.p, c.fold) != c.want {
			t.Errorf("like(%q, %q, %v) != %v", c.s, c.p, c.fold, c.want)
		}
	}
	toks, err := tokenize("metrics.\"my acc\" >= 1e-3 and tags.`a.b` = 'it''s'")
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, tk := range toks {
		got = append(got, tk.kind+":"+tk.text)
	}
	want := "ident:metrics.my acc,op:>=,number:1e-3,ident:and,ident:tags.a.b,op:=,string:it's"
	if strings.Join(got, ",") != want {
		t.Fatalf("tokens %v", got)
	}
}

func TestArtifacts(t *testing.T) {
	srv, _ := newServer(t)
	put := func(path, body string) int {
		req, _ := http.NewRequest("PUT", srv.URL+artifactPrefix+"/"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer tok")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if put("0/r/artifacts/sub/a.txt", "hello") != 200 {
		t.Fatal("put failed")
	}
	if put("0/r/artifacts/../../../../escape.txt", "x") == 200 {
		t.Fatal("a path out of the artifact folder must be refused")
	}
	_, out := call(t, srv, "GET", artifactPrefix+"?path=0/r/artifacts", nil)
	files := out["files"].([]any)
	if len(files) != 1 || files[0].(map[string]any)["path"] != "sub" || files[0].(map[string]any)["is_dir"] != true {
		t.Fatalf("list: %v", out)
	}
	req, _ := http.NewRequest("GET", srv.URL+artifactPrefix+"/0/r/artifacts/sub/a.txt", nil)
	req.Header.Set("Authorization", "Bearer tok")
	res, _ := http.DefaultClient.Do(req)
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if string(b) != "hello" {
		t.Fatalf("download: %q", b)
	}
	if entries, _ := os.ReadDir(filepath.Dir(srv.Config.Handler.(*Server).Artifacts)); len(entries) == 0 {
		t.Fatal("artifact folder missing")
	}
}

func TestReopenKeepsData(t *testing.T) {
	dir := t.TempDir()
	st, _ := Open(filepath.Join(dir, "m.db"))
	id, _ := st.CreateExperiment("keep", "", nil)
	st.Close()
	st, err := Open(filepath.Join(dir, "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if e, err := st.GetExperimentByName("keep"); err != nil || e.ExperimentID != id {
		t.Fatalf("reopen: %v %v", e, err)
	}
	if e, _ := st.GetExperiment("0"); e.Name != "Default" {
		t.Fatal("the Default experiment exists once")
	}
}

func TestDatasetInputs(t *testing.T) {
	_, st := newServer(t)
	r, _ := st.CreateRun("0", "u", "a", 0, nil)
	b, _ := st.CreateRun("0", "u", "b", 0, nil)
	games := Dataset{Name: "games", Digest: "d1", SourceType: "http", Source: `{"url":"x"}`}
	in := func(d Dataset, ctx string, tags ...Tag) DatasetInput {
		return DatasetInput{Dataset: d, Tags: append([]Tag{{Key: datasetContextTag, Value: ctx}}, tags...)}
	}
	if err := st.LogInputs(r.Info.RunID, []DatasetInput{in(games, "training", Tag{Key: "split", Value: "train"})}); err != nil {
		t.Fatal(err)
	}
	// Again, with other tags: still one input, the first tags stay.
	st.LogInputs(r.Info.RunID, []DatasetInput{in(games, "training", Tag{Key: "split", Value: "other"})})
	st.LogInputs(b.Info.RunID, []DatasetInput{in(games, "eval")})
	got, _ := st.GetRun(r.Info.RunID)
	if n := len(got.Inputs.DatasetInputs); n != 1 {
		t.Fatalf("%d inputs, want 1", n)
	}
	for _, tg := range got.Inputs.DatasetInputs[0].Tags {
		if tg.Key == "split" && tg.Value != "train" {
			t.Fatal("the first tags stay")
		}
	}
	var count int
	st.db.QueryRow(`SELECT COUNT(*) FROM datasets`).Scan(&count)
	if count != 1 {
		t.Fatalf("%d datasets, want one per experiment, name and digest", count)
	}
	names := func(filter string) string {
		runs, _, err := st.SearchRuns([]string{"0"}, filter, "", 0, []string{"run_name"}, "")
		if err != nil {
			return err.Error()
		}
		var out []string
		for _, x := range runs {
			out = append(out, x.Info.RunName)
		}
		return strings.Join(out, ",")
	}
	for f, want := range map[string]string{
		"datasets.context = 'eval'":       "b",
		"datasets.name = 'games'":         "a,b",
		"datasets.digest IN ('d1', 'zz')": "a,b",
		"datasets.context != 'eval'":      "a",
		"datasets.size = '1'":             "INVALID_PARAMETER_VALUE: Invalid dataset key 'size' specified. Valid keys are '[context digest name]'",
	} {
		if got := names(f); got != want {
			t.Errorf("%s: %q, want %q", f, got, want)
		}
	}
	// The run JSON has "inputs": {} when there are none, as MLflow's does.
	empty, _ := st.CreateRun("0", "u", "c", 0, nil)
	j, _ := json.Marshal(empty)
	if !strings.Contains(string(j), `"inputs":{}`) {
		t.Fatalf("json: %s", j)
	}
}

func TestLoggedModelRoutes(t *testing.T) {
	srv, st := newServer(t)
	r, _ := st.CreateRun("0", "u", "a", 0, nil)
	code, out := call(t, srv, "POST", "/api/2.0/mlflow/logged-models", map[string]any{"experiment_id": "0", "name": "m", "source_run_id": r.Info.RunID})
	if code != 200 {
		t.Fatalf("create: %d %v", code, out)
	}
	info := out["model"].(map[string]any)["info"].(map[string]any)
	id := info["model_id"].(string)
	if !strings.HasPrefix(id, "m-") || info["artifact_uri"] != "mlflow-artifacts:/0/models/"+id+"/artifacts" || info["status"] != "LOGGED_MODEL_PENDING" {
		t.Fatalf("model: %v", info)
	}
	// Files under the model's artifact folder list through the model route.
	dir := filepath.Join(srv.Config.Handler.(*Server).Artifacts, "0", "models", id, "artifacts")
	os.MkdirAll(filepath.Join(dir, "sub"), 0o755)
	os.WriteFile(filepath.Join(dir, "MLmodel"), []byte("flavors: {}\n"), 0o644)
	_, out = call(t, srv, "GET", "/api/2.0/mlflow/logged-models/"+id+"/artifacts/directories", nil)
	files := out["files"].([]any)
	if len(files) != 2 || out["root_uri"] != info["artifact_uri"] {
		t.Fatalf("list: %v", out)
	}
	_, out = call(t, srv, "GET", "/api/2.0/mlflow/logged-models/"+id+"/artifacts/directories?artifact_directory_path=../../..", nil)
	if out["error_code"] == nil {
		t.Fatalf("listing outside the artifacts is refused: %v", out)
	}
	if code, _ := call(t, srv, "PATCH", "/api/2.0/mlflow/logged-models/"+id, map[string]any{"status": "LOGGED_MODEL_READY"}); code != 200 {
		t.Fatalf("finalize: %d", code)
	}
	if code, out := call(t, srv, "PATCH", "/api/2.0/mlflow/logged-models/"+id, map[string]any{"status": "DONE"}); code != 400 {
		t.Fatalf("bad status: %d %v", code, out)
	}
	if code, _ := call(t, srv, "PUT", "/api/2.0/mlflow/logged-models/"+id, nil); code != 404 {
		t.Fatalf("a wrong method is not found: %d", code)
	}
	// Metrics logged with model_id land on the model too.
	st.LogBatch(r.Info.RunID, []Metric{{Key: "acc", Value: 0.5, Timestamp: 1, ModelID: id}}, nil, nil)
	m, _ := st.GetLoggedModel(id)
	if len(m.Data.Metrics) != 1 || m.Data.Metrics[0].RunID != r.Info.RunID {
		t.Fatalf("model metrics: %+v", m.Data.Metrics)
	}
}
