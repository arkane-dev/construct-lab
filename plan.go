package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// The analysis plan: hypotheses, tests and rules, written before the data is analysed.
//
// The plan lives in analysis/plan.toml, readable and editable by hand. Locking it writes a
// record to analysis/locks/vN.json (the plan's SHA-256, the time, the state of data/), a
// readable copy to analysis/prereg-vN.md, commits them, and tags the commit prereg-vN. The
// tag is pushed upstream so someone other than the author holds it. A locked plan can still
// change: the next lock is an amendment, with a reason, and every version stays in git.

const (
	planFile  = "analysis/plan.toml"
	locksDir  = "analysis/locks"
	tagPrefix = "prereg-v"
)

type Plan struct {
	Study       Study        `toml:"study" json:"study"`
	Hypotheses  []Hypothesis `toml:"hypotheses" json:"hypotheses"`
	Sample      Sample       `toml:"sample" json:"sample"`
	Analysis    AnalysisPlan `toml:"analysis" json:"analysis"`
	Exploratory string       `toml:"exploratory" json:"exploratory"` // analyses planned as exploratory
	Other       string       `toml:"other" json:"other"`
}

type Study struct {
	Title    string `toml:"title" json:"title"`
	Question string `toml:"question" json:"question"`
	// Design: the conditions, and how units (people, seeds, tasks) are assigned to them.
	Design string `toml:"design" json:"design"`
	// DataStatus: "none" (no data yet), "unseen" (collected, not looked at) or "seen".
	DataStatus string `toml:"data_status" json:"dataStatus"`
	DataNote   string `toml:"data_note" json:"dataNote"`
}

type Hypothesis struct {
	ID         string   `toml:"id" json:"id"`
	Statement  string   `toml:"statement" json:"statement"`
	Outcome    string   `toml:"outcome" json:"outcome"`       // the dependent variable
	Predictors []string `toml:"predictors" json:"predictors"` // grouping or predictor variables
	Test       string   `toml:"test" json:"test"`             // an id from testCatalog
	// Sided: "two-sided", "greater" or "less", as scipy and pingouin name them.
	Sided string  `toml:"sided" json:"sided"`
	Alpha float64 `toml:"alpha" json:"alpha"`
	// SESOI: the smallest effect size of interest, in the test's effect size (Effect).
	SESOI float64 `toml:"sesoi" json:"sesoi"`
	// Framework: "frequentist", "bayesian" or "both".
	Framework string `toml:"framework" json:"framework"`
	// Bayesian: the prior's scale (Cauchy r for t-tests, as in JASP) and the Bayes factor
	// that counts as evidence: BF10 above it for H1, below 1/it for H0.
	PriorScale  float64 `toml:"prior_scale" json:"priorScale"`
	BFThreshold float64 `toml:"bf_threshold" json:"bfThreshold"`
	// The rest of the test's spec, so the Report can match a run to the hypothesis exactly.
	// Left out of plan.toml when empty, so plans locked before these fields keep their hash.
	Dataset    string         `toml:"dataset,omitempty" json:"dataset"` // a recipe in analysis/datasets/
	Covariates []string       `toml:"covariates,omitempty" json:"covariates"`
	Subject    string         `toml:"subject,omitempty" json:"subject"`
	Options    map[string]any `toml:"options,omitempty" json:"options"` // as the test's options, such as the group order
}

type Sample struct {
	N         int    `toml:"n" json:"n"`
	Unit      string `toml:"unit" json:"unit"` // participants, seeds, runs, repositories
	PerGroup  bool   `toml:"per_group" json:"perGroup"`
	Rationale string `toml:"rationale" json:"rationale"` // power analysis or resource limit
	// Stopping: when collection stops. MaxN caps a sequential design.
	Stopping string `toml:"stopping" json:"stopping"`
	MaxN     int    `toml:"max_n" json:"maxN"`
	// Spending: looks before the planned size, with alpha spent by a Lan-DeMets function:
	// "obf" or "pocock". "" means one look at the planned size. Left out when empty, so older
	// plans keep their hash.
	Spending string `toml:"spending,omitempty" json:"spending"`
}

type AnalysisPlan struct {
	Exclusions  string `toml:"exclusions" json:"exclusions"`
	Missing     string `toml:"missing" json:"missing"`
	Assumptions string `toml:"assumptions" json:"assumptions"` // what happens when a check fails
	// Correction across the confirmatory tests: "holm", "bonferroni", "fdr_bh" or "none".
	Correction string `toml:"correction" json:"correction"`
	// Blind: variables whose values are shuffled across rows in every view and analysis until
	// the plan is first locked, such as the condition. Left out when empty.
	Blind []string `toml:"blind,omitempty" json:"blind"`
}

// blindSpec is what the service needs to blind the data: the plan's blind variables and a seed
// fixed for the project, while no lock exists. nil when nothing is blinded.
func blindSpec(dir string) map[string]any {
	st, err := planState(dir)
	if err != nil || len(st.Locks) > 0 || len(st.Plan.Analysis.Blind) == 0 {
		return nil
	}
	seed := 0
	if m, err := readMeta(dir); err == nil {
		n, _ := strconv.ParseInt(sha([]byte(m.ID + "|blind"))[:6], 16, 64)
		seed = int(n)
	}
	return map[string]any{"variables": st.Plan.Analysis.Blind, "seed": seed}
}

// TestInfo describes a test the plan can name. Effect is the effect size its SESOI is in.
// Power is the power calculation that fits it, "" for none.
type TestInfo struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Family string `json:"family"`
	Effect string `json:"effect"`
	Power  string `json:"power"`
	Bayes  bool   `json:"bayes"`
	Groups int    `json:"groups"` // 2 for two-group tests, 0 if not fixed
	// What the Tests tab asks for. Filled from testRoles and testOptions.
	Roles   []TestRole   `json:"roles"`
	Options []TestOption `json:"options"`
}

// TestRole is a variable a test needs. Key is the spec field it fills: outcome, predictors,
// covariates or subject. Level is the measurement level to suggest (scale, nominal or "").
type TestRole struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Many  bool   `json:"many"`
	Level string `json:"level"`
}

// TestOption is a setting beyond the variables, sent in the spec's options.
type TestOption struct {
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	Kind    string   `json:"kind"` // number | text | choice | levels (comma-separated values) | proportions (a = 0.5; b = 0.5)
	Default string   `json:"default"`
	Choices []string `json:"choices"`
	Hint    string   `json:"hint"`
}

func role(key, label, level string) TestRole { return TestRole{Key: key, Label: label, Level: level} }
func roles(key, label, level string) TestRole {
	return TestRole{Key: key, Label: label, Level: level, Many: true}
}

var (
	optLevels  = TestOption{Key: "levels", Label: "Groups to compare", Kind: "levels", Hint: "Two values of the group variable, comma-separated. Empty if it has exactly two and the test is two-sided. One-sided: the group expected higher (greater) or lower (less) goes first."}
	optBound   = TestOption{Key: "bound", Label: "Equivalence bound", Kind: "number", Hint: "The smallest effect of interest, as ± this value."}
	optBoundTp = TestOption{Key: "bound_type", Label: "Bound in", Kind: "choice", Default: "d", Choices: []string{"d", "raw"}, Hint: "d: standardised. raw: the outcome's units."}
	optSuccess = TestOption{Key: "success", Label: "Value that counts as a success", Kind: "text", Hint: "Empty takes the last of two values."}
)

var testRoles = map[string][]TestRole{
	"ttest_one":       {role("outcome", "Variable", "scale")},
	"ttest_paired":    {role("outcome", "First measure", "scale"), role("predictors", "Second measure", "scale")},
	"ttest_ind":       {role("outcome", "Outcome", "scale"), role("predictors", "Group", "nominal")},
	"anova_oneway":    {role("outcome", "Outcome", "scale"), role("predictors", "Group", "nominal")},
	"anova_factorial": {role("outcome", "Outcome", "scale"), roles("predictors", "Factors", "nominal")},
	"rm_anova":        {role("outcome", "Outcome", "scale"), role("predictors", "Condition (within subjects)", "nominal"), role("subject", "Subject id", "")},
	"ancova":          {role("outcome", "Outcome", "scale"), role("predictors", "Group", "nominal"), roles("covariates", "Covariates", "scale")},
	"mwu":             {role("outcome", "Outcome", ""), role("predictors", "Group", "nominal")},
	"wilcoxon":        {role("outcome", "First measure", ""), role("predictors", "Second measure", "")},
	"kruskal":         {role("outcome", "Outcome", ""), role("predictors", "Group", "nominal")},
	"friedman":        {role("outcome", "Outcome", ""), role("predictors", "Condition (within subjects)", "nominal"), role("subject", "Subject id", "")},
	"chi2_indep":      {role("outcome", "Row variable", "nominal"), role("predictors", "Column variable", "nominal")},
	"chi2_gof":        {role("outcome", "Variable", "nominal")},
	"fisher":          {role("outcome", "Row variable (two values)", "nominal"), role("predictors", "Column variable (two values)", "nominal")},
	"mcnemar":         {role("outcome", "Before (two values)", "nominal"), role("predictors", "After (two values)", "nominal")},
	"binom":           {role("outcome", "Variable", "nominal")},
	"pearson":         {role("outcome", "Variable 1", "scale"), role("predictors", "Variable 2", "scale")},
	"spearman":        {role("outcome", "Variable 1", ""), role("predictors", "Variable 2", "")},
	"kendall":         {role("outcome", "Variable 1", ""), role("predictors", "Variable 2", "")},
	"partial_corr":    {role("outcome", "Variable 1", "scale"), role("predictors", "Variable 2", "scale"), roles("covariates", "Control for", "scale")},
	"linreg":          {role("outcome", "Outcome", "scale"), roles("predictors", "Predictors", "")},
	"lmm":             {role("outcome", "Outcome", "scale"), roles("predictors", "Fixed predictors (the first is tested)", ""), role("subject", "Group, such as the subject id", "")},
	"logreg":          {role("outcome", "Outcome (two values)", "nominal"), roles("predictors", "Predictors", "")},
	"tost_ind":        {role("outcome", "Outcome", "scale"), role("predictors", "Group", "nominal")},
	"tost_paired":     {role("outcome", "First measure", "scale"), role("predictors", "Second measure", "scale")},
	"cv_ttest":        {role("outcome", "Score", "scale"), role("predictors", "Model", "nominal"), role("subject", "Fold or seed", "")},
	"bootstrap":       {role("outcome", "Outcome", "scale"), role("predictors", "Group", "nominal")},
	"cronbach":        {roles("predictors", "Items", "")},
	"kappa":           {role("outcome", "Rater 1", "nominal"), role("predictors", "Rater 2", "nominal")},
}

var testOptions = map[string][]TestOption{
	"ttest_one":       {{Key: "mu", Label: "Test value", Kind: "number", Default: "0", Hint: "The mean under the null hypothesis."}},
	"ttest_ind":       {optLevels},
	"anova_oneway":    {{Key: "posthoc", Label: "Post hoc tests", Kind: "choice", Default: "games-howell", Choices: []string{"games-howell", "tukey", "none"}, Hint: "Games-Howell doesn't assume equal variances."}},
	"anova_factorial": {{Key: "ss_type", Label: "Sums of squares", Kind: "choice", Default: "3", Choices: []string{"3", "2"}, Hint: "Type 3, as SPSS. They agree when the design is balanced."}},
	"mwu":             {optLevels},
	"chi2_gof":        {{Key: "expected", Label: "Expected proportions", Kind: "proportions", Hint: "Such as a = 0.5; b = 0.3; c = 0.2. Empty means equal."}},
	"binom":           {optSuccess, {Key: "p0", Label: "Proportion under the null", Kind: "number", Default: "0.5"}},
	"logreg":          {optSuccess},
	"lmm":             {{Key: "slope", Label: "Random slope for", Kind: "text", Hint: "A numeric fixed predictor whose effect may differ by group, such as time. Empty for random intercepts only."}},
	"tost_ind":        {optBound, optBoundTp, optLevels},
	"tost_paired":     {optBound, optBoundTp},
	"cv_ttest":        {{Key: "test_ratio", Label: "Test / training size", Kind: "number", Hint: "0.25 for 5-fold cross-validation (one part tested, four trained)."}, optLevels},
	"bootstrap":       {{Key: "n_boot", Label: "Resamples", Kind: "number", Default: "10000"}, {Key: "seed", Label: "Seed", Kind: "number", Default: "1"}, optLevels},
}

func init() {
	for i := range testCatalog {
		t := &testCatalog[i]
		t.Roles = testRoles[t.ID]
		t.Options = testOptions[t.ID]
		if t.Options == nil {
			t.Options = []TestOption{}
		}
	}
}

var testCatalog = []TestInfo{
	{"ttest_one", "One-sample t-test", "Compare means", "d", "ttest_one", true, 0, nil, nil},
	{"ttest_paired", "Paired t-test", "Compare means", "d", "ttest_paired", true, 0, nil, nil},
	{"ttest_ind", "Independent t-test (Welch)", "Compare means", "d", "ttest_ind", true, 2, nil, nil},
	{"anova_oneway", "One-way ANOVA (Welch)", "Compare means", "eta2", "anova", true, 0, nil, nil},
	{"anova_factorial", "Factorial ANOVA", "Compare means", "eta2", "", true, 0, nil, nil},
	{"rm_anova", "Repeated-measures ANOVA", "Compare means", "eta2", "rm_anova", true, 0, nil, nil},
	{"ancova", "ANCOVA", "Compare means", "eta2", "", true, 0, nil, nil},
	{"mwu", "Mann-Whitney U", "Non-parametric", "d", "mwu", false, 2, nil, nil},
	{"wilcoxon", "Wilcoxon signed-rank", "Non-parametric", "d", "wilcoxon", false, 0, nil, nil},
	{"kruskal", "Kruskal-Wallis", "Non-parametric", "eta2", "kruskal", false, 0, nil, nil},
	{"friedman", "Friedman", "Non-parametric", "w_kendall", "", false, 0, nil, nil},
	{"chi2_indep", "Chi-square test of independence", "Categorical", "w", "chi2", true, 0, nil, nil},
	{"chi2_gof", "Chi-square goodness of fit", "Categorical", "w", "chi2", false, 0, nil, nil},
	{"fisher", "Fisher's exact test", "Categorical", "or", "", false, 2, nil, nil},
	{"mcnemar", "McNemar test", "Categorical", "or", "", false, 2, nil, nil},
	{"binom", "Binomial test", "Categorical", "h", "", true, 0, nil, nil},
	{"pearson", "Pearson correlation", "Correlation", "r", "corr", true, 0, nil, nil},
	{"spearman", "Spearman correlation", "Correlation", "r", "corr", false, 0, nil, nil},
	{"kendall", "Kendall correlation", "Correlation", "r", "", false, 0, nil, nil},
	{"partial_corr", "Partial correlation", "Correlation", "r", "", false, 0, nil, nil},
	{"linreg", "Linear regression", "Regression", "f2", "linreg", true, 0, nil, nil},
	{"lmm", "Linear mixed model", "Regression", "b", "", false, 0, nil, nil},
	{"logreg", "Logistic regression", "Regression", "or", "", false, 0, nil, nil},
	{"tost_ind", "Equivalence test (TOST), two groups", "Equivalence", "d", "", false, 2, nil, nil},
	{"tost_paired", "Equivalence test (TOST), paired", "Equivalence", "d", "", false, 0, nil, nil},
	{"cv_ttest", "Corrected resampled t-test (cross-validation)", "Comparing models", "d", "", false, 2, nil, nil},
	{"bootstrap", "Bootstrap CI of a difference", "Comparing models", "d", "", false, 2, nil, nil},
	{"cronbach", "Cronbach's alpha", "Reliability", "alpha", "", false, 0, nil, nil},
	{"kappa", "Cohen's kappa", "Reliability", "kappa", "", false, 0, nil, nil},
}

func testInfo(id string) (TestInfo, bool) {
	for _, t := range testCatalog {
		if t.ID == id {
			return t, true
		}
	}
	return TestInfo{}, false
}

// TestCatalog lists the tests a plan can name.
func (a *App) TestCatalog() []TestInfo { return testCatalog }

// newPlan is a fresh plan: one empty hypothesis, with the defaults filled in.
func newPlan(title string) Plan {
	return Plan{
		Study:      Study{Title: title, DataStatus: "none"},
		Hypotheses: []Hypothesis{newHypothesis("H1")},
		Analysis:   AnalysisPlan{Correction: "holm"},
	}
}

func newHypothesis(id string) Hypothesis {
	return Hypothesis{ID: id, Test: "ttest_ind", Sided: "two-sided", Alpha: 0.05, Framework: "frequentist", PriorScale: 0.707, BFThreshold: 10}
}

// planText is the plan as TOML. Its SHA-256 is what a lock records.
func planText(p Plan) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString("# The analysis plan. The Analysis view edits it, and so can you. Locking commits it and\n# tags the commit prereg-vN. Changes after a lock become the next version, with a reason.\n\n")
	if err := toml.NewEncoder(&b).Encode(p); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func sha(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// PlanState is what the Plan tab shows: the plan, its locks, and how it stands against the last.
type PlanState struct {
	Plan   Plan   `json:"plan"`
	Exists bool   `json:"exists"` // analysis/plan.toml is there
	Error  string `json:"error"`  // the file doesn't parse; Plan is the default
	Hash   string `json:"hash"`
	Locks  []Lock `json:"locks"` // oldest first
	// Changed: the plan differs from the last lock, so the next lock is an amendment.
	Changed  bool     `json:"changed"`
	Problems []string `json:"problems"` // what stops a lock
	// DataSince: data files changed, added or removed since the last lock.
	DataSince []string `json:"dataSince"`
	Upstream  string   `json:"upstream"` // the remote a lock pushes to, "" for none
}

// Lock is one locked version of the plan, as analysis/locks/vN.json stores it.
type Lock struct {
	Version  int        `json:"version"`
	Time     string     `json:"time"` // RFC 3339
	Hash     string     `json:"hash"` // SHA-256 of plan.toml as locked
	Reason   string     `json:"reason,omitempty"`
	Author   string     `json:"author"`
	DataSeen string     `json:"dataSeen"` // the plan's data status at the lock
	Data     []DataFile `json:"data"`     // data/ at the lock
	// Recipes: the dataset recipes in analysis/datasets/ at the lock, so preregistered exclusions
	// are on record and steps added later show as deviations. Empty for older locks.
	Recipes []DataFile `json:"recipes,omitempty"`
	// Set from the local record, not the file: whether the tag reached the upstream.
	Tag      string `json:"tag"`
	Pushed   string `json:"pushed,omitempty"` // RFC 3339, "" if not yet
	PushedTo string `json:"pushedTo,omitempty"`
	PushErr  string `json:"pushErr,omitempty"`
	OSFURL   string `json:"osfUrl,omitempty"`   // the OSF draft registration made from it
	CopiedTo string `json:"copiedTo,omitempty"` // the folder holding a copy of its data
	Copied   string `json:"copied,omitempty"`   // RFC 3339, when the copy finished
	CopyErr  string `json:"copyErr,omitempty"`
	OTS      string `json:"ots,omitempty"` // the OpenTimestamps proof beside the record, "" if none
}

// PlanState reads the plan and its locks.
func (a *App) PlanState(root string) (PlanState, error) {
	p, err := readProject(root)
	if err != nil {
		return PlanState{}, err
	}
	return planState(p.Path)
}

func planState(dir string) (PlanState, error) {
	st := PlanState{Plan: newPlan(""), Locks: []Lock{}, Problems: []string{}, DataSince: []string{}}
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(planFile)))
	switch {
	case errors.Is(err, os.ErrNotExist):
		if m, err := readMeta(dir); err == nil {
			st.Plan.Study.Title = m.Name
		}
	case err != nil:
		return st, err
	default:
		st.Exists = true
		st.Hash = sha(b)
		var p Plan
		if _, err := toml.Decode(string(b), &p); err != nil {
			st.Error = fmt.Sprintf("analysis/plan.toml doesn't parse: %v", err)
		} else {
			st.Plan = p
		}
	}
	if st.Plan.Hypotheses == nil {
		st.Plan.Hypotheses = []Hypothesis{}
	}
	locks, err := readLocks(dir)
	if err != nil {
		return st, err
	}
	st.Locks = locks
	if n := len(locks); n > 0 {
		st.Changed = st.Exists && st.Hash != locks[n-1].Hash
		if now, err := dataManifest(dir); err == nil {
			ch, add, rm := diffData(locks[n-1].Data, now)
			for _, f := range ch {
				st.DataSince = append(st.DataSince, "changed: "+f)
			}
			for _, f := range add {
				st.DataSince = append(st.DataSince, "added: "+f)
			}
			for _, f := range rm {
				st.DataSince = append(st.DataSince, "removed: "+f)
			}
		}
	}
	if st.Error != "" {
		st.Problems = append(st.Problems, st.Error)
	} else {
		st.Problems = append(st.Problems, checkPlan(st.Plan)...)
		st.Problems = append(st.Problems, checkDatasets(dir, st.Plan)...)
		if st.Plan.Study.DataStatus == "none" {
			if files, err := dataManifest(dir); err == nil && len(files) > 0 {
				st.Problems = append(st.Problems, fmt.Sprintf("The plan says no data has been collected, but data/ has %s. Say what data exists.", plural(len(files), "file")))
			}
		}
	}
	if info, err := readGit(dir); err == nil && info.URL != "" {
		st.Upstream = info.Remote
	}
	return st, nil
}

// checkDatasets: when the project has datasets, each hypothesis names one that exists, so its
// exclusions are locked with the plan and checked when it runs.
func checkDatasets(dir string, p Plan) []string {
	have := map[string]bool{}
	files, _ := filepath.Glob(filepath.Join(dir, filepath.FromSlash(datasetDir), "*.toml"))
	for _, f := range files {
		have[strings.TrimSuffix(filepath.Base(f), ".toml")] = true
	}
	var out []string
	for i, h := range p.Hypotheses {
		name := h.ID
		if name == "" {
			name = fmt.Sprintf("Hypothesis %d", i+1)
		}
		switch {
		case h.Dataset == "" && len(have) > 0:
			out = append(out, fmt.Sprintf("%s: name its dataset, so its exclusions are locked with the plan.", name))
		case h.Dataset != "" && !have[h.Dataset]:
			out = append(out, fmt.Sprintf("%s: there is no dataset called %s.", name, h.Dataset))
		}
	}
	return out
}

func readMeta(dir string) (ProjectMeta, error) {
	var m ProjectMeta
	_, err := toml.DecodeFile(filepath.Join(dir, projectFile), &m)
	return m, err
}

// SavePlan writes the plan to analysis/plan.toml.
func (a *App) SavePlan(root string, p Plan) (PlanState, error) {
	pr, err := readProject(root)
	if err != nil {
		return PlanState{}, err
	}
	b, err := planText(p)
	if err != nil {
		return PlanState{}, err
	}
	path := filepath.Join(pr.Path, filepath.FromSlash(planFile))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return PlanState{}, err
	}
	if err := writeAtomic(path, b); err != nil {
		return PlanState{}, err
	}
	return planState(pr.Path)
}

func writeAtomic(path string, b []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// checkPlan lists what must be filled in before a lock. Each line is a sentence for the panel.
func checkPlan(p Plan) []string {
	var out []string
	add := func(f string, a ...any) { out = append(out, fmt.Sprintf(f, a...)) }
	if strings.TrimSpace(p.Study.Title) == "" {
		add("Give the study a title.")
	}
	if strings.TrimSpace(p.Study.Question) == "" {
		add("Say what question the study asks.")
	}
	switch p.Study.DataStatus {
	case "none", "unseen":
	case "seen":
		if strings.TrimSpace(p.Study.DataNote) == "" {
			add("The data has been looked at: say what was seen, and by whom.")
		}
	default:
		add("Say whether any data exists yet.")
	}
	if len(p.Hypotheses) == 0 {
		add("Add at least one hypothesis.")
	}
	ids := map[string]bool{}
	for i, h := range p.Hypotheses {
		name := h.ID
		if strings.TrimSpace(name) == "" {
			name = fmt.Sprintf("Hypothesis %d", i+1)
			add("%s needs an id, such as H%d.", name, i+1)
		} else if ids[name] {
			add("Two hypotheses are called %s.", name)
		}
		ids[name] = true
		if strings.TrimSpace(h.Statement) == "" {
			add("%s: state the hypothesis.", name)
		}
		if strings.TrimSpace(h.Outcome) == "" {
			add("%s: name the outcome variable.", name)
		}
		t, ok := testInfo(h.Test)
		if !ok {
			add("%s: pick a test.", name)
		}
		switch h.Sided {
		case "two-sided", "greater", "less":
		default:
			add("%s: say whether the test is two-sided or one-sided.", name)
		}
		switch h.Framework {
		case "frequentist", "both", "bayesian":
		default:
			add("%s: pick frequentist, Bayesian or both.", name)
		}
		if h.Framework != "bayesian" && !(h.Alpha > 0 && h.Alpha < 1) {
			add("%s: alpha must be between 0 and 1.", name)
		}
		if h.Framework != "frequentist" {
			if ok && !t.Bayes {
				add("%s: the %s has no Bayesian version here. Pick frequentist, or another test.", name, t.Name)
			}
			if !(h.PriorScale > 0) {
				add("%s: give the prior's scale.", name)
			}
			if !(h.BFThreshold > 1) {
				add("%s: the Bayes factor threshold must be above 1.", name)
			}
		}
		if !(h.SESOI > 0) {
			add("%s: give the smallest effect size of interest.", name)
		}
		for _, r := range t.Roles {
			if r.Key == "subject" && strings.TrimSpace(h.Subject) == "" {
				add("%s: name the %s variable.", name, strings.ToLower(r.Label))
			}
			if r.Key == "covariates" && len(h.Covariates) == 0 {
				add("%s: name the %s.", name, strings.ToLower(r.Label))
			}
		}
		if twoGroup[h.Test] && h.Sided != "two-sided" && h.Sided != "" && len(optionList(h.Options["levels"])) != 2 {
			add("%s: a one-sided test needs the groups in order. Give the two groups, the one expected %s first.", name, map[bool]string{true: "higher", false: "lower"}[h.Sided == "greater"])
		}
	}
	if p.Sample.N <= 0 {
		add("Give the planned sample size.")
	}
	if strings.TrimSpace(p.Sample.Rationale) == "" {
		add("Say how the sample size was chosen: a power analysis, or a limit.")
	}
	if strings.TrimSpace(p.Sample.Stopping) == "" {
		add("Say when data collection stops.")
	}
	if _, ok := spendingName[p.Sample.Spending]; p.Sample.Spending != "" && !ok {
		add("Sample: %q isn't a spending function here. Pick O'Brien-Fleming-type or Pocock-type.", p.Sample.Spending)
	}
	if p.Sample.Spending != "" && p.Sample.N <= 0 {
		add("Sample: alpha spending needs the planned sample size, since each look's share depends on how much of it is in.")
	}
	if p.Sample.MaxN != 0 && p.Sample.MaxN < p.Sample.N {
		add("The maximum sample size is below the planned one.")
	}
	if strings.TrimSpace(p.Analysis.Exclusions) == "" {
		add("Say which data will be excluded, or write \"none\".")
	}
	if strings.TrimSpace(p.Analysis.Missing) == "" {
		add("Say how missing data is handled.")
	}
	switch p.Analysis.Correction {
	case "holm", "bonferroni", "fdr_bh", "none":
	default:
		add("Pick a correction for multiple tests.")
	}
	return out
}

func readLocks(dir string) ([]Lock, error) {
	entries, err := os.ReadDir(filepath.Join(dir, filepath.FromSlash(locksDir)))
	if errors.Is(err, os.ErrNotExist) {
		return []Lock{}, nil
	}
	if err != nil {
		return nil, err
	}
	local := readLockStatus(dir)
	out := []Lock{}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "v") || !strings.HasSuffix(name, ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(locksDir), name))
		if err != nil {
			return nil, err
		}
		var l Lock
		if err := json.Unmarshal(b, &l); err != nil {
			return nil, fmt.Errorf("%s/%s: %w", locksDir, name, err)
		}
		l.Tag = tagPrefix + strconv.Itoa(l.Version)
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(locksDir), name+".ots")); err == nil {
			l.OTS = locksDir + "/" + name + ".ots"
		}
		if s, ok := local[l.Tag]; ok {
			l.Pushed, l.PushedTo, l.PushErr, l.OSFURL = s.Pushed, s.PushedTo, s.PushErr, s.OSFURL
			l.CopiedTo, l.Copied, l.CopyErr = s.CopiedTo, s.Copied, s.CopyErr
		}
		if l.Data == nil {
			l.Data = []DataFile{}
		}
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out, nil
}

// Whether each tag reached the upstream is local knowledge, so it's kept in .git, out of the
// work tree and out of the commits.
type lockStatus struct {
	Pushed   string `json:"pushed,omitempty"`
	PushedTo string `json:"pushedTo,omitempty"`
	PushErr  string `json:"pushErr,omitempty"`
	OSFDraft string `json:"osfDraft,omitempty"`
	OSFURL   string `json:"osfUrl,omitempty"`
	// Data copies: where they went, when they finished, and what went wrong.
	CopiedTo    string `json:"copiedTo,omitempty"`
	Copied      string `json:"copied,omitempty"`
	CopiedFiles int    `json:"copiedFiles,omitempty"`
	CopyErr     string `json:"copyErr,omitempty"`
}

func lockStatusPath(dir string) string {
	return filepath.Join(projectStateDir(dir), "prereg.json")
}

func readLockStatus(dir string) map[string]lockStatus {
	m := map[string]lockStatus{}
	if b, err := os.ReadFile(lockStatusPath(dir)); err == nil {
		json.Unmarshal(b, &m)
	}
	return m
}

func writeLockStatus(dir, tag string, s lockStatus) {
	m := readLockStatus(dir)
	m[tag] = s
	b, _ := json.MarshalIndent(m, "", "  ")
	os.MkdirAll(filepath.Dir(lockStatusPath(dir)), 0o755)
	os.WriteFile(lockStatusPath(dir), b, 0o644)
}

// LockPlan locks the plan as the next version: it writes the lock record and a readable copy,
// commits them with the plan, tags the commit, and pushes the tag if push is set and there's
// an upstream. A lock after the first needs a reason. A failed push leaves the lock in place,
// to push again later.
func (a *App) LockPlan(root, reason string, push bool) (PlanState, error) {
	pr, err := readProject(root)
	if err != nil {
		return PlanState{}, err
	}
	dir := pr.Path
	st, err := planState(dir)
	if err != nil {
		return st, err
	}
	reason = strings.TrimSpace(reason)
	switch {
	case !st.Exists:
		return st, errors.New("there's no plan to lock yet")
	case len(st.Problems) > 0:
		return st, fmt.Errorf("the plan isn't ready: %s", strings.Join(st.Problems, " "))
	case len(st.Locks) > 0 && !st.Changed:
		return st, fmt.Errorf("nothing has changed since %s", st.Locks[len(st.Locks)-1].Tag)
	case len(st.Locks) > 0 && reason == "":
		return st, errors.New("say why the plan changed. An amendment needs a reason")
	}
	repo, err := git.PlainOpen(dir)
	if err != nil {
		return st, errors.New("locking needs a git repo. Make one on the Project page")
	}
	data, err := dataManifest(dir)
	if err != nil {
		return st, fmt.Errorf("reading data/: %w", err)
	}
	recipes, err := recipeManifest(dir)
	if err != nil {
		return st, fmt.Errorf("reading %s: %w", datasetDir, err)
	}
	who := identity()
	l := Lock{
		Version: len(st.Locks) + 1, Time: time.Now().UTC().Format(time.RFC3339), Hash: st.Hash,
		Reason: reason, Author: who.Name, DataSeen: st.Plan.Study.DataStatus, Data: data, Recipes: recipes,
	}
	l.Tag = tagPrefix + strconv.Itoa(l.Version)
	if _, err := repo.Tag(l.Tag); err == nil {
		return st, fmt.Errorf("the tag %s exists already, but no lock record does. Remove the tag with git, or restore %s/v%d.json", l.Tag, locksDir, l.Version)
	}
	rec, _ := json.MarshalIndent(struct {
		Version  int        `json:"version"`
		Time     string     `json:"time"`
		Hash     string     `json:"hash"`
		Reason   string     `json:"reason,omitempty"`
		Author   string     `json:"author"`
		DataSeen string     `json:"dataSeen"`
		Data     []DataFile `json:"data"`
		Recipes  []DataFile `json:"recipes,omitempty"`
	}{l.Version, l.Time, l.Hash, l.Reason, l.Author, l.DataSeen, l.Data, l.Recipes}, "", "  ")
	lockPath := fmt.Sprintf("%s/v%d.json", locksDir, l.Version)
	mdPath := fmt.Sprintf("analysis/prereg-v%d.md", l.Version)
	var prev *Plan
	if n := len(st.Locks); n > 0 {
		if p, err := planAt(repo, st.Locks[n-1].Tag); err == nil {
			prev = &p
		}
	}
	md := planMarkdown(st.Plan, l, prev)
	for path, b := range map[string][]byte{lockPath: append(rec, '\n'), mdPath: []byte(md)} {
		full := filepath.Join(dir, filepath.FromSlash(path))
		os.MkdirAll(filepath.Dir(full), 0o755)
		if err := writeAtomic(full, b); err != nil {
			return st, err
		}
	}
	wt, err := repo.Worktree()
	if err != nil {
		return st, err
	}
	paths := []string{planFile, lockPath, mdPath}
	for _, r := range recipes {
		paths = append(paths, r.Path)
	}
	for _, path := range paths {
		if _, err := wt.Add(path); err != nil {
			return st, fmt.Errorf("adding %s: %w", path, err)
		}
	}
	msg := fmt.Sprintf("Lock the analysis plan as %s", l.Tag)
	if l.Reason != "" {
		msg += "\n\nAmendment: " + l.Reason
	}
	commit, err := wt.Commit(msg, &git.CommitOptions{Author: &who})
	if err != nil {
		return st, fmt.Errorf("committing the lock: %w", err)
	}
	if _, err := repo.CreateTag(l.Tag, commit, &git.CreateTagOptions{Tagger: &who, Message: tagMessage(l)}); err != nil {
		return st, fmt.Errorf("tagging: %w", err)
	}
	// A copy of the data, if this project keeps them. A failed copy doesn't undo the lock: the
	// hashes are the record. The panel shows what went wrong and offers to try again.
	if cs := readCopySettings(dir); cs.Kind == "local" {
		recordCopy(dir, l, cs.Folder)
	}
	if push && st.Upstream != "" {
		a.pushLock(dir, l.Tag)
	}
	return planState(dir)
}

func tagMessage(l Lock) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Analysis plan, version %d\n\n", l.Version)
	fmt.Fprintf(&b, "analysis/plan.toml SHA-256: %s\n", l.Hash)
	fmt.Fprintf(&b, "Locked: %s by %s\n", l.Time, l.Author)
	fmt.Fprintf(&b, "Data at lock: %s\n", dataSummary(l.Data))
	if l.Reason != "" {
		fmt.Fprintf(&b, "Amendment: %s\n", l.Reason)
	}
	return b.String()
}

func dataSummary(files []DataFile) string {
	if len(files) == 0 {
		return "none in data/"
	}
	var size int64
	for _, f := range files {
		size += f.Size
	}
	return fmt.Sprintf("%s in data/, %s, hashes in the lock record", plural(len(files), "file"), sizeText(size))
}

// PushPlanLock pushes a lock's tag upstream, for a lock whose push failed or was skipped.
func (a *App) PushPlanLock(root, tag string) (PlanState, error) {
	pr, err := readProject(root)
	if err != nil {
		return PlanState{}, err
	}
	if err := a.pushLock(pr.Path, tag); err != nil {
		st, _ := planState(pr.Path)
		return st, err
	}
	return planState(pr.Path)
}

func (a *App) pushLock(dir, tag string) error {
	info, err := readGit(dir)
	if err == nil && info.URL == "" {
		err = errors.New("set the upstream first, on the Project page")
	}
	if err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
		defer cancel()
		ref := "refs/tags/" + tag
		tok := a.tokenFor(info.URL)
		if useGitCLI() {
			err = cliPush(ctx, dir, info, ref+":"+ref, tok)
		} else {
			err = goPush(ctx, dir, info, ref+":"+ref, tok)
		}
	}
	s := readLockStatus(dir)[tag]
	if err != nil {
		s.PushErr = sentence(err)
		writeLockStatus(dir, tag, s)
		return err
	}
	s.Pushed, s.PushedTo, s.PushErr = time.Now().UTC().Format(time.RFC3339), info.URL, ""
	writeLockStatus(dir, tag, s)
	return nil
}

func sentence(err error) string {
	s := strings.TrimSpace(err.Error())
	if s == "" {
		return s
	}
	s = strings.ToUpper(s[:1]) + s[1:]
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return s
}

// planAt reads plan.toml as it was at a tag.
func planAt(repo *git.Repository, tag string) (Plan, error) {
	text, err := fileAt(repo, tag, planFile)
	if err != nil {
		return Plan{}, err
	}
	var p Plan
	_, err = toml.Decode(text, &p)
	return p, err
}

func fileAt(repo *git.Repository, tag, path string) (string, error) {
	ref, err := repo.Tag(tag)
	if err != nil {
		return "", fmt.Errorf("no tag %s", tag)
	}
	var c *object.Commit
	if t, err := repo.TagObject(ref.Hash()); err == nil {
		c, err = t.Commit()
		if err != nil {
			return "", err
		}
	} else if c, err = repo.CommitObject(ref.Hash()); err != nil {
		return "", err
	}
	f, err := c.File(path)
	if err != nil {
		return "", err
	}
	return f.Contents()
}

// PlanChange is one field that differs between two versions of the plan.
type PlanChange struct {
	Field string `json:"field"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// PlanDiff lists what changed between a lock and the next one, or the plan as it is now when
// to is "". Fields are named as the form names them.
func (a *App) PlanDiff(root, from, to string) ([]PlanChange, error) {
	pr, err := readProject(root)
	if err != nil {
		return nil, err
	}
	repo, err := git.PlainOpen(pr.Path)
	if err != nil {
		return nil, err
	}
	old, err := planAt(repo, from)
	if err != nil {
		return nil, err
	}
	var now Plan
	if to == "" {
		st, err := planState(pr.Path)
		if err != nil {
			return nil, err
		}
		now = st.Plan
	} else if now, err = planAt(repo, to); err != nil {
		return nil, err
	}
	return diffPlans(old, now), nil
}

func diffPlans(a, b Plan) []PlanChange {
	fa, fb := planFields(a), planFields(b)
	keys := map[string]bool{}
	var order []string
	for _, f := range append(fa, fb...) {
		if !keys[f[0]] {
			keys[f[0]] = true
			order = append(order, f[0])
		}
	}
	get := func(fs [][2]string, k string) string {
		for _, f := range fs {
			if f[0] == k {
				return f[1]
			}
		}
		return ""
	}
	out := []PlanChange{}
	for _, k := range order {
		if x, y := get(fa, k), get(fb, k); x != y {
			out = append(out, PlanChange{k, x, y})
		}
	}
	return out
}

// planFields flattens a plan into labelled values, in form order. Hypotheses are keyed by id,
// so reordering them isn't a change.
func planFields(p Plan) [][2]string {
	num := func(f float64) string {
		if f == 0 {
			return ""
		}
		return strconv.FormatFloat(f, 'g', -1, 64)
	}
	n := func(i int) string {
		if i == 0 {
			return ""
		}
		return strconv.Itoa(i)
	}
	f := [][2]string{
		{"Title", p.Study.Title}, {"Question", p.Study.Question}, {"Design", p.Study.Design},
		{"Data so far", dataStatusText(p.Study.DataStatus)}, {"Data note", p.Study.DataNote},
	}
	for _, h := range p.Hypotheses {
		k := h.ID + ": "
		f = append(f, [][2]string{
			{k + "statement", h.Statement}, {k + "outcome", h.Outcome}, {k + "predictors", strings.Join(h.Predictors, ", ")},
			{k + "test", testName(h.Test)}, {k + "sided", h.Sided}, {k + "alpha", num(h.Alpha)}, {k + "smallest effect of interest", num(h.SESOI)},
			{k + "framework", h.Framework}, {k + "dataset", h.Dataset}, {k + "covariates", strings.Join(h.Covariates, ", ")},
			{k + "subject", h.Subject}, {k + "options", optionsText(h.Test, h.Options)},
		}...)
		if h.Framework != "frequentist" {
			f = append(f, [2]string{k + "prior scale", num(h.PriorScale)}, [2]string{k + "Bayes factor threshold", num(h.BFThreshold)})
		}
	}
	return append(f, [][2]string{
		{"Sample size", n(p.Sample.N)}, {"Unit", p.Sample.Unit}, {"Per group", strconv.FormatBool(p.Sample.PerGroup)},
		{"Sample size rationale", p.Sample.Rationale}, {"Stopping rule", p.Sample.Stopping}, {"Maximum sample size", n(p.Sample.MaxN)},
		{"Alpha spending", spendingName[p.Sample.Spending]},
		{"Exclusions", p.Analysis.Exclusions}, {"Missing data", p.Analysis.Missing}, {"If an assumption check fails", p.Analysis.Assumptions}, {"Blind until locked", strings.Join(p.Analysis.Blind, ", ")},
		{"Correction", correctionName(p.Analysis.Correction)}, {"Exploratory analyses", p.Exploratory}, {"Other", p.Other},
	}...)
}

func testName(id string) string {
	if t, ok := testInfo(id); ok {
		return t.Name
	}
	return id
}

func dataStatusText(s string) string {
	switch s {
	case "none":
		return "No data has been collected yet."
	case "unseen":
		return "Some data exists, but nobody has looked at it yet."
	case "seen":
		return "Some data exists and has been looked at."
	}
	return s
}

func correctionName(c string) string {
	switch c {
	case "holm":
		return "Holm"
	case "bonferroni":
		return "Bonferroni"
	case "fdr_bh":
		return "Benjamini-Hochberg (false discovery rate)"
	case "none":
		return "None"
	}
	return c
}

func sidedText(s string) string {
	switch s {
	case "greater":
		return "one-sided (greater)"
	case "less":
		return "one-sided (less)"
	}
	return "two-sided"
}

var effectNames = map[string]string{
	"d": "Cohen's d", "eta2": "η²", "w": "Cohen's w", "w_kendall": "Kendall's W", "or": "odds ratio", "h": "Cohen's h",
	"r": "r", "f2": "Cohen's f²", "b": "B (the outcome's units)", "alpha": "Cronbach's α", "kappa": "κ",
}

// planMarkdown is the readable copy of a locked plan, committed beside it. prev is the last
// locked version, for the amendment's list of changes.
func planMarkdown(p Plan, l Lock, prev *Plan) string {
	var b strings.Builder
	w := func(f string, a ...any) { fmt.Fprintf(&b, f, a...) }
	para := func(label, text string) {
		if strings.TrimSpace(text) != "" {
			w("**%s.** %s\n\n", label, strings.TrimSpace(text))
		}
	}
	w("# %s\n\n", p.Study.Title)
	w("Analysis plan, version %d. Locked %s by %s.\n\n", l.Version, l.Time, l.Author)
	w("- `analysis/plan.toml` SHA-256: `%s`\n- Git tag: `%s`\n- Data at lock: %s\n", l.Hash, l.Tag, dataSummary(l.Data))
	for _, r := range l.Recipes {
		w("- Dataset recipe `%s` SHA-256: `%s`\n", r.Path, r.Hash)
	}
	if l.Reason != "" {
		w("- Amendment: %s\n", l.Reason)
	}
	w("\n")
	if prev != nil {
		if ch := diffPlans(*prev, p); len(ch) > 0 {
			w("## Changes from version %d\n\n", l.Version-1)
			for _, c := range ch {
				w("- **%s:** %s → %s\n", c.Field, orNone(c.From), orNone(c.To))
			}
			w("\n")
		}
	}
	w("## Study\n\n")
	para("Question", p.Study.Question)
	para("Design", p.Study.Design)
	para("Data so far", dataStatusText(p.Study.DataStatus)+" "+p.Study.DataNote)
	w("## Hypotheses\n\n")
	for _, h := range p.Hypotheses {
		w("### %s\n\n%s\n\n", h.ID, strings.TrimSpace(h.Statement))
		w("- Outcome: %s\n", h.Outcome)
		if len(h.Predictors) > 0 {
			w("- Predictors: %s\n", strings.Join(h.Predictors, ", "))
		}
		if len(h.Covariates) > 0 {
			w("- Covariates: %s\n", strings.Join(h.Covariates, ", "))
		}
		if h.Subject != "" {
			w("- Subject id: %s\n", h.Subject)
		}
		if h.Dataset != "" {
			w("- Dataset: %s (%s/%s.toml)\n", h.Dataset, datasetDir, h.Dataset)
		}
		w("- Test: %s, %s\n", testName(h.Test), sidedText(h.Sided))
		if o := optionsText(h.Test, h.Options); o != "" {
			w("- Options: %s\n", o)
		}
		t, _ := testInfo(h.Test)
		w("- Smallest effect size of interest: %s = %s\n", effectNames[t.Effect], strconv.FormatFloat(h.SESOI, 'g', -1, 64))
		if h.Framework != "bayesian" {
			w("- Alpha: %s\n", strconv.FormatFloat(h.Alpha, 'g', -1, 64))
		}
		if h.Framework != "frequentist" {
			w("- Bayes factor: %s. Evidence for H1 above BF₁₀ = %s, for H0 below 1/%s.\n",
				upperFirst(priorText(h.Test, h.PriorScale)), strconv.FormatFloat(h.BFThreshold, 'g', -1, 64), strconv.FormatFloat(h.BFThreshold, 'g', -1, 64))
		}
		w("\n")
	}
	w("## Sample\n\n")
	unit := p.Sample.Unit
	if unit == "" {
		unit = "units"
	}
	per := ""
	if p.Sample.PerGroup {
		per = " per group"
	}
	w("**Size.** %d %s%s.", p.Sample.N, unit, per)
	if name := spendingName[p.Sample.Spending]; name != "" {
		w(" Interim looks are allowed, with alpha spent by the %s Lan-DeMets function. Each look's boundary depends on the share of the planned sample in at that look.", name)
	}
	if p.Sample.MaxN > 0 {
		w(" At most %d.", p.Sample.MaxN)
	}
	w("\n\n")
	para("How it was chosen", p.Sample.Rationale)
	para("Stopping rule", p.Sample.Stopping)
	w("## Analysis\n\n")
	para("Exclusions", p.Analysis.Exclusions)
	para("Missing data", p.Analysis.Missing)
	para("If an assumption check fails", p.Analysis.Assumptions)
	if len(p.Hypotheses) > 1 {
		para("Correction across hypotheses", correctionName(p.Analysis.Correction))
	}
	para("Exploratory analyses", p.Exploratory)
	para("Other", p.Other)
	return strings.TrimRight(b.String(), "\n") + "\n"
}

func orNone(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}

// AsPredicted asks nine questions, and has no API. This is the plan as answers to paste in.
func (a *App) PlanAsPredicted(root string) (string, error) {
	st, err := a.PlanState(root)
	if err != nil {
		return "", err
	}
	p := st.Plan
	var hyp, dv, an strings.Builder
	for _, h := range p.Hypotheses {
		fmt.Fprintf(&hyp, "%s: %s\n", h.ID, strings.TrimSpace(h.Statement))
		fmt.Fprintf(&dv, "%s: %s\n", h.ID, h.Outcome)
		t, _ := testInfo(h.Test)
		fmt.Fprintf(&an, "%s: %s, %s", h.ID, testName(h.Test), sidedText(h.Sided))
		if h.Framework != "bayesian" {
			fmt.Fprintf(&an, ", alpha = %g", h.Alpha)
		}
		if h.Framework != "frequentist" {
			fmt.Fprintf(&an, ", Bayes factor with %s, evidence at BF10 > %g or < 1/%g", priorText(h.Test, h.PriorScale), h.BFThreshold, h.BFThreshold)
		}
		fmt.Fprintf(&an, ". Smallest effect of interest: %s = %g.\n", effectNames[t.Effect], h.SESOI)
	}
	if len(p.Hypotheses) > 1 {
		fmt.Fprintf(&an, "Correction across hypotheses: %s.\n", correctionName(p.Analysis.Correction))
	}
	if p.Analysis.Assumptions != "" {
		fmt.Fprintf(&an, "If an assumption check fails: %s\n", p.Analysis.Assumptions)
	}
	per := ""
	if p.Sample.PerGroup {
		per = " per group"
	}
	sample := fmt.Sprintf("%d %s%s. %s %s", p.Sample.N, p.Sample.Unit, per, p.Sample.Rationale, p.Sample.Stopping)
	other := strings.TrimSpace(strings.Join([]string{p.Analysis.Missing, p.Exploratory, p.Other}, "\n"))
	qs := [][2]string{
		{"1) Data collection. Have any data been collected for this study already?", dataStatusText(p.Study.DataStatus) + " " + p.Study.DataNote},
		{"2) Hypothesis. What's the main question being asked or hypothesis being tested in this study?", p.Study.Question + "\n" + hyp.String()},
		{"3) Dependent variable. Describe the key dependent variable(s) specifying how they will be measured.", dv.String()},
		{"4) Conditions. How many and which conditions will participants be assigned to?", p.Study.Design},
		{"5) Analyses. Specify exactly which analyses you will conduct to examine the main question/hypothesis.", an.String()},
		{"6) Outliers and Exclusions. Describe exactly how outliers will be defined and handled, and your precise rule(s) for excluding observations.", p.Analysis.Exclusions},
		{"7) Sample Size. How many observations will be collected or what will determine sample size?", sample},
		{"8) Other. Anything else you would like to pre-register?", other},
		{"9) Name. Give a title for this AsPredicted pre-registration.", p.Study.Title},
	}
	var b strings.Builder
	for _, q := range qs {
		fmt.Fprintf(&b, "%s\n%s\n\n", q[0], strings.TrimSpace(q[1]))
	}
	return strings.TrimSpace(b.String()) + "\n", nil
}

// PlanMarkdown is a lock's readable copy, from git, or the current plan as a draft when tag is "".
func (a *App) PlanMarkdown(root, tag string) (string, error) {
	pr, err := readProject(root)
	if err != nil {
		return "", err
	}
	if tag == "" {
		st, err := planState(pr.Path)
		if err != nil {
			return "", err
		}
		return planMarkdown(st.Plan, Lock{Time: "not yet", Author: "nobody", Hash: st.Hash, Tag: "(none)"}, nil), nil
	}
	repo, err := git.PlainOpen(pr.Path)
	if err != nil {
		return "", err
	}
	v := strings.TrimPrefix(tag, tagPrefix)
	return fileAt(repo, tag, "analysis/prereg-v"+v+".md")
}

// priorText says which prior a test's Bayes factor uses, at the scale it uses. A scale of 0.707
// means each test's default, as the Python service reads it.
func priorText(test string, scale float64) string {
	def := scale == 0.707 || scale == 0
	switch test {
	case "ttest_one", "ttest_paired", "ttest_ind":
		return fmt.Sprintf("a Cauchy prior on δ of scale %g", scale)
	case "anova_oneway", "anova_factorial", "rm_anova", "ancova":
		if def {
			scale = 0.5
		}
		t := fmt.Sprintf("a multivariate Cauchy (g) prior on the effects of scale %g, as anovaBF", scale)
		switch test {
		case "rm_anova":
			t += ", with subjects a random effect in both models"
		case "ancova":
			t += ", with the covariates in both models"
		}
		return t
	case "pearson":
		if def {
			scale = 1
		}
		return fmt.Sprintf("a stretched beta prior on ρ of width %g", scale)
	case "linreg":
		return "Zellner-Siow's g prior of scale √2/4"
	case "binom":
		return "a uniform beta(1, 1) prior on the proportion"
	case "chi2_indep":
		return "Gunel and Dickey's Dirichlet prior (joint multinomial)"
	}
	return fmt.Sprintf("a prior of scale %g", scale)
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	return strings.ToUpper(string(r[0])) + string(r[1:])
}
