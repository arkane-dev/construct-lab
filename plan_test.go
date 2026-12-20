package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
)

// readyPlan is a plan with every field a lock needs.
func readyPlan() Plan {
	p := newPlan("Agents and trust")
	p.Study.Question = "Do agents that explain themselves earn more trust?"
	p.Study.Design = "Two conditions, explanation and none. Participants are assigned at random."
	h := &p.Hypotheses[0]
	h.Statement = "Trust is higher with explanations."
	h.Outcome = "trust"
	h.Predictors = []string{"condition"}
	h.Sided = "greater"
	h.Options = map[string]any{"levels": []any{"explained", "none"}}
	h.SESOI = 0.3
	p.Sample = Sample{N: 139, Unit: "participants", PerGroup: true, Rationale: "80% power for d = 0.3, one-sided, alpha 0.05.", Stopping: "Stop at 139 per group."}
	p.Analysis.Exclusions = "Participants who fail the attention check."
	p.Analysis.Missing = "Complete cases only."
	return p
}

func TestPlanChecks(t *testing.T) {
	if probs := checkPlan(readyPlan()); len(probs) != 0 {
		t.Fatalf("a ready plan has problems: %v", probs)
	}
	p := readyPlan()
	p.Hypotheses[0].Test = "fisher"
	p.Hypotheses[0].Framework = "both"
	p.Hypotheses = append(p.Hypotheses, Hypothesis{ID: "H1"})
	p.Sample.MaxN = 10
	probs := strings.Join(checkPlan(p), " | ")
	for _, want := range []string{"no Bayesian version", "Two hypotheses are called H1", "H1: state the hypothesis", "maximum sample size is below"} {
		if !strings.Contains(probs, want) {
			t.Errorf("problems lack %q: %s", want, probs)
		}
	}
	p = readyPlan()
	p.Hypotheses[0].Options = nil
	p.Hypotheses = append(p.Hypotheses, newHypothesis("H2"))
	p.Hypotheses[1].Test, p.Hypotheses[1].Statement, p.Hypotheses[1].Outcome, p.Hypotheses[1].SESOI = "ancova", "x", "y", 0.1
	probs = strings.Join(checkPlan(p), " | ")
	for _, want := range []string{"H1: a one-sided test needs the groups in order", "H2: name the covariates"} {
		if !strings.Contains(probs, want) {
			t.Errorf("problems lack %q: %s", want, probs)
		}
	}
}

func TestLockAndAmend(t *testing.T) {
	gitBin, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git isn't installed: the test server needs git http-backend")
	}
	a := testApp(t)
	pr, err := a.CreateProject(t.TempDir(), "Prereg test")
	if err != nil {
		t.Fatal(err)
	}
	dir := pr.Path

	st, err := a.PlanState(dir)
	if err != nil || st.Exists || st.Plan.Study.Title != "Prereg test" || len(st.Problems) == 0 {
		t.Fatalf("fresh state: %+v, %v", st, err)
	}
	if _, err := a.LockPlan(dir, "", true); err == nil {
		t.Error("locked with no plan")
	}
	p := readyPlan()
	p.Sample.N = 0
	a.SavePlan(dir, p)
	if _, err := a.LockPlan(dir, "", true); err == nil || !strings.Contains(err.Error(), "sample size") {
		t.Errorf("locked an unready plan: %v", err)
	}

	// Lock v1 with data present and no upstream: the lock stands, unpushed. Data in data/
	// means the plan can't say there's none.
	write(t, dir, "data/pilot.csv", "id,trust\n1,3\n")
	if st, _ = a.SavePlan(dir, readyPlan()); len(st.Problems) != 1 || !strings.Contains(st.Problems[0], "data/ has 1 file") {
		t.Errorf("data with status none: %v", st.Problems)
	}
	p = readyPlan()
	p.Study.DataStatus = "unseen"
	st, err = a.SavePlan(dir, p)
	if err != nil || len(st.Problems) != 0 {
		t.Fatalf("save: %v %v", st.Problems, err)
	}
	st, err = a.LockPlan(dir, "", true)
	if err != nil || len(st.Locks) != 1 || st.Changed {
		t.Fatalf("lock: %+v, %v", st, err)
	}
	l := st.Locks[0]
	if l.Tag != "prereg-v1" || len(l.Data) != 1 || l.Data[0].Hash == "" || l.Pushed != "" {
		t.Errorf("lock v1: %+v", l)
	}
	repo, _ := git.PlainOpen(dir)
	ref, err := repo.Tag("prereg-v1")
	if err != nil {
		t.Fatal(err)
	}
	tag, err := repo.TagObject(ref.Hash())
	if err != nil {
		t.Fatalf("not an annotated tag: %v", err)
	}
	if !strings.Contains(tag.Message, l.Hash) || !strings.Contains(tag.Message, "1 file in data/") {
		t.Errorf("tag message: %s", tag.Message)
	}
	md, err := a.PlanMarkdown(dir, "prereg-v1")
	if err != nil || !strings.Contains(md, "# Agents and trust") || !strings.Contains(md, "one-sided (greater)") || !strings.Contains(md, "Cohen's d = 0.3") {
		t.Errorf("markdown: %v\n%s", err, md)
	}
	if _, err := a.LockPlan(dir, "", true); err == nil || !strings.Contains(err.Error(), "nothing has changed") {
		t.Errorf("relock unchanged: %v", err)
	}

	// Data changes after the lock show up.
	write(t, dir, "data/main.csv", "id,trust\n")
	if st, _ = a.PlanState(dir); len(st.DataSince) != 1 || st.DataSince[0] != "added: data/main.csv" {
		t.Errorf("data since: %v", st.DataSince)
	}

	// An amendment needs a reason, and lists its changes.
	p = readyPlan()
	p.Study.DataStatus = "unseen"
	p.Hypotheses[0].SESOI = 0.25
	p.Sample.N = 199
	st, _ = a.SavePlan(dir, p)
	if !st.Changed {
		t.Error("an edited plan isn't marked changed")
	}
	if _, err := a.LockPlan(dir, " ", true); err == nil || !strings.Contains(err.Error(), "reason") {
		t.Errorf("amendment without a reason: %v", err)
	}
	diff, err := a.PlanDiff(dir, "prereg-v1", "")
	if err != nil || len(diff) != 2 || diff[0].Field != "H1: smallest effect of interest" || diff[1].To != "199" {
		t.Errorf("diff: %+v, %v", diff, err)
	}

	// With an upstream, the lock pushes its tag.
	root := t.TempDir()
	bare := filepath.Join(root, "up.git")
	git.PlainInitWithOptions(bare, &git.PlainInitOptions{Bare: true, InitOptions: git.InitOptions{DefaultBranch: plumbing.NewBranchReferenceName("main")}})
	exec.Command(gitBin, "-C", bare, "config", "http.receivepack", "true").Run()
	url := serve(t, gitBin, root, "tok") + "/up.git"
	a.SetProjectUpstream(dir, url)
	a.SaveGitToken(url, "", "tok")
	st, err = a.LockPlan(dir, "A smaller effect matters, so a larger sample.", true)
	if err != nil || len(st.Locks) != 2 {
		t.Fatalf("amend: %v", err)
	}
	v2 := st.Locks[1]
	if v2.Reason == "" || v2.Pushed == "" || v2.PushErr != "" {
		t.Errorf("v2: %+v", v2)
	}
	md, _ = a.PlanMarkdown(dir, "prereg-v2")
	if !strings.Contains(md, "## Changes from version 1") || !strings.Contains(md, "0.3 → 0.25") {
		t.Errorf("v2 markdown:\n%s", md)
	}
	up, _ := git.PlainOpen(bare)
	if _, err := up.Tag("prereg-v2"); err != nil {
		t.Error("prereg-v2 didn't reach the upstream")
	}
	// v1 was locked before there was an upstream: push it now.
	st, err = a.PushPlanLock(dir, "prereg-v1")
	if err != nil || st.Locks[0].Pushed == "" {
		t.Errorf("push v1: %+v, %v", st.Locks[0], err)
	}
	// The push record is local, not in the work tree.
	if info, _ := a.ProjectGit(dir); info.Changes != 0 || info.Data != 2 { // only the two data files, which commits leave out
		w, _ := repo.Worktree()
		s, _ := w.Status()
		t.Errorf("changes after locks: %d\n%s", info.Changes, s)
	}
	if _, err := os.Stat(lockStatusPath(dir)); err != nil {
		t.Error("no local push record")
	}

	text, err := a.PlanAsPredicted(dir)
	if err != nil || !strings.Contains(text, "7) Sample Size.") || !strings.Contains(text, "199 participants per group") {
		t.Errorf("AsPredicted:\n%s", text)
	}
}

func TestCheckDatasets(t *testing.T) {
	dir := t.TempDir()
	p := Plan{Hypotheses: []Hypothesis{{ID: "H1"}, {ID: "H2", Dataset: "gone"}}}
	if got := checkDatasets(dir, p); len(got) != 1 || !strings.Contains(got[0], "no dataset called gone") {
		t.Errorf("no datasets: %v", got)
	}
	os.MkdirAll(filepath.Join(dir, "analysis", "datasets"), 0o755)
	os.WriteFile(filepath.Join(dir, "analysis", "datasets", "s.toml"), nil, 0o644)
	if got := checkDatasets(dir, p); len(got) != 2 || !strings.Contains(got[0], "H1: name its dataset") {
		t.Errorf("with one: %v", got)
	}
	p.Hypotheses = []Hypothesis{{ID: "H1", Dataset: "s"}}
	if got := checkDatasets(dir, p); len(got) != 0 {
		t.Errorf("named: %v", got)
	}
}

func TestBlindSpec(t *testing.T) {
	a, root := project(t)
	if blindSpec(root) != nil {
		t.Error("blinded with no plan")
	}
	p := readyPlan()
	p.Analysis.Blind = []string{"condition"}
	if _, err := a.SavePlan(root, p); err != nil {
		t.Fatal(err)
	}
	b := blindSpec(root)
	if b == nil || b["variables"].([]string)[0] != "condition" || b["seed"].(int) == 0 || blindSpec(root)["seed"] != b["seed"] {
		t.Fatalf("blind: %v", b)
	}
	if _, err := a.LockPlan(root, "", false); err != nil {
		t.Fatal(err)
	}
	if blindSpec(root) != nil {
		t.Error("still blinded after the lock")
	}
}

func TestPriorText(t *testing.T) {
	for _, c := range []struct {
		test  string
		scale float64
		want  string
	}{
		{"ttest_ind", 0.707, "Cauchy prior on δ of scale 0.707"},
		{"rm_anova", 0.707, "of scale 0.5, as anovaBF, with subjects a random effect"},
		{"ancova", 0.3, "of scale 0.3, as anovaBF, with the covariates in both models"},
		{"pearson", 0.707, "stretched beta prior on ρ of width 1"},
		{"linreg", 0.707, "Zellner-Siow"},
	} {
		if got := priorText(c.test, c.scale); !strings.Contains(got, c.want) {
			t.Errorf("%s %g: %q", c.test, c.scale, got)
		}
	}
}
