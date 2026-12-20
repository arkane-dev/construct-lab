package main

import (
	"math"
	"testing"
)

// Reference values from R's ldbounds 2.0.2 (ldBounds, iuse 1 for O'Brien-Fleming-type and 2 for
// Pocock-type), in the conformance image. They agree to 7e-5: ldbounds integrates on a coarser
// grid, and ours doesn't move by 1e-7 when its step is halved.
func TestBoundariesAgainstLdbounds(t *testing.T) {
	cases := []struct {
		kind  string
		alpha float64
		two   bool
		ts    []float64
		want  []float64
	}{
		{"obf", 0.025, false, []float64{0.5, 1}, []float64{2.962588043, 1.968573095}},
		{"pocock", 0.025, false, []float64{0.5, 1}, []float64{2.156999218, 2.200941774}},
		{"obf", 0.025, false, []float64{0.3, 0.65, 1}, []float64{3.928572543, 2.547893983, 1.989667800}},
		{"pocock", 0.05, true, []float64{0.25, 0.5, 0.75, 1}, []float64{2.368327704, 2.367485218, 2.358111948, 2.349964852}},
		{"obf", 0.05, true, []float64{0.5, 1}, []float64{2.962588043, 1.968573095}},
	}
	for _, c := range cases {
		b, err := boundaries(c.kind, c.alpha, c.ts, c.two)
		if err != nil {
			t.Fatal(err)
		}
		for i, w := range c.want {
			if math.Abs(b[i].Z-w) > 2e-4 {
				t.Errorf("%s %v look %d: z = %.6f, ldbounds %.6f", c.kind, c.ts, i+1, b[i].Z, w)
			}
		}
	}
	// The first look's nominal alpha, as ldbounds reports it.
	b, _ := boundaries("obf", 0.025, []float64{0.5, 1}, false)
	if math.Abs(b[0].NominalP-0.001525322758) > 1e-9 {
		t.Errorf("nominal alpha at look 1: %g", b[0].NominalP)
	}
	if _, err := boundaries("obf", 0.025, []float64{0.6, 0.5}, false); err == nil {
		t.Error("fractions that go down were accepted")
	}
}

func TestSpendAlpha(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	look := func(id, tm string, n, p float64, status string) *AnalysisRecord {
		return &AnalysisRecord{RunID: id, Time: tm, N: f(n), P: f(p), Status: status}
	}
	s := Sample{N: 100, Spending: "obf"}
	h := Hypothesis{Test: "ttest_one", Sided: "two-sided"}
	// Newest first, as the ledger has them. Look 1 (p = .01) misses the boundary of about .003,
	// a rerun at the same n isn't a new look, and the final look (p = .04) is under about .049.
	all := []*AnalysisRecord{look("c", "2026-03", 100, 0.04, "confirmatory"), look("b", "2026-02", 50, 0.0001, "interim"), look("a", "2026-01", 50, 0.01, "interim")}
	hr := HypothesisResult{}
	spendAlpha(&hr, all, s, h, 0.05)
	if hr.Verdict != "significant" || len(hr.Sequential) != 2 || hr.Sequential[0].Crossed || !hr.Sequential[1].Crossed {
		t.Fatalf("final look: %+v", hr)
	}
	if b := hr.Sequential[0].NominalP; b < 0.002 || b > 0.004 {
		t.Errorf("first boundary %g", b)
	}
	// Crossing early decides, and later looks don't count.
	all = []*AnalysisRecord{look("c", "2026-03", 100, 0.2, "confirmatory"), look("a", "2026-01", 50, 0.001, "interim")}
	hr = HypothesisResult{}
	spendAlpha(&hr, all, s, h, 0.05)
	if hr.Verdict != "significant" || hr.Look == nil || hr.Look.RunID != "a" || len(hr.Sequential) != 1 {
		t.Fatalf("early stop: %+v", hr)
	}
	// Only an interim look that misses: no verdict yet.
	hr = HypothesisResult{}
	spendAlpha(&hr, all[1:2:2], Sample{N: 100, Spending: "pocock"}, h, 0.05)
	if !hr.Sequential[0].Crossed {
		t.Fatalf("pocock's first boundary (about .03) should pass p = .001: %+v", hr)
	}
	hr = HypothesisResult{}
	spendAlpha(&hr, []*AnalysisRecord{look("a", "2026-01", 50, 0.04, "interim")}, Sample{N: 100, Spending: "pocock"}, h, 0.05)
	if hr.Verdict != "interim look only" {
		t.Fatalf("interim miss: %+v", hr)
	}
	// Per group with no fixed group count: says so.
	hr = HypothesisResult{}
	spendAlpha(&hr, all, Sample{N: 50, PerGroup: true, Spending: "obf"}, Hypothesis{Test: "anova_oneway"}, 0.05)
	if hr.Verdict != "" || len(hr.Notes) != 1 {
		t.Fatalf("per group: %+v", hr)
	}
}

func TestBayesStop(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	all := []*AnalysisRecord{
		{RunID: "c", Time: "3", BF10: f(4), Status: "confirmatory"},
		{RunID: "b", Time: "2", BF10: f(0.08), N: f(60), Status: "interim"},
		{RunID: "a", Time: "1", BF10: f(3), N: f(30), Status: "interim"},
	}
	hr := HypothesisResult{Framework: "bayesian", Verdict: "x", Run: all[0]}
	bayesStop(&hr, all, 10)
	if hr.Look == nil || hr.Look.RunID != "b" || *hr.BF10 != 0.08 || hr.Run != nil || hr.Verdict != "" {
		t.Fatalf("stop: %+v", hr)
	}
	hr = HypothesisResult{Framework: "bayesian", Verdict: "x"}
	bayesStop(&hr, all[2:], 10)
	if hr.Look != nil || hr.Verdict != "x" {
		t.Fatalf("no stop: %+v", hr)
	}
}
