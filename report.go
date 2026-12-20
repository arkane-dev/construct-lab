package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	git "github.com/go-git/go-git/v5"

	"construct-lab/tracking"
)

// The Report: every analysis on record, each judged against the locked plan.
//
// A run is judged when it runs, against the newest lock, and the verdict is stored with it as
// tags (rc.status, rc.hypothesis, rc.notes), so later edits to the plan can't change it:
//
//   confirmatory  it matches a hypothesis exactly: test, variables, dataset and its recipe as
//                 locked, direction, alpha, framework, prior and options
//   interim       it would be confirmatory, but the sample is smaller than planned
//   exploratory   anything else, with what differs from the closest hypothesis
//
// Runs are never deleted. Setting one aside (rc.dropped, with a reason) keeps it in the ledger.

// twoGroup: tests that compare two groups of one variable. One-sided, they need the order.
var twoGroup = map[string]bool{"ttest_ind": true, "mwu": true, "tost_ind": true, "bootstrap": true}

// recipeManifest hashes each dataset recipe, for the lock.
func recipeManifest(root string) ([]DataFile, error) {
	entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(datasetDir)))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []DataFile
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".toml") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(datasetDir), e.Name()))
		if err != nil {
			return nil, err
		}
		info, _ := e.Info()
		out = append(out, DataFile{Path: datasetDir + "/" + e.Name(), Size: int64(len(b)), Mod: info.ModTime().UnixMilli(), Hash: sha(b)})
	}
	return out, nil
}

// optionList reads a list option (as JSON or TOML decoded it) as strings.
func optionList(v any) []string {
	switch x := v.(type) {
	case []any:
		out := make([]string, len(x))
		for i, e := range x {
			out[i] = fmt.Sprint(e)
		}
		return out
	case []string:
		return x
	case string:
		var out []string
		for _, p := range strings.Split(x, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
		return out
	}
	return nil
}

// canonOptions writes options so equal settings compare equal: no empty values, none set to the
// test's default, numbers as numbers, keys sorted (json.Marshal sorts map keys).
func canonOptions(test string, o map[string]any) string {
	clean := map[string]any{}
	t, _ := testInfo(test)
	def := map[string]string{}
	for _, x := range t.Options {
		def[x.Key] = x.Default
	}
	for k, v := range o {
		if d := def[k]; d != "" && strings.TrimSpace(fmt.Sprint(v)) == d {
			continue
		}
		switch x := v.(type) {
		case nil:
			continue
		case string:
			if strings.TrimSpace(x) == "" {
				continue
			}
			if f, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil {
				clean[k] = f
				continue
			}
			clean[k] = strings.TrimSpace(x)
		case int64:
			clean[k] = float64(x)
		case int:
			clean[k] = float64(x)
		case []any:
			if len(x) == 0 {
				continue
			}
			clean[k] = optionList(x)
		case []string:
			if len(x) == 0 {
				continue
			}
			clean[k] = x
		default:
			clean[k] = v
		}
	}
	if len(clean) == 0 {
		return ""
	}
	b, _ := json.Marshal(clean)
	return string(b)
}

// optionsText is the options in words, with the test's labels: "Groups to compare: a, b".
func optionsText(test string, o map[string]any) string {
	if canonOptions(test, o) == "" {
		return ""
	}
	t, _ := testInfo(test)
	label := map[string]string{}
	for _, x := range t.Options {
		label[x.Key] = x.Label
	}
	keys := make([]string, 0, len(o))
	for k := range o {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		v := o[k]
		var s string
		switch x := v.(type) {
		case []any, []string:
			s = strings.Join(optionList(x), ", ")
		case map[string]any:
			ks := make([]string, 0, len(x))
			for kk := range x {
				ks = append(ks, kk)
			}
			sort.Strings(ks)
			var ps []string
			for _, kk := range ks {
				ps = append(ps, fmt.Sprintf("%s = %v", kk, x[kk]))
			}
			s = strings.Join(ps, "; ")
		default:
			s = strings.TrimSpace(fmt.Sprint(x))
		}
		if s == "" {
			continue
		}
		l := label[k]
		if l == "" {
			l = k
		}
		parts = append(parts, l+": "+s)
	}
	return strings.Join(parts, ". ")
}

// Judgement is how a run stands against the locked plan.
type Judgement struct {
	Status     string   `json:"status"`     // confirmatory, interim or exploratory
	Hypothesis string   `json:"hypothesis"` // the hypothesis it matches, or the closest one
	Notes      []string `json:"notes"`      // what differs, or why it's interim
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	m := map[string]int{}
	for _, x := range a {
		m[x]++
	}
	for _, x := range b {
		m[x]--
	}
	for _, v := range m {
		if v != 0 {
			return false
		}
	}
	return true
}

func listOrNone(xs []string) string {
	if len(xs) == 0 {
		return "none"
	}
	return strings.Join(xs, ", ")
}

// specDiffs lists how a run differs from a hypothesis. Empty means it matches.
func specDiffs(h Hypothesis, spec AnalysisSpec, dataset, recipeSHA string, l Lock) []string {
	var d []string
	add := func(f string, a ...any) { d = append(d, fmt.Sprintf(f, a...)) }
	if !sameSet(h.Predictors, spec.Predictors) {
		add("Predictors are %s. The plan says %s.", listOrNone(spec.Predictors), listOrNone(h.Predictors))
	}
	if !sameSet(h.Covariates, spec.Covariates) {
		add("Covariates are %s. The plan says %s.", listOrNone(spec.Covariates), listOrNone(h.Covariates))
	}
	if h.Subject != spec.Subject {
		add("The subject id is %q. The plan says %q.", spec.Subject, h.Subject)
	}
	if h.Sided != spec.Sided {
		add("The test is %s. The plan says %s.", sidedText(spec.Sided), sidedText(h.Sided))
	}
	if h.Framework != "bayesian" {
		if spec.Framework == "bayesian" {
			add("Only a Bayes factor was computed. The plan asks for a p-value.")
		} else if math.Abs(h.Alpha-spec.Alpha) > 1e-12 {
			add("Alpha is %g. The plan says %g.", spec.Alpha, h.Alpha)
		}
	}
	if h.Framework != "frequentist" {
		if spec.Framework == "frequentist" {
			add("No Bayes factor was computed. The plan asks for one.")
		} else if math.Abs(h.PriorScale-spec.PriorScale) > 1e-12 {
			add("The prior scale is %g. The plan says %g.", spec.PriorScale, h.PriorScale)
		}
	}
	if canonOptions(h.Test, h.Options) != canonOptions(spec.Test, spec.Options) {
		add("Options are %q. The plan says %q.", orNone(optionsText(spec.Test, spec.Options)), orNone(optionsText(h.Test, h.Options)))
	}
	if h.Dataset != "" && h.Dataset != dataset {
		add("The dataset is %s. The plan says %s.", dataset, h.Dataset)
	}
	if h.Dataset != "" && h.Dataset == dataset && len(l.Recipes) > 0 {
		want := ""
		for _, r := range l.Recipes {
			if r.Path == datasetDir+"/"+dataset+".toml" {
				want = r.Hash
			}
		}
		switch {
		case want == "":
			add("The dataset %s was made after %s, so its steps weren't locked.", dataset, l.Tag)
		case want != recipeSHA:
			add("The steps of dataset %s changed after %s.", dataset, l.Tag)
		}
	}
	return d
}

// mergedDiffs lists the datasets merged into dataset whose recipes differ from the lock's.
func mergedDiffs(root, dataset string, l Lock) []string {
	if len(l.Recipes) == 0 {
		return nil
	}
	locked := map[string]string{}
	for _, r := range l.Recipes {
		locked[r.Path] = r.Hash
	}
	var out []string
	m := mergedRecipes(root, dataset)
	for _, name := range sortedKeys(boolKeys(m)) {
		switch want := locked[datasetDir+"/"+name+".toml"]; {
		case want == "":
			out = append(out, fmt.Sprintf("The dataset %s, merged into %s, was made after %s, so its steps weren't locked.", name, dataset, l.Tag))
		case want != m[name]:
			out = append(out, fmt.Sprintf("The steps of dataset %s, merged into %s, changed after %s.", name, dataset, l.Tag))
		}
	}
	return out
}

func boolKeys(m map[string]string) map[string]bool {
	out := make(map[string]bool, len(m))
	for k := range m {
		out[k] = true
	}
	return out
}

// judge places a run against the newest lock.
func judge(root string, spec AnalysisSpec, dataset, recipeSHA string, result map[string]any) Judgement {
	st, err := planState(root)
	if err != nil || len(st.Locks) == 0 {
		return Judgement{Status: "exploratory", Notes: []string{"No plan was locked when it ran."}}
	}
	l := st.Locks[len(st.Locks)-1]
	repo, err := git.PlainOpen(root)
	if err != nil {
		return Judgement{Status: "exploratory", Notes: []string{"The project has no git repo, so the locked plan can't be read."}}
	}
	p, err := planAt(repo, l.Tag)
	if err != nil {
		return Judgement{Status: "exploratory", Notes: []string{fmt.Sprintf("The locked plan %s can't be read: %v.", l.Tag, err)}}
	}
	var best *Hypothesis
	var bestDiffs []string
	for i := range p.Hypotheses {
		h := &p.Hypotheses[i]
		if h.Test != spec.Test || h.Outcome != spec.Outcome {
			continue
		}
		d := specDiffs(*h, spec, dataset, recipeSHA, l)
		if h.Dataset != "" && h.Dataset == dataset {
			d = append(d, mergedDiffs(root, dataset, l)...)
		}
		if best == nil || len(d) < len(bestDiffs) {
			best, bestDiffs = h, d
		}
	}
	if best == nil {
		return Judgement{Status: "exploratory", Notes: []string{fmt.Sprintf("No hypothesis in %s tests %s with the %s.", l.Tag, spec.Outcome, testName(spec.Test))}}
	}
	if len(bestDiffs) > 0 {
		return Judgement{Status: "exploratory", Hypothesis: best.ID, Notes: bestDiffs}
	}
	j := Judgement{Status: "confirmatory", Hypothesis: best.ID}
	if best.Dataset == "" {
		j.Notes = append(j.Notes, "The plan doesn't name a dataset, so the exclusions weren't checked against the lock.")
	}
	if note := interimNote(p.Sample, result); note != "" {
		j.Status = "interim"
		j.Notes = append(j.Notes, note)
	}
	if note := fallbackNote(p.Analysis.Assumptions, l.Tag, result); note != "" {
		j.Notes = append(j.Notes, note)
	}
	return j
}

// fallbackNote names the assumption checks a planned run failed, with what the locked plan says
// happens then. The run stays as planned: switching tests after seeing a check is a new choice.
func fallbackNote(planned, tag string, result map[string]any) string {
	checks, _ := result["assumptions"].([]any)
	var failed []string
	for _, c := range checks {
		m, _ := c.(map[string]any)
		if ok, isBool := m["ok"].(bool); isBool && !ok {
			failed = append(failed, str(m["name"]))
		}
	}
	if len(failed) == 0 {
		return ""
	}
	what := failed[0]
	if len(failed) > 1 {
		what = strings.Join(failed[:len(failed)-1], ", ") + " and " + failed[len(failed)-1]
	}
	if planned = strings.TrimSpace(planned); planned == "" {
		return fmt.Sprintf("Not met: %s. %s doesn't say what happens when a check fails, so say in the paper how you handled it.", what, tag)
	}
	return fmt.Sprintf("Not met: %s. %s says: %s", what, tag, planned)
}

// interimNote says why a run is an interim look: its sample is below the planned size.
func interimNote(s Sample, result map[string]any) string {
	if s.N <= 0 {
		return ""
	}
	n, _ := result["n"].(float64)
	unit := s.Unit
	if unit == "" {
		unit = "units"
	}
	if s.PerGroup {
		if g, ok := result["group_n"].(map[string]any); ok && len(g) > 0 {
			var small []string
			keys := make([]string, 0, len(g))
			for k := range g {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				if v, _ := g[k].(float64); int(v) < s.N {
					small = append(small, fmt.Sprintf("%s has %d", k, int(v)))
				}
			}
			if len(small) > 0 {
				return fmt.Sprintf("Interim look: %d %s per group are planned, and %s.", s.N, unit, strings.Join(small, ", "))
			}
			return ""
		}
	}
	if n > 0 && int(n) < s.N {
		return fmt.Sprintf("Interim look: n = %d of the %d %s planned.", int(n), s.N, unit)
	}
	return ""
}

// DropAnalysis sets an analysis aside with a reason, or restores it when reason is "". It stays
// in the ledger either way.
func (a *App) DropAnalysis(root, runID, reason string) (AnalysisRecord, error) {
	pr, err := readProject(root)
	if err != nil {
		return AnalysisRecord{}, err
	}
	ts, err := a.tracking.get(pr.Path)
	if err != nil {
		return AnalysisRecord{}, err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		_ = ts.store.DeleteTag(runID, "rc.dropped")
		_ = ts.store.DeleteTag(runID, "rc.dropped_time")
	} else if err := ts.store.LogBatch(runID, nil, nil, []tracking.Tag{
		{Key: "rc.dropped", Value: reason}, {Key: "rc.dropped_time", Value: time.Now().UTC().Format(time.RFC3339)},
	}); err != nil {
		return AnalysisRecord{}, err
	}
	r, err := ts.store.GetRun(runID)
	if err != nil {
		return AnalysisRecord{}, err
	}
	return analysisRecord(*r), nil
}

// HypothesisResult is one hypothesis of the locked plan with the run that answers it.
type HypothesisResult struct {
	ID          string          `json:"id"`
	Statement   string          `json:"statement"`
	TestName    string          `json:"testName"`
	Framework   string          `json:"framework"`
	Alpha       float64         `json:"alpha"`
	BFThreshold float64         `json:"bfThreshold"`
	Run         *AnalysisRecord `json:"run"`   // the confirmatory run used, nil if none
	Looks       int             `json:"looks"` // interim looks so far
	Look        *AnalysisRecord `json:"look"`  // the newest interim look, when there's no full result
	Repeats     int             `json:"repeats"`
	P           *float64        `json:"p"`
	PAdjusted   *float64        `json:"pAdjusted"`
	BF10        *float64        `json:"bf10"`
	Verdict     string          `json:"verdict"`
	Notes       []string        `json:"notes"`
	// Sequential: each look against its boundary, when the plan spends alpha across looks.
	Sequential []SeqLook `json:"sequential,omitempty"`
}

// SeqLook is one look of a sequential design: its share of the planned sample, its p and the
// boundary it was held to.
type SeqLook struct {
	RunID    string  `json:"runId"`
	N        float64 `json:"n"`
	T        float64 `json:"t"`
	P        float64 `json:"p"`
	NominalP float64 `json:"nominalP"`
	Crossed  bool    `json:"crossed"`
}

// Deviation is one way the analysis departs from the plan.
type Deviation struct {
	Where string `json:"where"`
	What  string `json:"what"`
	Why   string `json:"why"` // "" when nobody has said yet
	// Said: Why was written in the Report tab (analysis/deviations.toml), not given at a lock,
	// so it can be edited there.
	Said bool `json:"said"`
}

const deviationsFile = "analysis/deviations.toml"

// deviationKey is how a reason finds its deviation again: where and what, which stay the same
// while the deviation does.
func deviationKey(d Deviation) string { return d.Where + " | " + d.What }

type deviationReasons struct {
	Reason []struct {
		Key  string `toml:"key"`
		Why  string `toml:"why"`
		Time string `toml:"time"`
	} `toml:"reason"`
}

func readReasons(dir string) map[string]string {
	var r deviationReasons
	out := map[string]string{}
	if _, err := toml.DecodeFile(filepath.Join(dir, filepath.FromSlash(deviationsFile)), &r); err == nil {
		for _, x := range r.Reason {
			out[x.Key] = x.Why
		}
	}
	return out
}

// SayWhy records why a deviation happened, for the report and the Results draft. An empty why
// removes it. Reasons given when a plan was amended are part of the lock and stay as they are.
func (a *App) SayWhy(root string, d Deviation, why string) error {
	pr, err := readProject(root)
	if err != nil {
		return err
	}
	path := filepath.Join(pr.Path, filepath.FromSlash(deviationsFile))
	var r deviationReasons
	if _, err := toml.DecodeFile(path, &r); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%s doesn't parse: %w", deviationsFile, err)
	}
	key, why := deviationKey(d), strings.TrimSpace(why)
	kept := r.Reason[:0]
	for _, x := range r.Reason {
		if x.Key != key {
			kept = append(kept, x)
		}
	}
	r.Reason = kept
	if why != "" {
		r.Reason = append(r.Reason, struct {
			Key  string `toml:"key"`
			Why  string `toml:"why"`
			Time string `toml:"time"`
		}{key, why, time.Now().UTC().Format(time.RFC3339)})
	}
	var b bytes.Buffer
	b.WriteString("# Why the analysis departs from the plan, as said in Construct Lab's Report tab.\n# Each key is where and what, as the report lists them.\n\n")
	if err := toml.NewEncoder(&b).Encode(r); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return writeAtomic(path, b.Bytes())
}

// Report is the Report tab: the ledger, the hypotheses and the deviations.
type Report struct {
	Plan        string             `json:"plan"` // the lock it's judged against, "" if none
	PlanChanged bool               `json:"planChanged"`
	Correction  string             `json:"correction"`
	Ledger      []AnalysisRecord   `json:"ledger"`
	Counts      map[string]int     `json:"counts"`
	Hypotheses  []HypothesisResult `json:"hypotheses"`
	Deviations  []Deviation        `json:"deviations"`
	Notes       []string           `json:"notes"`
	Draft       string             `json:"draft"` // where the Results draft goes
	DraftExists bool               `json:"draftExists"`
}

const (
	resultsDraft = "paper/results-draft.md"
	resultsLatex = "paper/results.tex"
)

// adjust corrects p-values for multiple tests. Missing values count as p = 1.
func adjust(method string, ps []float64) []float64 {
	m := len(ps)
	out := make([]float64, m)
	idx := make([]int, m)
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return ps[idx[a]] < ps[idx[b]] })
	switch method {
	case "bonferroni":
		for i, p := range ps {
			out[i] = math.Min(1, p*float64(m))
		}
	case "holm":
		run := 0.0
		for k, i := range idx {
			run = math.Max(run, math.Min(1, ps[i]*float64(m-k)))
			out[i] = run
		}
	case "fdr_bh":
		run := 1.0
		for k := m - 1; k >= 0; k-- {
			i := idx[k]
			run = math.Min(run, ps[i]*float64(m)/float64(k+1))
			out[i] = math.Min(1, run)
		}
	default:
		copy(out, ps)
	}
	return out
}

// frequentistCount is how many hypotheses have a p value to judge.
func frequentistCount(p Plan) int {
	n := 0
	for _, h := range p.Hypotheses {
		if h.Framework != "bayesian" {
			n++
		}
	}
	return n
}

// oldestFirst orders runs by time, oldest first.
func oldestFirst(runs []*AnalysisRecord) []*AnalysisRecord {
	out := append([]*AnalysisRecord(nil), runs...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time < out[j].Time })
	return out
}

// spendAlpha judges a hypothesis look by look against Lan-DeMets boundaries. The first look past
// its boundary decides. A look at the same sample size as an earlier one isn't a new look.
func spendAlpha(hr *HypothesisResult, all []*AnalysisRecord, s Sample, h Hypothesis, alpha float64) {
	total := float64(s.N)
	if s.PerGroup {
		ti, _ := testInfo(h.Test)
		if ti.Groups <= 0 {
			hr.Notes = append(hr.Notes, "Alpha spending needs the total planned size, and this test's number of groups isn't fixed. Give the size in total.")
			return
		}
		total *= float64(ti.Groups)
	}
	var looks []*AnalysisRecord
	var ts []float64
	for _, r := range oldestFirst(all) {
		if r.N == nil || r.P == nil {
			continue
		}
		t := math.Min(*r.N/total, 1)
		if len(ts) > 0 && t <= ts[len(ts)-1] {
			continue
		}
		looks, ts = append(looks, r), append(ts, t)
		if t >= 1 {
			break
		}
	}
	if len(looks) == 0 {
		return
	}
	b, err := boundaries(s.Spending, alpha, ts, h.Sided == "two-sided" || h.Sided == "")
	if err != nil {
		hr.Notes = append(hr.Notes, err.Error())
		return
	}
	hr.PAdjusted = nil
	var decided *AnalysisRecord
	for i, r := range looks {
		crossed := *r.P <= b[i].NominalP
		hr.Sequential = append(hr.Sequential, SeqLook{RunID: r.RunID, N: *r.N, T: ts[i], P: *r.P, NominalP: b[i].NominalP, Crossed: crossed})
		if crossed {
			decided = r
			break
		}
	}
	last := hr.Sequential[len(hr.Sequential)-1]
	name := spendingName[s.Spending]
	switch {
	case decided != nil && last.T < 1:
		hr.Verdict = "significant"
		hr.Run, hr.Look, hr.P = nil, decided, decided.P
		hr.Notes = append(hr.Notes, fmt.Sprintf("Crossed the %s boundary at look %d (n = %g, %.0f%% of the plan): p %s against p ≤ %s. Collection can stop here.", name, len(hr.Sequential), last.N, 100*last.T, fmtP(last.P), pPlain(last.NominalP)))
	case decided != nil:
		hr.Verdict, hr.P = "significant", decided.P
		hr.Notes = append(hr.Notes, fmt.Sprintf("At the final look, p %s against the %s boundary p ≤ %s.", fmtP(last.P), name, pPlain(last.NominalP)))
	case last.T >= 1:
		hr.Verdict = "not significant"
		hr.Notes = append(hr.Notes, fmt.Sprintf("No look crossed its %s boundary. The final one was p ≤ %s.", name, pPlain(last.NominalP)))
	default:
		hr.Verdict = "interim look only"
		hr.Notes = append(hr.Notes, fmt.Sprintf("No look has crossed its %s boundary yet. The newest, at %.0f%% of the plan, was p ≤ %s.", name, 100*last.T, pPlain(last.NominalP)))
	}
}

// bayesStop applies Bayesian sequential stopping: the first look whose Bayes factor passes the
// plan's threshold, either way, decides. Without one, the confirmatory run (if any) does.
func bayesStop(hr *HypothesisResult, all []*AnalysisRecord, threshold float64) {
	for i, r := range oldestFirst(all) {
		if r.BF10 == nil || r.Status != "interim" {
			continue
		}
		if *r.BF10 >= threshold || *r.BF10 <= 1/threshold {
			hr.BF10, hr.Look = r.BF10, r
			if hr.Framework == "bayesian" {
				hr.Run, hr.Verdict = nil, ""
			}
			n := ""
			if r.N != nil {
				n = fmt.Sprintf(" (n = %g)", *r.N)
			}
			hr.Notes = append(hr.Notes, fmt.Sprintf("Look %d%s passed the threshold of %g, so collection stopped there, as the plan allows.", i+1, n, threshold))
			return
		}
	}
}

func verdictP(p, alpha float64) string {
	if p <= alpha {
		return "significant"
	}
	return "not significant"
}

func verdictBF(bf, threshold float64) string {
	switch {
	case bf >= threshold:
		return "evidence for the hypothesis"
	case bf <= 1/threshold:
		return "evidence for the null"
	}
	return "inconclusive"
}

// AnalysisReport builds the Report.
func (a *App) AnalysisReport(root string) (Report, error) {
	pr, err := readProject(root)
	if err != nil {
		return Report{}, err
	}
	dir := pr.Path
	rep := Report{Ledger: []AnalysisRecord{}, Counts: map[string]int{}, Hypotheses: []HypothesisResult{}, Deviations: []Deviation{}, Notes: []string{}, Draft: resultsDraft}
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(resultsDraft))); err == nil {
		rep.DraftExists = true
	}
	ledger, err := a.analysisLedger(dir)
	if err != nil {
		return rep, err
	}
	rep.Ledger = ledger
	for _, r := range ledger {
		switch {
		case r.Deleted:
			rep.Counts["deleted"]++
		case r.Dropped != "":
			rep.Counts["dropped"]++
		default:
			rep.Counts[r.Status]++
		}
	}
	rep.Counts["all"] = len(ledger)

	st, err := planState(dir)
	if err != nil {
		return rep, err
	}
	if len(st.Locks) == 0 {
		rep.Notes = append(rep.Notes, "No plan is locked, so every analysis is exploratory. Lock the plan on the Plan tab before the confirmatory analyses.")
		return rep, nil
	}
	l := st.Locks[len(st.Locks)-1]
	rep.Plan, rep.PlanChanged = l.Tag, st.Changed
	repo, err := git.PlainOpen(dir)
	if err != nil {
		return rep, err
	}
	p, err := planAt(repo, l.Tag)
	if err != nil {
		return rep, err
	}
	rep.Correction = p.Analysis.Correction

	// Deviations: amendments between locks, edits since the last one, recipes changed since.
	var prev *Plan
	for _, lk := range st.Locks {
		cur, err := planAt(repo, lk.Tag)
		if err != nil {
			continue
		}
		if prev != nil {
			why := lk.Reason
			if lk.DataSeen == "seen" {
				why += " (amended after the data had been looked at)"
			}
			for _, c := range diffPlans(*prev, cur) {
				rep.Deviations = append(rep.Deviations, Deviation{Where: c.Field, What: fmt.Sprintf("%s → %s in %s", orNone(c.From), orNone(c.To), lk.Tag), Why: why})
			}
		}
		prev = &cur
	}
	if st.Changed {
		for _, c := range diffPlans(p, st.Plan) {
			rep.Deviations = append(rep.Deviations, Deviation{Where: c.Field, What: fmt.Sprintf("%s → %s, edited since %s and not locked", orNone(c.From), orNone(c.To), l.Tag)})
		}
	}
	if len(l.Recipes) > 0 {
		now, _ := recipeManifest(dir)
		was := map[string]string{}
		for _, r := range l.Recipes {
			was[r.Path] = r.Hash
		}
		for _, r := range now {
			if h, ok := was[r.Path]; ok && h != r.Hash {
				rep.Deviations = append(rep.Deviations, Deviation{Where: "Dataset " + strings.TrimSuffix(filepath.Base(r.Path), ".toml"), What: "Its steps changed after " + l.Tag + "."})
			}
		}
	} else {
		rep.Notes = append(rep.Notes, l.Tag+" was locked before the app recorded dataset recipes, so exclusions can't be checked against it. The next lock records them.")
	}

	// Hypotheses, in plan order, with the newest confirmatory run under the newest lock.
	var fam []int
	for _, h := range p.Hypotheses {
		hr := HypothesisResult{ID: h.ID, Statement: h.Statement, TestName: testName(h.Test), Framework: h.Framework, Alpha: h.Alpha, BFThreshold: h.BFThreshold, Notes: []string{}}
		var closest *AnalysisRecord
		var all []*AnalysisRecord // its interim and confirmatory runs, newest first
		for i := range ledger {
			r := &ledger[i]
			if r.Hypothesis != h.ID || r.Deleted || r.Dropped != "" || r.Plan != l.Tag {
				continue
			}
			if r.Status == "confirmatory" || r.Status == "interim" {
				all = append(all, r)
			}
			switch r.Status {
			case "confirmatory":
				if hr.Run == nil {
					hr.Run = r
				} else {
					hr.Repeats++
				}
			case "interim":
				if hr.Look == nil {
					hr.Look = r
				}
				hr.Looks++
			case "exploratory":
				if closest == nil {
					closest = r
				}
			}
		}
		if hr.Repeats > 0 {
			hr.Notes = append(hr.Notes, fmt.Sprintf("Run %d more times with the same spec. The newest is used.", hr.Repeats))
		}
		seq := p.Sample.Spending != "" && h.Framework != "bayesian"
		looks := pluralOf(hr.Looks, "interim look", "interim looks")
		if hr.Run != nil {
			hr.Look = nil
			if hr.Looks > 0 {
				hr.Notes = append(hr.Notes, looks+" before this.")
			}
			hr.P, hr.BF10 = hr.Run.P, hr.Run.BF10
		} else if hr.Look != nil {
			hr.Verdict = "interim look only"
			if !seq {
				hr.Notes = append(hr.Notes, looks+" so far. The newest is shown. The planned sample isn't reached, so it isn't corrected or judged.")
			}
		} else {
			hr.Verdict = "no result yet"
			if closest != nil {
				for _, n := range closest.Notes {
					rep.Deviations = append(rep.Deviations, Deviation{Where: h.ID, What: n})
				}
				hr.Notes = append(hr.Notes, "The closest analysis differs from the plan. See the deviations.")
			}
		}
		if seq {
			alpha := h.Alpha
			if m := frequentistCount(p); m > 1 && p.Analysis.Correction != "none" {
				alpha /= float64(m)
				hr.Notes = append(hr.Notes, fmt.Sprintf("Alpha %g is split across the %d frequentist hypotheses (Bonferroni), so this one spends %.4g over its looks.", h.Alpha, m, alpha))
			}
			spendAlpha(&hr, all, p.Sample, h, alpha)
		}
		if h.Framework != "frequentist" && p.Sample.MaxN > 0 && h.BFThreshold > 1 {
			bayesStop(&hr, all, h.BFThreshold)
		}
		rep.Hypotheses = append(rep.Hypotheses, hr)
		if h.Framework != "bayesian" && !seq {
			fam = append(fam, len(rep.Hypotheses)-1)
		}
	}
	ps := make([]float64, len(fam))
	missing := 0
	for k, i := range fam {
		ps[k] = 1
		if p := rep.Hypotheses[i].P; p != nil {
			ps[k] = *p
		} else {
			missing++
		}
	}
	adj := adjust(p.Analysis.Correction, ps)
	for k, i := range fam {
		hr := &rep.Hypotheses[i]
		if hr.P == nil {
			continue
		}
		v := adj[k]
		hr.PAdjusted = &v
		hr.Verdict = verdictP(v, hr.Alpha)
	}
	for i := range rep.Hypotheses {
		hr := &rep.Hypotheses[i]
		if hr.Framework != "frequentist" && hr.BF10 != nil && hr.BFThreshold > 1 {
			v := verdictBF(*hr.BF10, hr.BFThreshold)
			if hr.Verdict != "" && hr.Verdict != "no result yet" {
				v = hr.Verdict + "; " + v
			}
			hr.Verdict = v
		}
	}
	if missing > 0 && len(fam) > 1 && p.Analysis.Correction != "none" {
		rep.Notes = append(rep.Notes, fmt.Sprintf("%d planned test(s) have no result yet. They count as p = 1 in the %s correction, so the others aren't corrected for fewer tests than planned.", missing, correctionName(p.Analysis.Correction)))
	}
	reasons := readReasons(dir)
	for i, d := range rep.Deviations {
		if d.Why == "" {
			if why, ok := reasons[deviationKey(d)]; ok {
				rep.Deviations[i].Why, rep.Deviations[i].Said = why, true
			}
		}
	}
	return rep, nil
}

// analysisLedger lists every analysis, newest first, including ones set aside or deleted.
func (a *App) analysisLedger(dir string) ([]AnalysisRecord, error) {
	out := []AnalysisRecord{}
	ts, err := a.tracking.get(dir)
	if err != nil {
		return nil, err
	}
	e, err := ts.store.GetExperimentByName(analysisExperiment)
	if err != nil || e == nil {
		return out, nil
	}
	runs, _, err := ts.store.SearchRuns([]string{e.ExperimentID}, "tags.`rc.analysis` = '1'", "ALL", 5000, []string{"attributes.start_time DESC"}, "")
	if err != nil {
		return nil, err
	}
	for _, r := range runs {
		out = append(out, analysisRecord(r))
	}
	return out, nil
}

// WriteResultsDraft writes the Results section as Markdown to paper/results-draft.md: every
// hypothesis in plan order, null results included, then the deviations, then the exploratory
// analyses, labelled. Numbers and sentences come from the recorded runs, not from a model.
// WriteResultsLatex writes the same draft as LaTeX to paper/results.tex, for \input{results}.
func (a *App) WriteResultsLatex(root string) (string, error) {
	pr, err := readProject(root)
	if err != nil {
		return "", err
	}
	rep, err := a.AnalysisReport(root)
	if err != nil {
		return "", err
	}
	full := filepath.Join(pr.Path, filepath.FromSlash(resultsLatex))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return "", err
	}
	if err := writeAtomic(full, []byte(a.resultsDoc(pr.Path, rep, latexStyle))); err != nil {
		return "", err
	}
	return resultsLatex, nil
}

func (a *App) WriteResultsDraft(root string) (string, error) {
	pr, err := readProject(root)
	if err != nil {
		return "", err
	}
	rep, err := a.AnalysisReport(root)
	if err != nil {
		return "", err
	}
	md := a.resultsMarkdown(pr.Path, rep)
	full := filepath.Join(pr.Path, filepath.FromSlash(resultsDraft))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return "", err
	}
	if err := writeAtomic(full, []byte(md)); err != nil {
		return "", err
	}
	return resultsDraft, nil
}

func fmtP(p float64) string {
	if p < 0.001 {
		return "< .001"
	}
	return "= " + strings.TrimPrefix(strconv.FormatFloat(p, 'f', 3, 64), "0")
}

// pPlain is a small probability with three significant digits and no leading zero: .00153.
func pPlain(p float64) string {
	return strings.TrimPrefix(strconv.FormatFloat(p, 'g', 3, 64), "0")
}

func fmtBF(b float64) string {
	if b >= 0.01 && b < 1000 {
		return strconv.FormatFloat(b, 'f', 2, 64)
	}
	return strconv.FormatFloat(b, 'e', 2, 64)
}

// draftStyle is how the Results draft is written: Markdown for notes, LaTeX for the paper.
type draftStyle struct {
	header  func(when string) string
	section func(level int, s string) string
	text    func(s string) string // plain text, escaped
	emph    func(s string) string // already escaped
	bold    func(s string) string
	code    func(s string) string
	link    func(label, target string) string // target is relative to the project
	tables  func(result map[string]any) string
	grid    func(head []string, rows [][]string) string
	list    func(items []string) string
}

var markdownStyle = draftStyle{
	header: func(when string) string {
		return fmt.Sprintf("<!-- Written by Construct Lab on %s from the recorded analyses. The app rewrites this\n     file when you write the draft again: copy what you keep into the paper. -->\n\n", when)
	},
	section: func(level int, s string) string { return strings.Repeat("#", level) + " " + s + "\n\n" },
	text:    func(s string) string { return s },
	emph:    func(s string) string { return "*" + s + "*" },
	bold:    func(s string) string { return "**" + s + "**" },
	code:    func(s string) string { return "`" + s + "`" },
	link:    func(label, target string) string { return fmt.Sprintf("[%s](../%s)", label, target) },
	tables:  func(r map[string]any) string { return str(r["markdown"]) },
	grid: func(head []string, rows [][]string) string {
		cell := func(s string) string { return strings.ReplaceAll(strings.ReplaceAll(s, "|", "\\|"), "\n", " ") }
		var b strings.Builder
		b.WriteString("| " + strings.Join(head, " | ") + " |\n|" + strings.Repeat("---|", len(head)) + "\n")
		for _, r := range rows {
			for i := range r {
				r[i] = cell(r[i])
			}
			b.WriteString("| " + strings.Join(r, " | ") + " |\n")
		}
		return b.String() + "\n"
	},
	list: func(items []string) string {
		var b strings.Builder
		for _, it := range items {
			b.WriteString("- " + it + "\n")
		}
		return b.String() + "\n"
	},
}

var latexStyle = draftStyle{
	header: func(when string) string {
		return fmt.Sprintf("%% Written by Construct Lab on %s from the recorded analyses.\n%% The app rewrites this file when you write the draft again. Put \\input{results} in the\n%% paper to use it as it stands, or copy what you keep into your own file.\n\n", when)
	},
	section: func(level int, s string) string {
		cmd := map[int]string{1: "section", 2: "subsection", 3: "subsubsection"}[level]
		return fmt.Sprintf("\\%s{%s}\n\n", cmd, s)
	},
	text: func(s string) string { return texUnicode(texSpecial.Replace(s)) },
	emph: func(s string) string { return "\\emph{" + s + "}" },
	bold: func(s string) string { return "\\textbf{" + s + "}" },
	code: func(s string) string { return "\\texttt{" + s + "}" },
	// A path in the project, not a URL: the reader of the PDF can't follow it.
	link:   func(label, target string) string { return "\\texttt{" + texSpecial.Replace(target) + "}" },
	tables: func(r map[string]any) string { return strings.TrimSpace(str(r["latex"])) },
	grid: func(head []string, rows [][]string) string {
		var b strings.Builder
		b.WriteString("\\begin{tabular}{" + strings.Repeat("p{0.3\\linewidth}", len(head)) + "}\n\\hline\n")
		b.WriteString(strings.Join(head, " & ") + " \\\\\n\\hline\n")
		for _, r := range rows {
			b.WriteString(strings.Join(r, " & ") + " \\\\\n")
		}
		return b.String() + "\\hline\n\\end{tabular}\n\n"
	},
	list: func(items []string) string {
		var b strings.Builder
		b.WriteString("\\begin{itemize}\n")
		for _, it := range items {
			b.WriteString("  \\item " + it + "\n")
		}
		return b.String() + "\\end{itemize}\n\n"
	},
}

var (
	subRun   = regexp.MustCompile(`[₀₁₂₃₄₅₆₇₈₉ₛ]+`)
	supRun   = regexp.MustCompile(`[²³]+`)
	subDigit = strings.NewReplacer("₀", "0", "₁", "1", "₂", "2", "₃", "3", "₄", "4", "₅", "5", "₆", "6", "₇", "7", "₈", "8", "₉", "9", "ₛ", "s", "²", "2", "³", "3")
	texMath  = strings.NewReplacer("η", `\ensuremath{\eta}`, "ω", `\ensuremath{\omega}`, "χ", `\ensuremath{\chi}`, "ε", `\ensuremath{\varepsilon}`,
		"κ", `\ensuremath{\kappa}`, "α", `\ensuremath{\alpha}`, "β", `\ensuremath{\beta}`, "δ", `\ensuremath{\delta}`, "ρ", `\ensuremath{\rho}`,
		"τ", `\ensuremath{\tau}`, "θ", `\ensuremath{\theta}`, "μ", `\ensuremath{\mu}`, "σ", `\ensuremath{\sigma}`, "−", `\ensuremath{-}`,
		"×", `\ensuremath{\times}`, "±", `\ensuremath{\pm}`, "≤", `\ensuremath{\leq}`, "≥", `\ensuremath{\geq}`, "∞", `\ensuremath{\infty}`,
		"→", `\ensuremath{\rightarrow}`)
)

// texUnicode writes the statistics symbols that Latin Modern lacks (Greek, sub- and superscript
// digits) as LaTeX commands, so they show in any font.
func texUnicode(s string) string {
	s = subRun.ReplaceAllStringFunc(s, func(m string) string { return `\textsubscript{` + subDigit.Replace(m) + `}` })
	s = supRun.ReplaceAllStringFunc(s, func(m string) string { return `\textsuperscript{` + subDigit.Replace(m) + `}` })
	return texMath.Replace(s)
}

func (a *App) resultsMarkdown(dir string, rep Report) string {
	return a.resultsDoc(dir, rep, markdownStyle)
}

func (a *App) resultsDoc(dir string, rep Report, st draftStyle) string {
	var b strings.Builder
	w := func(f string, x ...any) { fmt.Fprintf(&b, f, x...) }
	t := st.text
	b.WriteString(st.header(time.Now().UTC().Format(time.RFC3339)))
	b.WriteString(st.section(1, "Results"))
	link := func(r *AnalysisRecord) string {
		s := t("MLflow run ") + st.code(shortID(r.RunID))
		if r.Script != "" {
			s += t(", script ") + st.link(filepath.Base(r.Script), r.Script)
		}
		return s
	}
	if rep.Plan == "" {
		w("%s\n\n", t("No analysis plan was locked, so all the analyses below are exploratory."))
	} else {
		b.WriteString(st.section(2, "Confirmatory analyses"))
		w("%s", t(fmt.Sprintf("The hypotheses are listed in the order of the preregistered plan (%s), with every result, null results included.", rep.Plan)))
		fam := 0
		for _, h := range rep.Hypotheses {
			if h.Framework != "bayesian" {
				fam++
			}
		}
		if fam > 1 && rep.Correction != "" && rep.Correction != "none" {
			w(" %s", t(fmt.Sprintf("p-values are corrected across the %d planned tests with the %s method.", fam, correctionName(rep.Correction))))
		}
		w("\n\n")
		for _, h := range rep.Hypotheses {
			b.WriteString(st.section(3, t(h.ID)))
			if h.Statement != "" {
				w("%s\n\n", st.emph(t(strings.TrimSpace(h.Statement))))
			}
			if h.Run == nil && h.Look != nil {
				w("%s %s\n\n%s %s.\n\n", t("Interim look only. The planned sample isn't reached yet, so this isn't a test of the hypothesis:"), t(strings.TrimSpace(h.Look.Text)), t("Source:"), link(h.Look))
				continue
			}
			if h.Run == nil {
				w("%s\n\n", t(fmt.Sprintf("No confirmatory result yet. The %s planned for it hasn't been run as specified.", h.TestName)))
				continue
			}
			w("%s", t(strings.TrimSuffix(strings.TrimSpace(h.Run.Text), ".")))
			var extra []string
			if h.PAdjusted != nil && h.P != nil && math.Abs(*h.PAdjusted-*h.P) > 1e-12 {
				extra = append(extra, fmt.Sprintf("corrected p %s", fmtP(*h.PAdjusted)))
			}
			if h.Verdict != "" {
				extra = append(extra, h.Verdict)
			}
			if len(extra) > 0 {
				w(" (%s)", t(strings.Join(extra, "; ")))
			}
			w(".\n\n")
			if run, err := a.ReadAnalysis(dir, h.Run.RunID); err == nil {
				if tab := st.tables(run.Result); tab != "" {
					w("%s\n\n", tab)
				}
			}
			for _, n := range h.Notes {
				w("%s ", t(n))
			}
			w("%s %s.\n\n", t("Source:"), link(h.Run))
		}
	}

	b.WriteString(st.section(2, "Deviations from the plan"))
	if len(rep.Deviations) == 0 {
		if rep.Plan != "" {
			w("%s\n\n", t("None recorded."))
		} else {
			w("%s\n\n", t("No plan was locked."))
		}
	} else {
		var rows [][]string
		for _, d := range rep.Deviations {
			why := t(d.Why)
			if d.Why == "" {
				why = st.emph(t("Say why."))
			}
			rows = append(rows, []string{t(d.Where), t(d.What), why})
		}
		b.WriteString(st.grid([]string{t("Where"), t("What changed"), t("Why")}, rows))
	}

	var expl []AnalysisRecord
	for _, r := range rep.Ledger {
		if r.Status == "exploratory" && r.Dropped == "" && !r.Deleted {
			expl = append(expl, r)
		}
	}
	b.WriteString(st.section(2, "Exploratory analyses"))
	if len(expl) == 0 {
		w("%s\n\n", t("None."))
	} else {
		w("%s\n\n", t("These analyses were not preregistered as run. Treat them as exploratory: their p-values are not corrected and don't test the hypotheses."))
		var items []string
		for i := len(expl) - 1; i >= 0; i-- {
			r := expl[i]
			it := st.bold(t("Exploratory.")) + " " + t(strings.TrimSuffix(strings.TrimSpace(r.Text), ".")) + " (" + link(&r)
			if len(r.Notes) > 0 {
				it += t(". " + strings.TrimSuffix(strings.Join(r.Notes, " "), "."))
			}
			items = append(items, it+").")
		}
		b.WriteString(st.list(items))
	}
	c := rep.Counts
	b.WriteString(st.section(2, "Analyses on record"))
	tail := fmt.Sprintf("Analyses run in all: %d. Of these, %d confirmatory, %s, %d exploratory and %d set aside",
		c["all"], c["confirmatory"], pluralOf(c["interim"], "interim look", "interim looks"), c["exploratory"], c["dropped"])
	if c["deleted"] > 0 {
		tail += fmt.Sprintf(", and %d deleted from the tracking store", c["deleted"])
	}
	w("%s\n", t(tail+". The full ledger is in the app's Report tab and the project's MLflow store."))
	return b.String()
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func pluralOf(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}
