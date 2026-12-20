package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// logFile writes a file into a run's artifacts.
func logFile(t *testing.T, a *App, root, runID, rel, body string) {
	t.Helper()
	dir, err := a.runArtifactDir(root, runID)
	if err != nil || dir == "" {
		t.Fatal("no artifact dir", err)
	}
	full := filepath.Join(dir, filepath.FromSlash(rel))
	os.MkdirAll(filepath.Dir(full), 0o755)
	if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPaperSources(t *testing.T) {
	a, root := project(t)
	defer a.tracking.stop()
	ts, err := a.tracking.get(root)
	if err != nil {
		t.Fatal(err)
	}
	eid, _ := ts.store.CreateExperiment("sims", "", nil)
	r1, _ := ts.store.CreateRun(eid, "me", "baseline", 1000, nil)
	other, _ := ts.store.CreateRun(eid, "me", "other", 1500, nil)
	logFile(t, a, root, r1.Info.RunID, "plots/loss.png", "png one")
	logFile(t, a, root, r1.Info.RunID, "tables.tex", "\\begin{table}x\\end{table}")
	logFile(t, a, root, r1.Info.RunID, "notes.txt", "no")
	logFile(t, a, root, other.Info.RunID, "plots/loss.png", "png other")

	if _, err := a.AddFromRun(root, r1.Info.RunID, "notes.txt"); err == nil {
		t.Error("a .txt went in")
	}
	if _, err := a.AddFromRun(root, r1.Info.RunID, "../../x.png"); err == nil {
		t.Error("climbed out of the artifacts")
	}
	fig, err := a.AddFromRun(root, r1.Info.RunID, "plots/loss.png")
	if err != nil {
		t.Fatal(err)
	}
	if fig.Path != "paper/figures/loss.png" || fig.Kind != "figure" || fig.State != "ok" || fig.Experiment != "sims" {
		t.Fatalf("figure %+v", fig)
	}
	if !strings.Contains(fig.Snippet, "\\includegraphics[width=\\linewidth]{figures/loss.png}") || !strings.Contains(fig.Snippet, "\\label{fig:loss}") {
		t.Errorf("snippet:\n%s", fig.Snippet)
	}
	// The same file again keeps its place. Another run's loss.png gets a new name.
	if again, _ := a.AddFromRun(root, r1.Info.RunID, "plots/loss.png"); again.Path != fig.Path {
		t.Errorf("again: %+v", again)
	}
	o, _ := a.AddFromRun(root, other.Info.RunID, "plots/loss.png")
	if o.Path != "paper/figures/loss-2.png" {
		t.Errorf("other: %+v", o)
	}
	tab, err := a.AddFromRun(root, r1.Info.RunID, "tables.tex")
	if err != nil || tab.Path != "paper/tables/baseline-tables.tex" || !strings.Contains(tab.Snippet, "\\input{tables/baseline-tables}") {
		t.Fatalf("table %+v %v", tab, err)
	}

	state := func() map[string]SourceStatus {
		ss, err := a.PaperSources(root)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]SourceStatus{}
		for _, s := range ss {
			m[s.Path] = s
		}
		return m
	}
	os.MkdirAll(filepath.Join(root, "paper"), 0o755)
	os.WriteFile(filepath.Join(root, "paper", "main.tex"), []byte("\\includegraphics{figures/loss.png}\n% \\input{tables/baseline-tables}\n"), 0o644)
	m := state()
	if len(m) != 3 || !m[fig.Path].Inserted || m[tab.Path].Inserted || m[fig.Path].State != "ok" {
		t.Fatalf("state %+v", m)
	}

	// Edited in the paper; the run's file changed; the run redone.
	os.WriteFile(filepath.Join(root, "paper", "tables", "baseline-tables.tex"), []byte("mine"), 0o644)
	logFile(t, a, root, other.Info.RunID, "plots/loss.png", "png other, rewritten")
	r2, _ := ts.store.CreateRun(eid, "me", "baseline", 2000, nil)
	logFile(t, a, root, r2.Info.RunID, "plots/loss.png", "png two")
	m = state()
	if m[tab.Path].State != "edited" || m[o.Path].State != "changed" || m[fig.Path].State != "redone" || m[fig.Path].Newer != r2.Info.RunID {
		t.Fatalf("state %+v", m)
	}
	if _, err := a.UpdatePaperSource(root, tab.Path, false); err == nil {
		t.Error("replaced an edited copy without force")
	}
	up, err := a.UpdatePaperSource(root, fig.Path, false)
	if err != nil || up.State != "ok" || up.RunID != r2.Info.RunID {
		t.Fatalf("update %+v %v", up, err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "paper", "figures", "loss.png")); string(b) != "png two" {
		t.Errorf("copy %q", b)
	}
	if up, err := a.UpdatePaperSource(root, tab.Path, true); err != nil || up.State != "ok" {
		t.Errorf("forced %+v %v", up, err)
	}
	if err := a.ForgetPaperSource(root, o.Path); err != nil || len(state()) != 2 {
		t.Error("forget", err)
	}
	if _, err := os.Stat(filepath.Join(root, "paper", "figures", "loss-2.png")); err != nil {
		t.Error("forgetting removed the file")
	}
	os.Remove(filepath.Join(root, "paper", "figures", "loss.png"))
	if state()[fig.Path].State != "missing" {
		t.Error("missing copy not seen")
	}
}
