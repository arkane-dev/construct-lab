package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunAnalysis(t *testing.T) {
	var sent map[string]any
	old := dataCall
	dataCall = func(a *App, path string, body any, out any) error {
		switch v := out.(type) {
		case *map[string]any:
			sent = body.(map[string]any)
			*v = map[string]any{
				"text":     "trust in a and b: t(17.78) = −1.86, p = .079.",
				"markdown": "| t |\n|---|\n| −1.86 |",
				"latex":    `\begin{tabular}{r}`,
				"metrics":  map[string]any{"t": -1.86, "p": 0.079, "cohen_d": -0.83, "coef.attention passed (yes)": 1.5},
				"key":      map[string]any{"effect": "Cohen's d", "effect_value": -0.83, "ci": []any{-1.74, 0.1}},
				"spec":     map[string]any{"test": "ttest_ind", "outcome": "trust", "predictors": []any{"condition"}},
			}
		case *struct {
			Variables []Variable `json:"variables"`
		}:
			v.Variables = []Variable{{Name: "trust", Type: "numeric", Level: "scale"}}
		}
		return nil
	}
	defer func() { dataCall = old }()

	a, root := project(t)
	defer a.tracking.stop()
	os.MkdirAll(filepath.Join(root, "data"), 0o755)
	os.WriteFile(filepath.Join(root, "data", "s.csv"), []byte("trust,condition\n1,a\n"), 0o644)
	if _, err := a.NewDataset(root, "s", DataSource{Kind: "file", Path: "data/s.csv"}); err != nil {
		t.Fatal(err)
	}
	plan := readyPlan()
	plan.Study.DataStatus, plan.Study.DataNote = "seen", "A pilot file is in data/."
	plan.Hypotheses[0].Dataset = "s"
	a.SavePlan(root, plan)
	if _, err := a.LockPlan(root, "", false); err != nil {
		t.Fatal(err)
	}

	if _, err := a.RunAnalysis(root, "s", AnalysisSpec{Test: "magic"}); err == nil {
		t.Error("ran an unknown test")
	}
	run, err := a.RunAnalysis(root, "s", AnalysisSpec{Test: "ttest_ind", Outcome: "trust", Predictors: []string{"condition"}})
	if err != nil {
		t.Fatal(err)
	}
	spec := sent["spec"].(AnalysisSpec)
	if spec.Sided != "two-sided" || spec.Alpha != 0.05 || spec.Framework != "frequentist" || !strings.HasSuffix(sent["path"].(string), "s.csv") {
		t.Errorf("sent %+v", sent)
	}
	r := run.Record
	if r.Test != "ttest_ind" || r.TestName != "Independent t-test (Welch)" || r.Dataset != "s" || r.P == nil || *r.P != 0.079 ||
		r.Effect != "Cohen's d" || r.EffectValue == nil || *r.EffectValue != -0.83 || r.Plan != "prereg-v1" || r.PlanChanged || r.Commit == "" || !strings.Contains(r.Text, "t(17.78)") {
		t.Errorf("record %+v", r)
	}
	if !strings.HasPrefix(r.Script, "analysis/scripts/") {
		t.Errorf("script %q", r.Script)
	}
	py, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(r.Script)))
	if err != nil || !strings.Contains(string(py), "tests.run(df, SPEC)") || !strings.Contains(string(py), `"data/s.csv"`) {
		t.Errorf("script: %v\n%s", err, py)
	}
	dir, _ := a.runArtifactDir(root, r.RunID)
	for _, f := range []string{"result.json", "tables.md", "tables.tex", "analysis.py", "dataset.toml"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("artifact %s: %v", f, err)
		}
	}
	got, err := a.ReadAnalysis(root, r.RunID)
	if err != nil || got.Spec.Test != "ttest_ind" || got.Result["text"] == nil {
		t.Errorf("read: %+v %v", got, err)
	}
	ts, _ := a.tracking.get(root)
	full, _ := ts.store.GetRun(r.RunID)
	keys := map[string]bool{}
	for _, m := range full.Data.Metrics {
		keys[m.Key] = true
	}
	for _, k := range []string{"t", "p", "effect_size", "effect_ci_low", "coef.attention passed _yes_"} {
		if !keys[k] {
			t.Errorf("no metric %q in %v", k, keys)
		}
	}
	tags := map[string]string{}
	for _, x := range full.Data.Tags {
		tags[x.Key] = x.Value
	}
	if len(tags["rc.data_sha256"]) != 64 || len(tags["rc.recipe_sha256"]) != 64 || full.Info.Status != "FINISHED" {
		t.Errorf("tags %v, status %s", tags, full.Info.Status)
	}

	// Editing the plan after the lock marks later analyses.
	plan.Hypotheses[0].SESOI = 0.2
	a.SavePlan(root, plan)
	run2, _ := a.RunAnalysis(root, "s", AnalysisSpec{Test: "ttest_ind", Outcome: "trust", Predictors: []string{"condition"}})
	if !run2.Record.PlanChanged {
		t.Error("plan changed since the lock, but the record doesn't say so")
	}
	list, err := a.Analyses(root)
	if err != nil || len(list) != 2 || list[0].RunID != run2.Record.RunID {
		t.Errorf("list: %+v %v", list, err)
	}
}
