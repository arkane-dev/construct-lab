package main

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAdjust(t *testing.T) {
	ps := []float64{0.01, 0.04, 0.03, 0.005}
	// R: p.adjust(c(.01,.04,.03,.005), "holm") etc.
	want := map[string][]float64{
		"holm":       {0.03, 0.06, 0.06, 0.02},
		"bonferroni": {0.04, 0.16, 0.12, 0.02},
		"fdr_bh":     {0.02, 0.04, 0.04, 0.02},
		"none":       ps,
	}
	for m, w := range want {
		got := adjust(m, ps)
		for i := range w {
			if math.Abs(got[i]-w[i]) > 1e-12 {
				t.Errorf("%s: got %v, want %v", m, got, w)
				break
			}
		}
	}
}

func TestReport(t *testing.T) {
	groups := map[string]any{"explained": 139.0, "none": 140.0}
	old := dataCall
	dataCall = func(a *App, path string, body any, out any) error {
		if v, ok := out.(*map[string]any); ok {
			*v = map[string]any{
				"text": "trust in explained and none: t(277) = 2.10, p = .018.", "markdown": "| t |\n|---|\n| 2.10 |", "latex": "",
				"metrics": map[string]any{"t": 2.1, "p": 0.018}, "key": map[string]any{"effect": "Cohen's d", "effect_value": 0.25},
				"n": 279.0, "group_n": groups,
			}
		}
		return nil
	}
	defer func() { dataCall = old }()

	a, root := project(t)
	defer a.tracking.stop()
	os.MkdirAll(filepath.Join(root, "data"), 0o755)
	os.WriteFile(filepath.Join(root, "data", "s.csv"), []byte("trust,condition\n1,a\n"), 0o644)
	ds, err := a.NewDataset(root, "s", DataSource{Kind: "file", Path: "data/s.csv"})
	if err != nil {
		t.Fatal(err)
	}
	plan := readyPlan()
	plan.Study.DataStatus, plan.Study.DataNote = "unseen", "Collected, not opened."
	plan.Hypotheses[0].Dataset = "s"
	h2 := newHypothesis("H2")
	h2.Statement, h2.Outcome, h2.Test, h2.SESOI = "Age relates to trust.", "trust", "pearson", 0.1
	h2.Predictors, h2.Dataset = []string{"age"}, "s"
	plan.Hypotheses = append(plan.Hypotheses, h2)
	if _, err := a.SavePlan(root, plan); err != nil {
		t.Fatal(err)
	}
	st, err := a.LockPlan(root, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if l := st.Locks[0]; len(l.Recipes) != 1 || l.Recipes[0].Path != "analysis/datasets/s.toml" || len(l.Recipes[0].Hash) != 64 {
		t.Fatalf("lock recipes: %+v", l.Recipes)
	}

	h1 := AnalysisSpec{Test: "ttest_ind", Outcome: "trust", Predictors: []string{"condition"}, Sided: "greater",
		Options: map[string]any{"levels": []any{"explained", "none"}}}
	run := func(s AnalysisSpec) AnalysisRecord {
		t.Helper()
		r, err := a.RunAnalysis(root, "s", s)
		if err != nil {
			t.Fatal(err)
		}
		return r.Record
	}

	// Too few per group: an interim look.
	groups = map[string]any{"explained": 60.0, "none": 61.0}
	look := run(h1)
	if look.Status != "interim" || look.Hypothesis != "H1" || !strings.Contains(strings.Join(look.Notes, " "), "139 participants per group") {
		t.Errorf("interim: %+v", look)
	}
	// The full sample, exactly as planned: confirmatory.
	groups = map[string]any{"explained": 139.0, "none": 140.0}
	conf := run(h1)
	if conf.Status != "confirmatory" || conf.Hypothesis != "H1" {
		t.Errorf("confirmatory: %+v", conf)
	}
	// A different alpha: exploratory, against H1.
	other := h1
	other.Alpha = 0.01
	ex := run(other)
	if ex.Status != "exploratory" || ex.Hypothesis != "H1" || !strings.Contains(strings.Join(ex.Notes, " "), "Alpha is 0.01. The plan says 0.05.") {
		t.Errorf("exploratory: %+v", ex)
	}
	// The dataset's steps change after the lock: no longer confirmatory.
	ds.Steps = []DataStep{{Kind: "filter", Expr: "trust > 1", Reason: "after the lock"}}
	if err := a.SaveDataset(root, ds); err != nil {
		t.Fatal(err)
	}
	late := run(h1)
	if late.Status != "exploratory" || !strings.Contains(strings.Join(late.Notes, " "), "steps of dataset s changed after prereg-v1") {
		t.Errorf("after the recipe changed: %+v", late)
	}
	if _, err := a.DropAnalysis(root, ex.RunID, "Wrong alpha, a slip."); err != nil {
		t.Fatal(err)
	}

	rep, err := a.AnalysisReport(root)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Plan != "prereg-v1" || len(rep.Ledger) != 4 || rep.Counts["confirmatory"] != 1 || rep.Counts["interim"] != 1 || rep.Counts["exploratory"] != 1 || rep.Counts["dropped"] != 1 {
		t.Errorf("report counts %v, plan %q, %d in ledger", rep.Counts, rep.Plan, len(rep.Ledger))
	}
	hy := rep.Hypotheses
	if len(hy) != 2 || hy[0].Run == nil || hy[0].Run.RunID != conf.RunID || hy[0].Looks != 1 || hy[0].PAdjusted == nil ||
		math.Abs(*hy[0].PAdjusted-0.036) > 1e-12 || hy[0].Verdict != "significant" || hy[1].Run != nil || hy[1].Verdict != "no result yet" {
		t.Errorf("hypotheses: %+v", hy)
	}
	found := false
	for _, d := range rep.Deviations {
		if d.Where == "Dataset s" {
			found = true
		}
	}
	if !found {
		t.Errorf("deviations lack the changed recipe: %+v", rep.Deviations)
	}

	path, err := a.WriteResultsDraft(root)
	if err != nil {
		t.Fatal(err)
	}
	md, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
	for _, want := range []string{"### H1", "corrected p = .036; significant).", "### H2", "No confirmatory result yet", "| Dataset s |", "**Exploratory.**", "Analyses run in all: 4. Of these, 1 confirmatory, 1 interim look, 1 exploratory and 1 set aside"} {
		if !strings.Contains(string(md), want) {
			t.Errorf("draft lacks %q:\n%s", want, md)
		}
	}
	if strings.Contains(string(md), "Wrong alpha") {
		t.Error("a dropped analysis is in the exploratory list")
	}
	texPath, err := a.WriteResultsLatex(root)
	if err != nil || texPath != "paper/results.tex" {
		t.Fatal(texPath, err)
	}
	tex, _ := os.ReadFile(filepath.Join(root, "paper", "results.tex"))
	for _, want := range []string{"\\section{Results}", "\\subsubsection{H1}", "corrected p = .036; significant).", "\\begin{tabular}", "Dataset s &", "\\textbf{Exploratory.}", "\\texttt{"} {
		if !strings.Contains(string(tex), want) {
			t.Errorf("LaTeX draft lacks %q:\n%s", want, tex)
		}
	}
	if strings.Contains(string(tex), "**") || strings.Contains(string(tex), "](") {
		t.Errorf("Markdown in the LaTeX draft:\n%s", tex)
	}
	if exe := testTectonic(t); exe != "" {
		os.WriteFile(filepath.Join(root, "paper", "main.tex"), []byte("\\documentclass{article}\n\\begin{document}\n\\input{results}\n\\end{document}\n"), 0o644)
		res, err := buildPaper(exe, root, "paper/main.tex", func(string, int) {})
		if err != nil || !res.OK || hasLevel(res.Problems, "error") {
			t.Errorf("the LaTeX draft doesn't build: %v %+v\n%s", err, res.Problems, res.Output)
		}
	}
	// Restoring a dropped analysis.
	if r, err := a.DropAnalysis(root, ex.RunID, ""); err != nil || r.Dropped != "" {
		t.Errorf("restore: %+v %v", r, err)
	}
}

func TestCanonOptions(t *testing.T) {
	cases := []struct {
		test string
		a, b map[string]any
		same bool
	}{
		{"anova_oneway", map[string]any{"posthoc": "games-howell"}, nil, true},
		{"binom", map[string]any{"p0": 0.5}, map[string]any{"p0": "0.5"}, true},
		{"ttest_ind", map[string]any{"levels": []any{"a", "b"}}, map[string]any{"levels": []string{"a", "b"}}, true},
		{"ttest_ind", map[string]any{"levels": []any{"a", "b"}}, map[string]any{"levels": []any{"b", "a"}}, false},
		{"binom", map[string]any{"p0": 0.3}, nil, false},
	}
	for _, c := range cases {
		if got := canonOptions(c.test, c.a) == canonOptions(c.test, c.b); got != c.same {
			t.Errorf("%s %v vs %v: same = %v", c.test, c.a, c.b, got)
		}
	}
}

func TestInterimOnly(t *testing.T) {
	rep := Report{Plan: "prereg-v1", Counts: map[string]int{"all": 1, "interim": 1}, Hypotheses: []HypothesisResult{{
		ID: "H1", Framework: "frequentist", Verdict: "interim look only",
		Look: &AnalysisRecord{RunID: "abcdef123456", Text: "t(100) = 1.2, p = .23."},
	}}}
	md := (&App{}).resultsMarkdown(t.TempDir(), rep)
	for _, want := range []string{"Interim look only. The planned sample isn't reached yet", "t(100) = 1.2"} {
		if !strings.Contains(md, want) {
			t.Errorf("draft lacks %q:\n%s", want, md)
		}
	}
}

func TestFallbackNote(t *testing.T) {
	res := map[string]any{"assumptions": []any{
		map[string]any{"name": "Normality of A", "ok": false},
		map[string]any{"name": "Equal variances", "ok": true},
		map[string]any{"name": "Outliers", "ok": nil},
		map[string]any{"name": "Normality of B", "ok": false},
	}}
	if n := fallbackNote("Use the Mann-Whitney U test instead.", "prereg-v1", res); n != "Not met: Normality of A and Normality of B. prereg-v1 says: Use the Mann-Whitney U test instead." {
		t.Errorf("with a fallback: %q", n)
	}
	if n := fallbackNote(" ", "prereg-v1", res); !strings.Contains(n, "doesn't say what happens") {
		t.Errorf("without one: %q", n)
	}
	if n := fallbackNote("x", "prereg-v1", map[string]any{"assumptions": []any{map[string]any{"name": "a", "ok": true}}}); n != "" {
		t.Errorf("all met: %q", n)
	}
}

func TestSayWhy(t *testing.T) {
	a, root := project(t)
	d := Deviation{Where: "H1", What: "The dataset is s. The plan says t."}
	if err := a.SayWhy(root, d, "The pilot file was renamed."); err != nil {
		t.Fatal(err)
	}
	if err := a.SayWhy(root, Deviation{Where: "H2", What: "x"}, "Other."); err != nil {
		t.Fatal(err)
	}
	r := readReasons(root)
	if r[deviationKey(d)] != "The pilot file was renamed." || len(r) != 2 {
		t.Fatalf("reasons: %v", r)
	}
	a.SayWhy(root, d, "Changed.")
	a.SayWhy(root, Deviation{Where: "H2", What: "x"}, " ")
	if r = readReasons(root); r[deviationKey(d)] != "Changed." || len(r) != 1 {
		t.Fatalf("after edit and removal: %v", r)
	}
}
