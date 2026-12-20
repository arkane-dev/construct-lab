package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	git "github.com/go-git/go-git/v5"

	"construct-lab/tracking"
)

// Analyses: each statistical test run from the Tests tab is recorded as an MLflow run in the
// project's "analysis" experiment, so every number can be traced and rerun.
//
//   params     the spec: test, dataset, variables, sidedness, alpha, framework, prior, options
//   metrics    the statistics: the test's own (t, p, cohen_d, bf10, ...) and the common p,
//              effect_size, effect_ci_low and effect_ci_high
//   tags       rc.plan (the newest plan lock when it ran) and rc.plan_changed, the SHA-256 of
//              the data file and of the dataset recipe, and the git commit
//   artifacts  result.json, tables.md, tables.tex, dataset.toml and analysis.py
//
// The script is also written to analysis/scripts/, like SPSS syntax. It runs the same recipe
// and test with the app's Python service environment.
//
// Runs are never deleted from here: the Report's ledger lists every analysis, including ones
// later set aside, so the number of tests tried is on record.

const analysisExperiment = "analysis"

// AnalysisSpec is one test with its variables, as the Tests tab and the plan's hypotheses write it.
type AnalysisSpec struct {
	Test       string         `json:"test" toml:"test"`
	Outcome    string         `json:"outcome" toml:"outcome"`
	Predictors []string       `json:"predictors" toml:"predictors"`
	Covariates []string       `json:"covariates" toml:"covariates,omitempty"`
	Subject    string         `json:"subject" toml:"subject,omitempty"`
	Sided      string         `json:"sided" toml:"sided"`
	Alpha      float64        `json:"alpha" toml:"alpha"`
	Framework  string         `json:"framework" toml:"framework"`
	PriorScale float64        `json:"prior_scale" toml:"prior_scale"`
	Options    map[string]any `json:"options" toml:"options,omitempty"`
}

// AnalysisRecord is one analysis in the list.
type AnalysisRecord struct {
	RunID       string   `json:"runId"`
	Name        string   `json:"name"`
	Test        string   `json:"test"`
	TestName    string   `json:"testName"`
	Dataset     string   `json:"dataset"`
	Outcome     string   `json:"outcome"`
	Predictors  []string `json:"predictors"`
	Time        string   `json:"time"` // RFC 3339, UTC
	P           *float64 `json:"p"`
	Effect      string   `json:"effect"`
	EffectValue *float64 `json:"effectValue"`
	BF10        *float64 `json:"bf10"`
	Text        string   `json:"text"`
	Plan        string   `json:"plan"`        // the newest lock tag when it ran, "" if none
	PlanChanged bool     `json:"planChanged"` // the plan had been edited since that lock
	Commit      string   `json:"commit"`
	Script      string   `json:"script"` // relative to the project
	// How it stands against the locked plan when it ran: confirmatory, interim or exploratory.
	Status     string   `json:"status"`
	Hypothesis string   `json:"hypothesis"` // the hypothesis it matches, or the closest one
	Notes      []string `json:"notes"`
	N          *float64 `json:"n"`
	Dropped    string   `json:"dropped"` // the reason it was set aside, "" if it wasn't
	Deleted    bool     `json:"deleted"` // deleted from MLflow outside the app
}

// AnalysisRun is a record with its full result (tables, checks, Bayes, text), as the service gave it.
type AnalysisRun struct {
	Record AnalysisRecord `json:"record"`
	Spec   AnalysisSpec   `json:"spec"`
	Result map[string]any `json:"result"`
}

// RunAnalysis runs a test on a saved dataset and records it.
func (a *App) RunAnalysis(root, dataset string, spec AnalysisSpec) (AnalysisRun, error) {
	pr, err := readProject(root)
	if err != nil {
		return AnalysisRun{}, err
	}
	d, err := readDataset(pr.Path, dataset)
	if err != nil {
		return AnalysisRun{}, err
	}
	spec = normaliseSpec(spec)
	if testName(spec.Test) == spec.Test {
		return AnalysisRun{}, fmt.Errorf("unknown test %q", spec.Test)
	}
	req, err := a.sourceRequest(pr.Path, d.Source)
	if err != nil {
		return AnalysisRun{}, err
	}
	if d.Variables == nil {
		d.Variables = []Variable{}
	}
	steps, err := a.resolveSteps(pr.Path, d.Name, d.Steps, nil)
	if err != nil {
		return AnalysisRun{}, err
	}
	req["variables"], req["steps"], req["spec"] = d.Variables, steps, spec
	if b := blindSpec(pr.Path); b != nil {
		req["blind"] = b
	}
	var result map[string]any
	if err := dataCall(a, "/stats/run", req, &result); err != nil {
		return AnalysisRun{}, err
	}
	return a.recordAnalysis(pr.Path, d, spec, result, req)
}

func normaliseSpec(s AnalysisSpec) AnalysisSpec {
	if s.Sided == "" {
		s.Sided = "two-sided"
	}
	if s.Alpha == 0 {
		s.Alpha = 0.05
	}
	if s.Framework == "" {
		s.Framework = "frequentist"
	}
	if s.PriorScale == 0 {
		s.PriorScale = 0.707
	}
	if s.Predictors == nil {
		s.Predictors = []string{}
	}
	if s.Covariates == nil {
		s.Covariates = []string{}
	}
	if s.Options == nil {
		s.Options = map[string]any{}
	}
	return s
}

func (a *App) recordAnalysis(root string, d Dataset, spec AnalysisSpec, result map[string]any, req map[string]any) (AnalysisRun, error) {
	ts, err := a.tracking.get(root)
	if err != nil {
		return AnalysisRun{}, err
	}
	eid := ""
	if e, err := ts.store.GetExperimentByName(analysisExperiment); err == nil && e != nil {
		eid = e.ExperimentID
	} else if eid, err = ts.store.CreateExperiment(analysisExperiment, "", nil); err != nil {
		return AnalysisRun{}, err
	}
	now := time.Now().UTC()
	name := analysisName(spec)
	run, err := ts.store.CreateRun(eid, "", name, now.UnixMilli(), nil)
	if err != nil {
		return AnalysisRun{}, err
	}
	id := run.Info.RunID

	// Provenance.
	tags := map[string]string{"rc.analysis": "1", "rc.test": spec.Test, "rc.dataset": d.Name, "mlflow.note.content": str(result["text"])}
	if st, err := planState(root); err == nil && len(st.Locks) > 0 {
		tags["rc.plan"] = st.Locks[len(st.Locks)-1].Tag
		tags["rc.plan_changed"] = strconv.FormatBool(st.Changed)
	}
	if recipe, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(datasetDir), d.Name+".toml")); err == nil {
		tags["rc.recipe_sha256"] = sha(recipe)
	}
	j := judge(root, spec, d.Name, tags["rc.recipe_sha256"], result)
	if bl, _ := result["blinded"].([]any); len(bl) > 0 {
		names := make([]string, len(bl))
		for i, v := range bl {
			names[i] = str(v)
		}
		tags["rc.blinded"] = strings.Join(names, ",")
		j.Notes = append(j.Notes, fmt.Sprintf("Blinded: the values of %s were shuffled across rows, as the plan says, until it's locked. Results with them mean nothing yet.", strings.Join(names, ", ")))
	}
	tags["rc.status"], tags["rc.hypothesis"] = j.Status, j.Hypothesis
	if len(j.Notes) > 0 {
		b, _ := json.Marshal(j.Notes)
		tags["rc.notes"] = string(b)
	}
	if n, ok := result["n"].(float64); ok {
		tags["rc.n"] = strconv.FormatFloat(n, 'g', -1, 64)
	}
	if d.Source.Kind == "file" {
		if full, err := dataFile(root, d.Source.Path); err == nil {
			if h, err := hashFile(full); err == nil {
				tags["rc.data_sha256"] = h
			}
		}
	}
	if repo, err := git.PlainOpen(root); err == nil {
		if head, err := repo.Head(); err == nil {
			tags["mlflow.source.git.commit"] = head.Hash().String()
		}
	}
	script := filepath.ToSlash(filepath.Join("analysis", "scripts", now.Format("20060102-150405")+"-"+slugName(spec.Test+"-"+spec.Outcome)+".py"))
	tags["rc.script"] = script

	var params []tracking.Param
	addP := func(k, v string) {
		if v != "" {
			params = append(params, tracking.Param{Key: k, Value: v})
		}
	}
	addP("test", spec.Test)
	addP("dataset", d.Name)
	addP("outcome", spec.Outcome)
	addP("predictors", strings.Join(spec.Predictors, ", "))
	addP("covariates", strings.Join(spec.Covariates, ", "))
	addP("subject", spec.Subject)
	addP("sided", spec.Sided)
	addP("alpha", strconv.FormatFloat(spec.Alpha, 'g', -1, 64))
	addP("framework", spec.Framework)
	addP("prior_scale", strconv.FormatFloat(spec.PriorScale, 'g', -1, 64))
	if len(spec.Options) > 0 {
		b, _ := json.Marshal(spec.Options)
		addP("options", string(b))
	}

	var metrics []tracking.Metric
	addM := func(k string, v any) {
		f, ok := v.(float64)
		if ok && !math.IsNaN(f) && !math.IsInf(f, 0) {
			metrics = append(metrics, tracking.Metric{Key: metricKey(k), Value: tracking.Float(f), Timestamp: tracking.Int64(now.UnixMilli())})
		}
	}
	if m, ok := result["metrics"].(map[string]any); ok {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			addM(k, m[k])
		}
	}
	if key, ok := result["key"].(map[string]any); ok {
		addM("effect_size", key["effect_value"])
		if c, ok := key["ci"].([]any); ok && len(c) == 2 {
			addM("effect_ci_low", c[0])
			addM("effect_ci_high", c[1])
		}
		tags["rc.effect"] = str(key["effect"])
	}
	var tagList []tracking.Tag
	for k, v := range tags {
		tagList = append(tagList, tracking.Tag{Key: k, Value: v})
	}
	if err := ts.store.LogBatch(id, metrics, params, tagList); err != nil {
		return AnalysisRun{}, err
	}

	// Artifacts, and the script in the project.
	dir, err := a.runArtifactDir(root, id)
	if err != nil {
		return AnalysisRun{}, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return AnalysisRun{}, err
	}
	js, _ := json.MarshalIndent(result, "", "  ")
	py := analysisScript(root, d, spec, req, id, now)
	recipe, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(datasetDir), d.Name+".toml"))
	files := map[string][]byte{"result.json": js, "tables.md": []byte(str(result["markdown"]) + "\n"), "tables.tex": []byte(str(result["latex"]) + "\n"),
		"analysis.py": []byte(py), "dataset.toml": recipe}
	if t, ok := req["table"]; ok {
		b, _ := json.Marshal(t)
		files["runs-table.json"] = b
	}
	for n, b := range files {
		if err := os.WriteFile(filepath.Join(dir, n), b, 0o644); err != nil {
			return AnalysisRun{}, err
		}
	}
	sp := filepath.Join(root, filepath.FromSlash(script))
	if err := os.MkdirAll(filepath.Dir(sp), 0o755); err == nil {
		_ = os.WriteFile(sp, []byte(py), 0o644)
		if b, ok := files["runs-table.json"]; ok {
			_ = os.WriteFile(strings.TrimSuffix(sp, ".py")+".runs.json", b, 0o644)
		}
	}
	end := time.Now().UnixMilli()
	if _, err := ts.store.UpdateRun(id, "FINISHED", &end, name); err != nil {
		return AnalysisRun{}, err
	}
	got, err := ts.store.GetRun(id)
	if err != nil {
		return AnalysisRun{}, err
	}
	return AnalysisRun{Record: analysisRecord(*got), Spec: spec, Result: result}, nil
}

func analysisName(s AnalysisSpec) string {
	n := testName(s.Test)
	if s.Outcome != "" {
		n += " of " + s.Outcome
	}
	if len(s.Predictors) > 0 && s.Predictors[0] != "" {
		n += " by " + strings.Join(s.Predictors, ", ")
	}
	return n
}

var badMetric = regexp.MustCompile(`[^A-Za-z0-9_\-. /]`)

// metricKey is a name MLflow accepts: letters, digits, _ - . space and /.
func metricKey(k string) string { return badMetric.ReplaceAllString(k, "_") }

func str(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// analysisScript is the analysis as Python: the recipe and spec written out, run through the
// same code as the app.
func analysisScript(root string, d Dataset, spec AnalysisSpec, req map[string]any, runID string, now time.Time) string {
	st := d.Steps
	if rs, ok := req["steps"].([]DataStep); ok {
		st = relativeWith(root, rs) // merged datasets, with paths from the project folder
	}
	rc := map[string]any{"variables": d.Variables, "steps": st}
	if b, ok := req["blind"]; ok {
		rc["blind"] = b
	}
	recipe, _ := json.MarshalIndent(rc, "", "    ")
	sp, _ := json.MarshalIndent(spec, "", "    ")
	src, py := "", "python"
	if dd, err := dataDir(); err == nil {
		if s, err := unpackSidecar(dd); err == nil {
			src = filepath.Join(s, "src")
		}
		py = filepath.Join(dd, "sidecar", "env", "bin", "python")
		if runtime.GOOS == "windows" {
			py = filepath.Join(dd, "sidecar", "env", "Scripts", "python.exe")
		}
	}
	load := fmt.Sprintf("df, _ = load.read(str(ROOT / %q), %q)", d.Source.Path, d.Source.Sheet)
	if d.Source.Kind == "runs" {
		load = "# The MLflow runs as they were when this ran, saved beside this script.\n" +
			"table = json.loads(Path(__file__).with_suffix('.runs.json').read_text())\n" +
			"df = pd.DataFrame(table['rows'], columns=table['columns'])"
	}
	return fmt.Sprintf(`# %s
# Written by Construct Lab on %s, MLflow run %s.
# The app ran exactly this: the dataset recipe from analysis/datasets/%s.toml, then the test.
#
# Rerun it from the project folder with the app's Python service:
#   PYTHONPATH=%q %q %s
import json
from pathlib import Path

import pandas as pd

from rc_sidecar.data import load, steps
from rc_sidecar.stats import tests

ROOT = Path(__file__).resolve().parents[2]
RECIPE = json.loads(r'''%s''')
SPEC = json.loads(r'''%s''')



def merged(spec):
    """A dataset that a merge step joins, after its own steps."""
    if spec.get('table'):
        d = pd.DataFrame(spec['table']['rows'], columns=spec['table']['columns'])
    else:
        d, _ = load.read(str(ROOT / spec['path']), spec.get('sheet', ''))
    d, rs = steps.run(steps.apply_missing(d, spec.get('variables') or []), spec.get('steps') or [], merged)
    for i, r in enumerate(rs, 1):
        if r['error']:
            raise steps.StepError(f'step {i} of the merged dataset failed: {r["error"]}')
    return d


%s
df, step_results = steps.run(steps.apply_missing(df, RECIPE['variables']), RECIPE['steps'], merged)
if RECIPE.get('blind'):  # blind analysis: shuffled as the app did, until the plan locks
    df, _ = steps.blind(df, RECIPE['blind']['variables'], RECIPE['blind']['seed'])
for i, r in enumerate(step_results, 1):
    if r['error']:
        raise SystemExit(f'step {i} fails: {r["error"]}')
result = tests.run(df, SPEC)
print(result['text'])
print()
print(result['markdown'])
`, analysisName(spec), now.Format(time.RFC3339), runID, d.Name, src, py, filepath.ToSlash(filepath.Join("analysis", "scripts", "<this file>")),
		recipe, sp, load)
}

// relativeWith copies steps with each merged dataset's path made relative to root, so the
// script reruns from the project folder.
func relativeWith(root string, steps []DataStep) []DataStep {
	out := make([]DataStep, len(steps))
	for i, st := range steps {
		if st.With != nil {
			w := make(map[string]any, len(st.With))
			for k, v := range st.With {
				w[k] = v
			}
			if p, ok := w["path"].(string); ok {
				if rel, err := filepath.Rel(root, p); err == nil {
					w["path"] = filepath.ToSlash(rel)
				}
			}
			if inner, ok := w["steps"].([]DataStep); ok {
				w["steps"] = relativeWith(root, inner)
			}
			st.With = w
		}
		out[i] = st
	}
	return out
}

func analysisRecord(r tracking.Run) AnalysisRecord {
	p, t, m := map[string]string{}, map[string]string{}, map[string]float64{}
	for _, x := range r.Data.Params {
		p[x.Key] = x.Value
	}
	for _, x := range r.Data.Tags {
		t[x.Key] = x.Value
	}
	for _, x := range r.Data.Metrics {
		m[x.Key] = float64(x.Value)
	}
	ptr := func(k string) *float64 {
		if v, ok := m[k]; ok {
			return &v
		}
		return nil
	}
	notes := []string{}
	_ = json.Unmarshal([]byte(t["rc.notes"]), &notes)
	if t["rc.status"] == "" {
		// Recorded before runs were judged against the plan.
		t["rc.status"] = "exploratory"
		notes = append(notes, "Recorded before the app judged runs against the plan.")
	}
	var n *float64
	if v, err := strconv.ParseFloat(t["rc.n"], 64); err == nil {
		n = &v
	}
	preds := []string{}
	if p["predictors"] != "" {
		preds = strings.Split(p["predictors"], ", ")
	}
	return AnalysisRecord{
		RunID: r.Info.RunID, Name: r.Info.RunName, Test: p["test"], TestName: testName(p["test"]), Dataset: p["dataset"],
		Outcome: p["outcome"], Predictors: preds, Time: time.UnixMilli(r.Info.StartTime).UTC().Format(time.RFC3339),
		P: ptr("p"), Effect: t["rc.effect"], EffectValue: ptr("effect_size"), BF10: ptr("bf10"), Text: t["mlflow.note.content"],
		Plan: t["rc.plan"], PlanChanged: t["rc.plan_changed"] == "true", Commit: t["mlflow.source.git.commit"], Script: t["rc.script"],
		Status: t["rc.status"], Hypothesis: t["rc.hypothesis"], Notes: notes, N: n, Dropped: t["rc.dropped"], Deleted: r.Info.LifecycleStage == "deleted",
	}
}

// Analyses lists the project's recorded analyses, newest first.
func (a *App) Analyses(root string) ([]AnalysisRecord, error) {
	pr, err := readProject(root)
	if err != nil {
		return nil, err
	}
	ts, err := a.tracking.get(pr.Path)
	if err != nil {
		return nil, err
	}
	out := []AnalysisRecord{}
	e, err := ts.store.GetExperimentByName(analysisExperiment)
	if err != nil || e == nil {
		return out, nil
	}
	runs, _, err := ts.store.SearchRuns([]string{e.ExperimentID}, "tags.`rc.analysis` = '1'", "ACTIVE_ONLY", 5000, []string{"attributes.start_time DESC"}, "")
	if err != nil {
		return nil, err
	}
	for _, r := range runs {
		out = append(out, analysisRecord(r))
	}
	return out, nil
}

// ReadAnalysis returns one recorded analysis with its full result.
func (a *App) ReadAnalysis(root, runID string) (AnalysisRun, error) {
	pr, err := readProject(root)
	if err != nil {
		return AnalysisRun{}, err
	}
	ts, err := a.tracking.get(pr.Path)
	if err != nil {
		return AnalysisRun{}, err
	}
	r, err := ts.store.GetRun(runID)
	if err != nil {
		return AnalysisRun{}, err
	}
	dir, err := a.runArtifactDir(pr.Path, runID)
	if err != nil {
		return AnalysisRun{}, err
	}
	b, err := os.ReadFile(filepath.Join(dir, "result.json"))
	if err != nil {
		return AnalysisRun{}, errors.New("this analysis has no saved result")
	}
	out := AnalysisRun{Record: analysisRecord(*r)}
	if err := json.Unmarshal(b, &out.Result); err != nil {
		return AnalysisRun{}, err
	}
	if s, ok := out.Result["spec"]; ok {
		sb, _ := json.Marshal(s)
		_ = json.Unmarshal(sb, &out.Spec)
	}
	return out, nil
}
