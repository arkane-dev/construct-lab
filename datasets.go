package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"construct-lab/tracking"
)

// Datasets for analysis. A dataset is a recipe, kept in analysis/datasets/<name>.toml: where
// the data comes from (a file in data/, or the project's MLflow runs), its variables, and the
// steps that clean it. The file is never changed. Every view runs the recipe again, in the
// Python service, so what the analysis sees is always the file plus the written steps.
//
// The recipe is plain TOML so it reads well in a diff, and it's committed with the rest of
// the project.

const datasetDir = "analysis/datasets"

// Dataset is one recipe.
type Dataset struct {
	Name      string     `json:"name" toml:"-"` // from the file name
	Source    DataSource `json:"source" toml:"source"`
	Note      string     `json:"note" toml:"note,omitempty"`
	Variables []Variable `json:"variables" toml:"variables"`
	Steps     []DataStep `json:"steps" toml:"steps"`
}

// DataSource says where the rows come from.
type DataSource struct {
	Kind        string   `json:"kind" toml:"kind"`                         // file | runs
	Path        string   `json:"path" toml:"path,omitempty"`               // file: relative to the project, under data/
	Sheet       string   `json:"sheet" toml:"sheet,omitempty"`             // file: an Excel sheet
	Experiments []string `json:"experiments" toml:"experiments,omitempty"` // runs: experiment ids, all if empty
	Filter      string   `json:"filter" toml:"filter,omitempty"`           // runs: an MLflow search filter
}

// Variable is one column, as SPSS's variable view shows it.
type Variable struct {
	Name    string            `json:"name" toml:"name"`
	Label   string            `json:"label" toml:"label,omitempty"`
	Type    string            `json:"type" toml:"type"`                 // numeric | string | date | bool, as read
	Level   string            `json:"level" toml:"level"`               // scale | ordinal | nominal
	Guessed bool              `json:"guessed" toml:"guessed,omitempty"` // the level is the app's guess, not yet checked
	Values  map[string]string `json:"values" toml:"values,omitempty"`   // value labels: code → label
	Missing []string          `json:"missing" toml:"missing,omitempty"` // codes that mean missing, or lo..hi ranges
}

// DataStep is one cleaning step. Which fields matter depends on Kind:
// compute (Target, Expr), recode (Source, Target, Rules, Otherwise), filter (Expr),
// drop_missing (Variables), merge (Dataset, On, How), reshape_wide (Variables as the ids, Key,
// Values). Reason says why, for the report.
type DataStep struct {
	Kind      string     `json:"kind" toml:"kind"`
	Target    string     `json:"target" toml:"target,omitempty"`
	Expr      string     `json:"expr" toml:"expr,omitempty"`
	Source    string     `json:"source" toml:"source,omitempty"`
	Rules     [][]string `json:"rules" toml:"rules,omitempty"`         // [from, to]: a value, lo..hi, or missing
	Otherwise string     `json:"otherwise" toml:"otherwise,omitempty"` // recode: copy | missing
	Variables []string   `json:"variables" toml:"variables,omitempty"`
	Dataset   string     `json:"dataset" toml:"dataset,omitempty"` // merge: the other dataset
	On        []string   `json:"on" toml:"on,omitempty"`           // merge: key variables
	How       string     `json:"how" toml:"how,omitempty"`         // merge: left | inner | outer
	Key       string     `json:"key" toml:"key,omitempty"`         // reshape_wide: its values become columns
	Values    []string   `json:"values" toml:"values,omitempty"`   // reshape_wide: the variables spread out
	Reason    string     `json:"reason" toml:"reason,omitempty"`
	Off       bool       `json:"off" toml:"off,omitempty"` // kept but not run
	// With is the merged dataset as the service needs it, filled in before each call.
	With map[string]any `json:"with,omitempty" toml:"-"`
}

// DataViewOpts says how the data view shows the rows. None of it is part of the recipe.
type DataViewOpts struct {
	Sort   string `json:"sort"`
	Desc   bool   `json:"desc"`
	Search string `json:"search"`
}

// DatasetInfo is one line of the dataset list.
type DatasetInfo struct {
	Name   string `json:"name"`
	Source string `json:"source"` // a path, or "MLflow runs"
	Steps  int    `json:"steps"`
	Error  string `json:"error"` // the file doesn't parse, or its data is gone
}

// DataFileEntry is a file in data/ that the app can read.
type DataFileEntry struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// DataView is a page of a dataset after its steps, with what each step did.
type DataView struct {
	Columns   []string              `json:"columns"`
	Rows      [][]any               `json:"rows"`
	Total     int                   `json:"total"`     // rows after the steps
	Matched   int                   `json:"matched"`   // of those, rows with the searched text
	RawTotal  int                   `json:"raw_total"` // rows in the source
	Steps     []StepResult          `json:"steps"`
	Summaries map[string]VarSummary `json:"summaries"`
	Blinded   []string              `json:"blinded"` // variables shuffled until the plan locks
}

type StepResult struct {
	RowsBefore int    `json:"rows_before"`
	RowsAfter  int    `json:"rows_after"`
	Error      string `json:"error"`
	Skipped    bool   `json:"skipped"`
}

type VarSummary struct {
	Valid    int      `json:"valid"`
	Missing  int      `json:"missing"`
	Mean     *float64 `json:"mean,omitempty"`
	SD       *float64 `json:"sd,omitempty"`
	Min      *float64 `json:"min,omitempty"`
	Max      *float64 `json:"max,omitempty"`
	Distinct int      `json:"distinct,omitempty"`
	Top      [][]any  `json:"top,omitempty"` // [value, count]
}

var dataExts = map[string]bool{".csv": true, ".tsv": true, ".tab": true, ".txt": true, ".xlsx": true, ".xlsm": true,
	".parquet": true, ".pq": true, ".sav": true, ".zsav": true, ".dta": true, ".sas7bdat": true}

var datasetName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// DataFiles lists the files in data/ that the app can open as a dataset.
func (a *App) DataFiles(root string) ([]DataFileEntry, error) {
	pr, err := readProject(root)
	if err != nil {
		return nil, err
	}
	out := []DataFileEntry{}
	base := filepath.Join(pr.Path, "data")
	err = filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == base && errors.Is(err, fs.ErrNotExist) {
				return filepath.SkipAll
			}
			return nil
		}
		if d.IsDir() {
			if p != base && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !dataExts[strings.ToLower(filepath.Ext(p))] {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(pr.Path, p)
		out = append(out, DataFileEntry{Path: filepath.ToSlash(rel), Size: info.Size()})
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, err
}

// Datasets lists the project's datasets.
func (a *App) Datasets(root string) ([]DatasetInfo, error) {
	pr, err := readProject(root)
	if err != nil {
		return nil, err
	}
	out := []DatasetInfo{}
	ents, err := os.ReadDir(filepath.Join(pr.Path, filepath.FromSlash(datasetDir)))
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	for _, e := range ents {
		name, ok := strings.CutSuffix(e.Name(), ".toml")
		if e.IsDir() || !ok {
			continue
		}
		d, err := readDataset(pr.Path, name)
		info := DatasetInfo{Name: name}
		if err != nil {
			info.Error = sentence(err)
		} else {
			info.Steps = len(d.Steps)
			info.Source = d.Source.Path
			if d.Source.Kind == "runs" {
				info.Source = "MLflow runs"
			} else if _, err := os.Stat(filepath.Join(pr.Path, filepath.FromSlash(d.Source.Path))); err != nil {
				info.Error = "Its file, " + d.Source.Path + ", is gone."
			}
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func datasetPath(root, name string) (string, error) {
	if !datasetName.MatchString(name) {
		return "", fmt.Errorf("%q can't be a dataset name: use lower-case letters, digits, - and _", name)
	}
	return filepath.Join(root, filepath.FromSlash(datasetDir), name+".toml"), nil
}

func readDataset(root, name string) (Dataset, error) {
	path, err := datasetPath(root, name)
	if err != nil {
		return Dataset{}, err
	}
	var d Dataset
	if _, err := toml.DecodeFile(path, &d); err != nil {
		return Dataset{}, fmt.Errorf("%s doesn't parse: %w", datasetDir+"/"+name+".toml", err)
	}
	d.Name = name
	return d, nil
}

// ReadDataset reads one dataset's recipe.
func (a *App) ReadDataset(root, name string) (Dataset, error) {
	pr, err := readProject(root)
	if err != nil {
		return Dataset{}, err
	}
	return readDataset(pr.Path, name)
}

// SaveDataset writes a dataset's recipe.
func (a *App) SaveDataset(root string, d Dataset) error {
	pr, err := readProject(root)
	if err != nil {
		return err
	}
	if err := checkSource(pr.Path, d.Source); err != nil {
		return err
	}
	path, err := datasetPath(pr.Path, d.Name)
	if err != nil {
		return err
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "# Dataset %q, written by Construct Lab. The data file is never changed:\n# every view reads it and runs these steps in order.\n\n", d.Name)
	if err := toml.NewEncoder(&b).Encode(d); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return writeAtomic(path, b.Bytes())
}

// DeleteDataset removes a dataset's recipe. The data file stays.
func (a *App) DeleteDataset(root, name string) error {
	pr, err := readProject(root)
	if err != nil {
		return err
	}
	path, err := datasetPath(pr.Path, name)
	if err != nil {
		return err
	}
	return os.Remove(path)
}

func checkSource(root string, s DataSource) error {
	switch s.Kind {
	case "runs":
		return nil
	case "file":
		_, err := dataFile(root, s.Path)
		return err
	}
	return fmt.Errorf("unknown data source %q", s.Kind)
}

// dataFile is the full path of a file in the project's data/, or an error if rel is elsewhere.
func dataFile(root, rel string) (string, error) {
	clean := path.Clean(filepath.ToSlash(rel))
	if !strings.HasPrefix(clean, "data/") || filepath.IsAbs(rel) {
		return "", errors.New("a dataset's file must be in data/")
	}
	return within(root, clean)
}

// NewDataset makes a dataset from a source, with the variables read and guessed from it.
// The name comes from the file's name when empty, and gets a number if it's taken.
func (a *App) NewDataset(root, name string, src DataSource) (Dataset, error) {
	pr, err := readProject(root)
	if err != nil {
		return Dataset{}, err
	}
	if err := checkSource(pr.Path, src); err != nil {
		return Dataset{}, err
	}
	if name == "" {
		name = "runs"
		if src.Kind == "file" {
			name = strings.TrimSuffix(filepath.Base(src.Path), filepath.Ext(src.Path))
		}
	}
	base := slugName(name)
	name = base
	for i := 2; ; i++ {
		p, err := datasetPath(pr.Path, name)
		if err != nil {
			return Dataset{}, err
		}
		if _, err := os.Stat(p); errors.Is(err, fs.ErrNotExist) {
			break
		}
		name = fmt.Sprintf("%s-%d", base, i)
	}
	req, err := a.sourceRequest(pr.Path, src)
	if err != nil {
		return Dataset{}, err
	}
	var got struct {
		Variables []Variable `json:"variables"`
	}
	if err := dataCall(a, "/data/inspect", req, &got); err != nil {
		return Dataset{}, err
	}
	d := Dataset{Name: name, Source: src, Variables: got.Variables, Steps: []DataStep{}}
	return d, a.SaveDataset(pr.Path, d)
}

// DataSheets lists an Excel file's sheets. Other files have none.
func (a *App) DataSheets(root, path string) ([]string, error) {
	pr, err := readProject(root)
	if err != nil {
		return nil, err
	}
	req, err := a.sourceRequest(pr.Path, DataSource{Kind: "file", Path: path})
	if err != nil {
		return nil, err
	}
	var got struct {
		Sheets []string `json:"sheets"`
	}
	if err := dataCall(a, "/data/inspect", req, &got); err != nil {
		return nil, err
	}
	if got.Sheets == nil {
		got.Sheets = []string{}
	}
	return got.Sheets, nil
}

// ViewDataset runs a recipe (saved or not) and returns rows offset to offset+limit. raw shows
// the source as read, before missing codes and steps.
func (a *App) ViewDataset(root string, d Dataset, offset, limit int, raw bool, opts DataViewOpts) (DataView, error) {
	pr, err := readProject(root)
	if err != nil {
		return DataView{}, err
	}
	if err := checkSource(pr.Path, d.Source); err != nil {
		return DataView{}, err
	}
	req, err := a.sourceRequest(pr.Path, d.Source)
	if err != nil {
		return DataView{}, err
	}
	if d.Variables == nil {
		d.Variables = []Variable{}
	}
	if d.Steps, err = a.resolveSteps(pr.Path, d.Name, d.Steps, nil); err != nil {
		return DataView{}, err
	}
	req["variables"], req["steps"], req["offset"], req["limit"], req["raw"] = d.Variables, d.Steps, offset, limit, raw
	req["sort"], req["desc"], req["search"] = opts.Sort, opts.Desc, opts.Search
	if b := blindSpec(pr.Path); b != nil {
		req["blind"] = b
	}
	var v DataView
	err = dataCall(a, "/data/view", req, &v)
	return v, err
}

// resolveSteps fills in each merge step's With: the other dataset's source, variables and steps,
// its own merges included. seen holds the datasets on the way here, so a loop is an error.
func (a *App) resolveSteps(root, name string, steps []DataStep, seen map[string]bool) ([]DataStep, error) {
	out := make([]DataStep, 0, len(steps))
	if seen == nil {
		seen = map[string]bool{}
	}
	if name != "" {
		seen[name] = true
	}
	for _, st := range steps {
		st.With = nil
		if st.Kind == "merge" && !st.Off && st.Dataset != "" {
			if seen[st.Dataset] {
				return nil, fmt.Errorf("dataset %s merges %s, which leads back to it", orNone(name), st.Dataset)
			}
			o, err := readDataset(root, st.Dataset)
			if err != nil {
				return nil, fmt.Errorf("the merged dataset: %w", err)
			}
			req, err := a.sourceRequest(root, o.Source)
			if err != nil {
				return nil, fmt.Errorf("the merged dataset %s: %w", o.Name, err)
			}
			inner := map[string]bool{}
			for k := range seen {
				inner[k] = true
			}
			if req["steps"], err = a.resolveSteps(root, o.Name, o.Steps, inner); err != nil {
				return nil, err
			}
			if o.Variables == nil {
				o.Variables = []Variable{}
			}
			req["variables"] = o.Variables
			st.With = req
		}
		out = append(out, st)
	}
	return out, nil
}

// mergedRecipes is every dataset a dataset merges in, however deep, with its recipe's SHA-256.
func mergedRecipes(root, name string) map[string]string {
	out := map[string]string{}
	var walk func(n string)
	walk = func(n string) {
		d, err := readDataset(root, n)
		if err != nil {
			return
		}
		for _, st := range d.Steps {
			if st.Kind != "merge" || st.Off || st.Dataset == "" || out[st.Dataset] != "" || st.Dataset == name {
				continue
			}
			if b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(datasetDir), st.Dataset+".toml")); err == nil {
				out[st.Dataset] = sha(b)
				walk(st.Dataset)
			}
		}
	}
	walk(name)
	return out
}

// RenameDataset gives a dataset a new name, in its file, the plan and other datasets' merges.
// A dataset in a lock keeps its name: the lock records the recipe by its path.
func (a *App) RenameDataset(root, old, name string) error {
	pr, err := readProject(root)
	if err != nil {
		return err
	}
	from, err := datasetPath(pr.Path, old)
	if err != nil {
		return err
	}
	to, err := datasetPath(pr.Path, name)
	if err != nil {
		return err
	}
	if _, err := os.Stat(to); err == nil {
		return fmt.Errorf("there is already a dataset called %s", name)
	}
	st, err := planState(pr.Path)
	if err != nil {
		return err
	}
	for _, l := range st.Locks {
		for _, r := range l.Recipes {
			if r.Path == datasetDir+"/"+old+".toml" {
				return fmt.Errorf("%s is part of %s, which records it by name. Make a new dataset with the same steps instead", old, l.Tag)
			}
		}
	}
	if err := os.Rename(from, to); err != nil {
		return err
	}
	// Other datasets that merge it.
	infos, _ := a.Datasets(pr.Path)
	for _, info := range infos {
		d, err := readDataset(pr.Path, info.Name)
		if err != nil {
			continue
		}
		changed := false
		for i := range d.Steps {
			if d.Steps[i].Kind == "merge" && d.Steps[i].Dataset == old {
				d.Steps[i].Dataset, changed = name, true
			}
		}
		if changed {
			if err := a.SaveDataset(pr.Path, d); err != nil {
				return err
			}
		}
	}
	// The plan's hypotheses.
	changed := false
	for i := range st.Plan.Hypotheses {
		if st.Plan.Hypotheses[i].Dataset == old {
			st.Plan.Hypotheses[i].Dataset, changed = name, true
		}
	}
	if changed {
		if _, err := a.SavePlan(pr.Path, st.Plan); err != nil {
			return err
		}
	}
	return nil
}

// sourceRequest is the part of a service request that says where rows come from: an absolute
// path, or the runs as a table.
func (a *App) sourceRequest(root string, s DataSource) (map[string]any, error) {
	if s.Kind == "runs" {
		t, err := a.runsTable(root, s)
		if err != nil {
			return nil, err
		}
		return map[string]any{"table": t}, nil
	}
	full, err := dataFile(root, s.Path)
	if err != nil {
		return nil, err
	}
	return map[string]any{"path": full, "sheet": s.Sheet}, nil
}

type dataTable struct {
	Columns []string `json:"columns"`
	Rows    [][]any  `json:"rows"`
}

// runsTable is the project's runs as rows: one per run, with its parameters as params.<key>
// and the last value of each metric as metrics.<key>.
func (a *App) runsTable(root string, s DataSource) (dataTable, error) {
	exps := s.Experiments
	if len(exps) == 0 {
		list, err := a.RunExperiments(root)
		if err != nil {
			return dataTable{}, err
		}
		for _, e := range list {
			exps = append(exps, e.ExperimentID)
		}
	}
	runs, err := a.SearchRuns(root, exps, s.Filter, []string{"attributes.start_time ASC"})
	if err != nil {
		return dataTable{}, err
	}
	names := map[string]string{}
	if list, err := a.RunExperiments(root); err == nil {
		for _, e := range list {
			names[e.ExperimentID] = e.Name
		}
	}
	return runRows(runs, names), nil
}

func runRows(runs []tracking.Run, experiments map[string]string) dataTable {
	params, metrics := map[string]bool{}, map[string]bool{}
	for _, r := range runs {
		for _, p := range r.Data.Params {
			params[p.Key] = true
		}
		for _, m := range r.Data.Metrics {
			metrics[m.Key] = true
		}
	}
	pk, mk := sortedKeys(params), sortedKeys(metrics)
	t := dataTable{Columns: []string{"run_id", "run_name", "experiment", "status", "start_time"}, Rows: [][]any{}}
	for _, k := range pk {
		t.Columns = append(t.Columns, "params."+k)
	}
	for _, k := range mk {
		t.Columns = append(t.Columns, "metrics."+k)
	}
	for _, r := range runs {
		row := []any{r.Info.RunID, r.Info.RunName, experiments[r.Info.ExperimentID], r.Info.Status,
			time.UnixMilli(r.Info.StartTime).UTC().Format(time.RFC3339)}
		pv := map[string]string{}
		for _, p := range r.Data.Params {
			pv[p.Key] = p.Value
		}
		for _, k := range pk {
			if v, ok := pv[k]; ok {
				row = append(row, paramValue(v))
			} else {
				row = append(row, nil)
			}
		}
		mv := map[string]float64{}
		for _, m := range r.Data.Metrics {
			mv[m.Key] = float64(m.Value)
		}
		for _, k := range mk {
			if v, ok := mv[k]; ok {
				row = append(row, jsonFloat(v))
			} else {
				row = append(row, nil)
			}
		}
		t.Rows = append(t.Rows, row)
	}
	return t
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// paramValue is a parameter as a number when it is one. MLflow keeps them as text.
func paramValue(s string) any {
	if numeric.MatchString(s) {
		if f, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil {
			return jsonFloat(f)
		}
	}
	return s
}

var numeric = regexp.MustCompile(`^\s*[-+]?(\d+\.?\d*|\.\d+)([eE][-+]?\d+)?\s*$`)

// jsonFloat is nil for NaN and infinities, which JSON can't carry.
func jsonFloat(f float64) any {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return nil
	}
	return f
}

func slugName(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	out := strings.Trim(b.String(), "-_")
	if out == "" {
		out = "data"
	}
	if len(out) > 60 {
		out = out[:60]
	}
	return out
}

// dataCall sends a request to the Python service's /data routes. Tests replace it.
var dataCall = func(a *App, path string, body any, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	s, err := a.Call("POST", path, string(b))
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(s), out)
}
