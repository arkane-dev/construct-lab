package main

// Figures and tables from runs. Inserting one copies the run's file into paper/figures/ or
// paper/tables/ and records where it came from in paper/sources.json: the run, the file in its
// artifacts and the copy's SHA-256. The paper then builds from its own copy, so it doesn't change
// when runs do. The record shows when the copy was edited, the run's file changed, or a newer
// run of the same name exists, and the copy can be brought up to date.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"construct-lab/tracking"
)

const paperSourcesFile = "paper/sources.json"

// PaperSource is one copied file and where it came from.
type PaperSource struct {
	Path       string `json:"path"` // project-relative: paper/figures/loss.png
	Kind       string `json:"kind"` // figure or table
	RunID      string `json:"runId"`
	RunName    string `json:"runName"`
	Experiment string `json:"experiment"`        // its name
	Artifact   string `json:"artifact"`          // relative to the run's artifact folder; "" for a metric plot
	Metric     string `json:"metric,omitempty"`  // a plot the app drew of this metric's history
	DataSHA    string `json:"dataSha,omitempty"` // of the plotted values, for a metric plot
	SHA256     string `json:"sha256"`            // of the copy, as written
	Copied     string `json:"copied"`            // RFC 3339, UTC
}

// SourceStatus is a source with how it stands now.
type SourceStatus struct {
	PaperSource
	// ok; edited (the copy changed in the paper); missing (the copy is gone); changed (the run's
	// file changed); redone (a newer run of the same name has the file); gone (the run or its file is gone).
	State    string `json:"state"`
	Newer    string `json:"newer"`    // the newer run's ID, when redone
	NewerAt  string `json:"newerAt"`  // its start, RFC 3339
	Snippet  string `json:"snippet"`  // the LaTeX that inserts it
	Inserted bool   `json:"inserted"` // a .tex file in paper/ refers to it
}

var (
	figureExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".pdf": true}
	slugBad    = regexp.MustCompile(`[^a-z0-9]+`)
)

func slugify(s string) string {
	s = strings.Trim(slugBad.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(s) > 40 {
		s = strings.Trim(s[:40], "-")
	}
	return s
}

func fileSHA(p string) (string, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), nil
}

func readSources(root string) ([]PaperSource, error) {
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(paperSourcesFile)))
	if errors.Is(err, os.ErrNotExist) {
		return []PaperSource{}, nil
	}
	if err != nil {
		return nil, err
	}
	var out []PaperSource
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, fmt.Errorf("%s isn't valid JSON: %w", paperSourcesFile, err)
	}
	return out, nil
}

func writeSources(root string, ss []PaperSource) error {
	sort.Slice(ss, func(i, j int) bool { return ss[i].Path < ss[j].Path })
	b, _ := json.MarshalIndent(ss, "", "  ")
	full := filepath.Join(root, filepath.FromSlash(paperSourcesFile))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	return writeAtomic(full, append(b, '\n'))
}

// kindOf says what a run's file becomes in the paper, or "" when it can't go in.
func kindOf(artifact string) string {
	ext := strings.ToLower(path.Ext(artifact))
	switch {
	case figureExts[ext]:
		return "figure"
	case ext == ".tex":
		return "table"
	}
	return ""
}

// snippet is the LaTeX that puts a copied file in the paper. Paths are relative to paper/.
func snippet(s PaperSource) string {
	rel := strings.TrimPrefix(s.Path, "paper/")
	stem := strings.TrimSuffix(path.Base(rel), path.Ext(rel))
	if s.Kind == "table" {
		return fmt.Sprintf("%% From run %s (%s), %s.\n\\input{%s}\n", shortID(s.RunID), texSpecial.Replace(s.RunName), s.Artifact, strings.TrimSuffix(rel, ".tex"))
	}
	what, from := strings.TrimSuffix(s.RunName+": "+path.Base(s.Artifact), path.Ext(s.Artifact)), s.Artifact
	if s.Metric != "" {
		what, from = s.RunName+": "+s.Metric+" by step", "metric "+s.Metric
	}
	return fmt.Sprintf("\\begin{figure}[t]\n  \\centering\n  \\includegraphics[width=\\linewidth]{%s}\n  \\caption{%s.}%% from run %s, %s\n  \\label{fig:%s}\n\\end{figure}\n",
		rel, texSpecial.Replace(what), shortID(s.RunID), from, stem)
}

// runFile finds a run and one file in its artifacts.
func (a *App) runFile(root, runID, artifact string) (*tracking.Run, string, string, error) {
	ts, err := a.tracking.get(root)
	if err != nil {
		return nil, "", "", err
	}
	run, err := ts.store.GetRun(runID)
	if err != nil {
		return nil, "", "", fmt.Errorf("no run %s", shortID(runID))
	}
	base, err := a.runArtifactDir(root, runID)
	if err != nil || base == "" {
		return nil, "", "", errors.New("the run's artifacts aren't in this project")
	}
	full, err := within(base, artifact)
	if err != nil {
		return nil, "", "", err
	}
	if info, err := os.Stat(full); err != nil || info.IsDir() {
		return nil, "", "", fmt.Errorf("run %s has no file %s", shortID(runID), artifact)
	}
	exp := ""
	if e, err := ts.store.GetExperiment(run.Info.ExperimentID); err == nil {
		exp = e.Name
	}
	return run, full, exp, nil
}

// copyIn copies src to dst atomically and returns the copy's hash.
func copyIn(src, dst string) (string, error) {
	b, err := os.ReadFile(src)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", err
	}
	if err := writeAtomic(dst, b); err != nil {
		return "", err
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), nil
}

// AddFromRun copies a run's figure (PNG, JPEG, PDF) or table (.tex) into the paper and records
// it. The same file from the same run keeps its place.
func (a *App) AddFromRun(root, runID, artifact string) (SourceStatus, error) {
	pr, err := readProject(root)
	if err != nil {
		return SourceStatus{}, err
	}
	root = pr.Path
	kind := kindOf(artifact)
	if kind == "" {
		return SourceStatus{}, errors.New("only PNG, JPEG and PDF figures and .tex tables can go in the paper")
	}
	run, src, exp, err := a.runFile(root, runID, artifact)
	if err != nil {
		return SourceStatus{}, err
	}
	ss, err := readSources(root)
	if err != nil {
		return SourceStatus{}, err
	}
	dir := "paper/figures/"
	if kind == "table" {
		dir = "paper/tables/"
	}
	rec := PaperSource{Kind: kind, RunID: runID, RunName: run.Info.RunName, Experiment: exp, Artifact: artifact}
	at := -1
	for i, s := range ss {
		if s.RunID == runID && s.Artifact == artifact {
			at, rec.Path = i, s.Path
		}
	}
	if rec.Path == "" {
		ext := strings.ToLower(path.Ext(artifact))
		stem := slugify(strings.TrimSuffix(path.Base(artifact), path.Ext(artifact)))
		if name := slugify(run.Info.RunName); name != "" && (kind == "table" || stem == "") {
			stem = strings.Trim(name+"-"+stem, "-")
		}
		if stem == "" {
			stem = kind
		}
		taken := map[string]bool{}
		for _, s := range ss {
			taken[s.Path] = true
		}
		for n := 1; ; n++ {
			p := dir + stem + ext
			if n > 1 {
				p = fmt.Sprintf("%s%s-%d%s", dir, stem, n, ext)
			}
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(p))); !taken[p] && errors.Is(err, os.ErrNotExist) {
				rec.Path = p
				break
			}
		}
	}
	dst := filepath.Join(root, filepath.FromSlash(rec.Path))
	if at >= 0 {
		// Already in the paper. Leave the copy alone if it's there: the status says if it's stale.
		if _, err := os.Stat(dst); err == nil {
			return a.sourceStatus(root, ss[at], nil), nil
		}
	}
	if rec.SHA256, err = copyIn(src, dst); err != nil {
		return SourceStatus{}, err
	}
	rec.Copied = time.Now().UTC().Format(time.RFC3339)
	if at >= 0 {
		ss[at] = rec
	} else {
		ss = append(ss, rec)
	}
	if err := writeSources(root, ss); err != nil {
		return SourceStatus{}, err
	}
	return a.sourceStatus(root, rec, nil), nil
}

// sourceStatus checks one source against the paper and the runs. texts holds the paper's .tex
// files, to say whether the copy is used; nil skips that.
func (a *App) sourceStatus(root string, s PaperSource, texts []string) SourceStatus {
	st := SourceStatus{PaperSource: s, State: "ok", Snippet: snippet(s)}
	rel := strings.TrimPrefix(s.Path, "paper/")
	stem := strings.TrimSuffix(rel, path.Ext(rel))
	for _, t := range texts {
		if strings.Contains(t, "{"+rel+"}") || strings.Contains(t, "{"+stem+"}") {
			st.Inserted = true
			break
		}
	}
	if sum, err := fileSHA(filepath.Join(root, filepath.FromSlash(s.Path))); err != nil {
		st.State = "missing"
		return st
	} else if sum != s.SHA256 {
		st.State = "edited"
		return st
	}
	if s.Metric != "" {
		if _, _, _, _, sum, err := a.metricSeries(root, s.RunID, s.Metric); err != nil {
			st.State = "gone"
		} else if sum != s.DataSHA {
			st.State = "changed"
		}
	} else if _, src, _, err := a.runFile(root, s.RunID, s.Artifact); err != nil {
		st.State = "gone"
	} else if sum, err := fileSHA(src); err != nil || sum != s.SHA256 {
		st.State = "changed"
	}
	if newer := a.newerRun(root, s); newer != nil {
		st.State = "redone"
		st.Newer = newer.Info.RunID
		st.NewerAt = time.UnixMilli(newer.Info.StartTime).UTC().Format(time.RFC3339)
	}
	return st
}

// newerRun finds the newest run that has the source's name and file and started after its run.
// Analyses set aside don't count.
func (a *App) newerRun(root string, s PaperSource) *tracking.Run {
	ts, err := a.tracking.get(root)
	if err != nil || s.RunName == "" {
		return nil
	}
	old, err := ts.store.GetRun(s.RunID)
	if err != nil {
		return nil
	}
	filter := "attributes.run_name = '" + strings.ReplaceAll(s.RunName, "'", "''") + "'"
	runs, _, err := ts.store.SearchRuns([]string{old.Info.ExperimentID}, filter, "ACTIVE_ONLY", 50, []string{"attributes.start_time DESC"}, "")
	if err != nil {
		return nil
	}
	for i := range runs {
		r := &runs[i]
		if r.Info.StartTime <= old.Info.StartTime || r.Info.RunID == s.RunID {
			break
		}
		dropped := false
		for _, t := range r.Data.Tags {
			dropped = dropped || (t.Key == "rc.dropped" && t.Value != "")
		}
		if dropped {
			continue
		}
		if s.Metric != "" {
			if _, _, _, _, _, err := a.metricSeries(root, r.Info.RunID, s.Metric); err == nil {
				return r
			}
		} else if _, _, _, err := a.runFile(root, r.Info.RunID, s.Artifact); err == nil {
			return r
		}
	}
	return nil
}

// PaperSources lists the copied figures and tables and how each stands.
func (a *App) PaperSources(root string) ([]SourceStatus, error) {
	pr, err := readProject(root)
	if err != nil {
		return nil, err
	}
	ss, err := readSources(pr.Path)
	if err != nil {
		return nil, err
	}
	var texts []string
	for _, rel := range paperTexFiles(pr.Path) {
		if b, err := os.ReadFile(filepath.Join(pr.Path, filepath.FromSlash(rel))); err == nil {
			texts = append(texts, stripComments(string(b)))
		}
	}
	out := []SourceStatus{}
	for _, s := range ss {
		out = append(out, a.sourceStatus(pr.Path, s, texts))
	}
	return out, nil
}

// UpdatePaperSource copies the file again: from the newer run when there is one, else from its
// own run. A copy edited in the paper is only replaced when force is set.
func (a *App) UpdatePaperSource(root, p string, force bool) (SourceStatus, error) {
	pr, err := readProject(root)
	if err != nil {
		return SourceStatus{}, err
	}
	root = pr.Path
	ss, err := readSources(root)
	if err != nil {
		return SourceStatus{}, err
	}
	for i, s := range ss {
		if s.Path != p {
			continue
		}
		cur := a.sourceStatus(root, s, nil)
		if cur.State == "edited" && !force {
			return cur, fmt.Errorf("%s was edited in the paper. Replace it anyway?", path.Base(p))
		}
		runID := s.RunID
		if cur.Newer != "" {
			runID = cur.Newer
		}
		if s.Metric != "" {
			run, exp, xs, ys, dataSHA, err := a.metricSeries(root, runID, s.Metric)
			if err != nil {
				return cur, err
			}
			s.RunID, s.RunName, s.Experiment, s.DataSHA = runID, run.Info.RunName, exp, dataSHA
			if s.SHA256, err = a.drawMetric(filepath.Join(root, filepath.FromSlash(p)), s.Metric, xs, ys); err != nil {
				return cur, err
			}
		} else {
			run, src, exp, err := a.runFile(root, runID, s.Artifact)
			if err != nil {
				return cur, err
			}
			s.RunID, s.RunName, s.Experiment = runID, run.Info.RunName, exp
			if s.SHA256, err = copyIn(src, filepath.Join(root, filepath.FromSlash(p))); err != nil {
				return cur, err
			}
		}
		s.Copied = time.Now().UTC().Format(time.RFC3339)
		ss[i] = s
		if err := writeSources(root, ss); err != nil {
			return cur, err
		}
		return a.sourceStatus(root, s, nil), nil
	}
	return SourceStatus{}, fmt.Errorf("%s isn't from a run", p)
}

// ForgetPaperSource drops the record of a copy. The file stays.
func (a *App) ForgetPaperSource(root, p string) error {
	pr, err := readProject(root)
	if err != nil {
		return err
	}
	ss, err := readSources(pr.Path)
	if err != nil {
		return err
	}
	out := ss[:0]
	for _, s := range ss {
		if s.Path != p {
			out = append(out, s)
		}
	}
	return writeSources(pr.Path, out)
}
