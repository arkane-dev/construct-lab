package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"construct-lab/tracking"
)

// fakeData stands in for the Python service's /data routes and keeps the last request.
func fakeData(t *testing.T) *map[string]any {
	var last map[string]any
	old := dataCall
	dataCall = func(a *App, path string, body any, out any) error {
		last = body.(map[string]any)
		last["route"] = path
		switch v := out.(type) {
		case *struct {
			Variables []Variable `json:"variables"`
		}:
			v.Variables = []Variable{{Name: "q1", Type: "numeric", Level: "ordinal", Guessed: true}}
		case *struct {
			Sheets []string `json:"sheets"`
		}:
			v.Sheets = []string{"first"}
		case *DataView:
			v.Total = 3
		}
		return nil
	}
	t.Cleanup(func() { dataCall = old })
	return &last
}

func TestDatasets(t *testing.T) {
	last := fakeData(t)
	a, root := project(t)
	os.MkdirAll(filepath.Join(root, "data", "raw"), 0o755)
	os.WriteFile(filepath.Join(root, "data", "raw", "Survey 2026.csv"), []byte("q1\n1\n"), 0o644)
	os.WriteFile(filepath.Join(root, "data", "notes.docx"), []byte("x"), 0o644)
	os.MkdirAll(filepath.Join(root, "data", ".dvc"), 0o755)
	os.WriteFile(filepath.Join(root, "data", ".dvc", "cache.csv"), []byte("x"), 0o644)

	files, err := a.DataFiles(root)
	if err != nil || len(files) != 1 || files[0].Path != "data/raw/Survey 2026.csv" {
		t.Fatalf("data files: %v %v", files, err)
	}
	src := DataSource{Kind: "file", Path: "data/raw/Survey 2026.csv"}
	d, err := a.NewDataset(root, "", src)
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "survey-2026" || len(d.Variables) != 1 || !strings.HasSuffix((*last)["path"].(string), filepath.Join("data", "raw", "Survey 2026.csv")) {
		t.Errorf("new dataset: %+v, request %v", d, *last)
	}
	if d2, _ := a.NewDataset(root, "", src); d2.Name != "survey-2026-2" {
		t.Errorf("a second dataset from the same file is %q", d2.Name)
	}

	// Steps and labels round-trip through the TOML.
	d.Variables[0].Values = map[string]string{"1": "Disagree", "5": "Agree"}
	d.Variables[0].Missing = []string{"-99", "-999..-900"}
	d.Steps = []DataStep{
		{Kind: "recode", Source: "q1", Target: "q1r", Rules: [][]string{{"1..2", "1"}, {"missing", "0"}}, Otherwise: "copy"},
		{Kind: "filter", Expr: "q1 > 0", Reason: "failed the attention check", Off: true},
	}
	if err := a.SaveDataset(root, d); err != nil {
		t.Fatal(err)
	}
	got, err := a.ReadDataset(root, "survey-2026")
	if err != nil || got.Steps[0].Rules[1][0] != "missing" || !got.Steps[1].Off || got.Variables[0].Values["5"] != "Agree" || got.Variables[0].Missing[1] != "-999..-900" {
		t.Errorf("round trip: %+v %v", got, err)
	}
	text, _ := os.ReadFile(filepath.Join(root, "analysis", "datasets", "survey-2026.toml"))
	if !strings.Contains(string(text), `reason = "failed the attention check"`) {
		t.Errorf("the recipe doesn't read well:\n%s", text)
	}

	list, _ := a.Datasets(root)
	if len(list) != 2 || list[0].Steps != 2 || list[0].Source != "data/raw/Survey 2026.csv" || list[0].Error != "" {
		t.Errorf("list: %+v", list)
	}
	v, err := a.ViewDataset(root, got, 10, 50, false, DataViewOpts{})
	if err != nil || v.Total != 3 || (*last)["offset"] != 10 || (*last)["route"] != "/data/view" {
		t.Errorf("view: %+v %v %v", v, err, *last)
	}

	// Sources outside data/ are refused, and bad names.
	for _, p := range []string{"code/x.csv", "data/../secret.csv", "/etc/passwd", "data/../../x.csv"} {
		if _, err := a.NewDataset(root, "x", DataSource{Kind: "file", Path: p}); err == nil {
			t.Errorf("accepted %s", p)
		}
	}
	if err := a.SaveDataset(root, Dataset{Name: "../up", Source: src}); err == nil {
		t.Error("accepted a name with a path in it")
	}

	// A gone file shows in the list.
	os.Remove(filepath.Join(root, "data", "raw", "Survey 2026.csv"))
	list, _ = a.Datasets(root)
	if !strings.Contains(list[0].Error, "gone") {
		t.Errorf("gone file: %+v", list[0])
	}
	os.WriteFile(filepath.Join(root, "analysis", "datasets", "broken.toml"), []byte("steps = ["), 0o644)
	list, _ = a.Datasets(root)
	if list[0].Name != "broken" || !strings.Contains(list[0].Error, "parse") {
		t.Errorf("broken file: %+v", list[0])
	}
	if err := a.DeleteDataset(root, "survey-2026-2"); err != nil {
		t.Error(err)
	}
}

func TestRunsAsADataset(t *testing.T) {
	last := fakeData(t)
	a, root := project(t)
	defer a.tracking.stop()
	ts, err := a.tracking.get(root)
	if err != nil {
		t.Fatal(err)
	}
	eid, _ := ts.store.CreateExperiment("sims", "", nil)
	r, _ := ts.store.CreateRun(eid, "me", "first", 1000, nil)
	ts.store.LogBatch(r.Info.RunID, []tracking.Metric{{Key: "loss", Value: 0.5, Timestamp: 1}, {Key: "loss", Value: 0.2, Timestamp: 2, Step: 1}},
		[]tracking.Param{{Key: "lr", Value: "0.1"}, {Key: "opt", Value: "adam"}}, nil)
	ts.store.CreateRun(eid, "me", "second", 2000, nil)

	if _, err := a.NewDataset(root, "", DataSource{Kind: "runs"}); err != nil {
		t.Fatal(err)
	}
	tab := (*last)["table"].(dataTable)
	if strings.Join(tab.Columns, ",") != "run_id,run_name,experiment,status,start_time,params.lr,params.opt,metrics.loss" {
		t.Errorf("columns: %v", tab.Columns)
	}
	if len(tab.Rows) != 2 || tab.Rows[0][1] != "first" || tab.Rows[0][2] != "sims" || tab.Rows[0][5] != 0.1 || tab.Rows[0][6] != "adam" || tab.Rows[0][7] != 0.2 || tab.Rows[1][7] != nil {
		t.Errorf("rows: %v", tab.Rows)
	}
}

func TestEveryTestHasRoles(t *testing.T) {
	for _, ti := range testCatalog {
		if len(ti.Roles) == 0 {
			t.Errorf("%s has no roles", ti.ID)
		}
	}
	if len(testRoles) != len(testCatalog) {
		t.Errorf("roles for %d tests, catalog has %d", len(testRoles), len(testCatalog))
	}
}

func TestMergeRenameAndLocks(t *testing.T) {
	last := fakeData(t)
	a, root := project(t)
	os.MkdirAll(filepath.Join(root, "data"), 0o755)
	os.WriteFile(filepath.Join(root, "data", "people.csv"), []byte("id\n1\n"), 0o644)
	os.WriteFile(filepath.Join(root, "data", "visits.csv"), []byte("id\n1\n"), 0o644)
	people, _ := a.NewDataset(root, "people", DataSource{Kind: "file", Path: "data/people.csv"})
	visits, _ := a.NewDataset(root, "visits", DataSource{Kind: "file", Path: "data/visits.csv"})
	visits.Steps = []DataStep{{Kind: "filter", Expr: "id > 0"}}
	if err := a.SaveDataset(root, visits); err != nil {
		t.Fatal(err)
	}
	people.Steps = []DataStep{{Kind: "merge", Dataset: "visits", On: []string{"id"}, How: "left"}}
	if err := a.SaveDataset(root, people); err != nil {
		t.Fatal(err)
	}
	// The view sends the merged dataset's recipe along, and the view options.
	if _, err := a.ViewDataset(root, people, 0, 10, false, DataViewOpts{Sort: "id", Search: "x"}); err != nil {
		t.Fatal(err)
	}
	steps := (*last)["steps"].([]DataStep)
	if w := steps[0].With; w == nil || !strings.HasSuffix(w["path"].(string), "visits.csv") || len(w["steps"].([]DataStep)) != 1 || (*last)["sort"] != "id" {
		t.Fatalf("request: %+v", *last)
	}
	b, _ := os.ReadFile(filepath.Join(root, "analysis", "datasets", "people.toml"))
	if strings.Contains(string(b), "with") {
		t.Error("the resolved recipe was saved")
	}
	// A loop is refused.
	visits.Steps = append(visits.Steps, DataStep{Kind: "merge", Dataset: "people", On: []string{"id"}})
	a.SaveDataset(root, visits)
	if _, err := a.ViewDataset(root, people, 0, 10, false, DataViewOpts{}); err == nil || !strings.Contains(err.Error(), "leads back") {
		t.Fatalf("loop: %v", err)
	}
	visits.Steps = visits.Steps[:1]
	a.SaveDataset(root, visits)

	// Renaming updates merges and the plan.
	st, _ := a.PlanState(root)
	st.Plan.Hypotheses = []Hypothesis{{ID: "H1", Dataset: "visits"}}
	if _, err := a.SavePlan(root, st.Plan); err != nil {
		t.Fatal(err)
	}
	if err := a.RenameDataset(root, "visits", "people"); err == nil {
		t.Error("renamed onto an existing dataset")
	}
	if err := a.RenameDataset(root, "visits", "clinic-visits"); err != nil {
		t.Fatal(err)
	}
	p, _ := readDataset(root, "people")
	st, _ = a.PlanState(root)
	if p.Steps[0].Dataset != "clinic-visits" || st.Plan.Hypotheses[0].Dataset != "clinic-visits" {
		t.Fatalf("after rename: %+v %+v", p.Steps, st.Plan.Hypotheses)
	}
	if m := mergedRecipes(root, "people"); len(m) != 1 || m["clinic-visits"] == "" {
		t.Fatalf("merged: %v", m)
	}

	// Locked recipes: a merged dataset that changes is a deviation, and a locked dataset keeps its name.
	b, _ = os.ReadFile(filepath.Join(root, "analysis", "datasets", "clinic-visits.toml"))
	l := Lock{Tag: "prereg-v1", Recipes: []DataFile{{Path: "analysis/datasets/clinic-visits.toml", Hash: sha(b)}}}
	if d := mergedDiffs(root, "people", l); len(d) != 0 {
		t.Fatalf("unchanged: %v", d)
	}
	cv, _ := readDataset(root, "clinic-visits")
	cv.Steps[0].Expr = "id > 1"
	a.SaveDataset(root, cv)
	if d := mergedDiffs(root, "people", l); len(d) != 1 || !strings.Contains(d[0], "merged into people, changed") {
		t.Fatalf("changed: %v", d)
	}
	lockFile := filepath.Join(root, "analysis", "locks", "v1.json")
	os.MkdirAll(filepath.Dir(lockFile), 0o755)
	os.WriteFile(lockFile, []byte(`{"version":1,"time":"2026-12-20T00:00:00Z","hash":"x","author":"me","dataSeen":"none","data":[],"recipes":[{"path":"analysis/datasets/clinic-visits.toml","hash":"y"}]}`), 0o644)
	if err := a.RenameDataset(root, "clinic-visits", "cv"); err == nil || !strings.Contains(err.Error(), "prereg-v1") {
		t.Fatalf("renamed a locked dataset: %v", err)
	}
}
