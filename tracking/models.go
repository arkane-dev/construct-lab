package tracking

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
)

// Logged models, MLflow 3's record of a model a run made: mlflow.<flavor>.log_model creates
// one, uploads its files under the model's own artifact folder, then marks it READY. Metrics
// logged with model_id belong to the model as well as the run.

type LoggedModel struct {
	Info LoggedModelInfo `json:"info"`
	Data LoggedModelData `json:"data"`
}

type LoggedModelInfo struct {
	ModelID       string `json:"model_id"`
	ExperimentID  string `json:"experiment_id"`
	Name          string `json:"name"`
	Created       int64  `json:"creation_timestamp_ms"`
	Updated       int64  `json:"last_updated_timestamp_ms"`
	ArtifactURI   string `json:"artifact_uri"`
	Status        string `json:"status"`
	ModelType     string `json:"model_type,omitempty"`
	SourceRunID   string `json:"source_run_id,omitempty"`
	StatusMessage string `json:"status_message,omitempty"`
	Tags          []Tag  `json:"tags,omitempty"`
}

type LoggedModelData struct {
	Params  []Param  `json:"params,omitempty"`
	Metrics []Metric `json:"metrics,omitempty"`
}

// ModelOutput links a run to a model it made, at a step.
type ModelOutput struct {
	ModelID string `json:"model_id"`
	Step    Int64  `json:"step"`
}

type RunOutputs struct {
	ModelOutputs []ModelOutput `json:"model_outputs,omitempty"`
}

var modelStatuses = map[string]bool{"LOGGED_MODEL_PENDING": true, "LOGGED_MODEL_READY": true, "LOGGED_MODEL_UPLOAD_FAILED": true}

// Searches name statuses the short way, as the client does: status = 'READY'.
var shortStatus = map[string]string{"LOGGED_MODEL_STATUS_UNSPECIFIED": "UNSPECIFIED", "LOGGED_MODEL_PENDING": "PENDING",
	"LOGGED_MODEL_READY": "READY", "LOGGED_MODEL_UPLOAD_FAILED": "FAILED"}

func checkStatusClause(c clause) error {
	switch c.op {
	case "=", "!=", "IN", "NOT IN":
	default:
		return invalid("Invalid comparison operator for status: %s", c.op)
	}
	values := c.list
	if c.op == "=" || c.op == "!=" {
		values = []string{c.str}
	}
	for _, v := range values {
		known := false
		for _, s := range shortStatus {
			known = known || v == s
		}
		if !known {
			return invalid("Unknown model status in filter: '%s'", v)
		}
	}
	return nil
}

const modelSchema = `
CREATE TABLE IF NOT EXISTS logged_models (
  model_id TEXT PRIMARY KEY, experiment_id INTEGER NOT NULL, name TEXT NOT NULL, artifact_uri TEXT NOT NULL,
  status TEXT NOT NULL, status_message TEXT NOT NULL DEFAULT '', model_type TEXT NOT NULL DEFAULT '',
  source_run_id TEXT NOT NULL DEFAULT '', creation_ms INTEGER NOT NULL, updated_ms INTEGER NOT NULL,
  lifecycle_stage TEXT NOT NULL DEFAULT 'active');
CREATE TABLE IF NOT EXISTS logged_model_params (
  model_id TEXT NOT NULL, key TEXT NOT NULL, value TEXT NOT NULL, PRIMARY KEY (model_id, key));
CREATE TABLE IF NOT EXISTS logged_model_tags (
  model_id TEXT NOT NULL, key TEXT NOT NULL, value TEXT NOT NULL, PRIMARY KEY (model_id, key));
CREATE TABLE IF NOT EXISTS logged_model_metrics (
  model_id TEXT NOT NULL, key TEXT NOT NULL, value REAL, is_nan INTEGER NOT NULL DEFAULT 0,
  timestamp INTEGER NOT NULL, step INTEGER NOT NULL, run_id TEXT NOT NULL DEFAULT '',
  dataset_name TEXT NOT NULL DEFAULT '', dataset_digest TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS run_outputs (
  run_uuid TEXT NOT NULL, model_id TEXT NOT NULL, step INTEGER NOT NULL, PRIMARY KEY (run_uuid, model_id));
`

func (s *Store) CreateLoggedModel(experimentID, name, modelType, sourceRunID string, params []Param, tags []Tag) (*LoggedModel, error) {
	exp, err := s.GetExperiment(experimentID)
	if err != nil {
		return nil, err
	}
	if exp.LifecycleStage != stageActive {
		return nil, invalid("The experiment %s must be in the 'active' state. Current state is %s.", experimentID, exp.LifecycleStage)
	}
	if sourceRunID != "" {
		if _, err := s.runInfo(sourceRunID); err != nil {
			return nil, err
		}
	}
	for _, p := range params {
		if err := checkKey("Param", p.Key); err != nil {
			return nil, err
		}
	}
	id := "m-" + newRunID()
	if name == "" {
		name = randomName()
	}
	now := nowMs()
	uri := strings.TrimRight(exp.ArtifactLocation, "/") + "/models/" + id + "/artifacts"
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO logged_models (model_id, experiment_id, name, artifact_uri, status, model_type, source_run_id, creation_ms, updated_ms)
		VALUES (?, ?, ?, ?, 'LOGGED_MODEL_PENDING', ?, ?, ?, ?)`, id, exp.ExperimentID, name, uri, modelType, sourceRunID, now, now); err != nil {
		return nil, err
	}
	for _, p := range params {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO logged_model_params VALUES (?, ?, ?)`, id, p.Key, p.Value); err != nil {
			return nil, err
		}
	}
	for _, t := range tags {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO logged_model_tags VALUES (?, ?, ?)`, id, t.Key, t.Value); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetLoggedModel(id)
}

func (s *Store) GetLoggedModel(id string) (*LoggedModel, error) {
	var m LoggedModel
	var exp int64
	err := s.db.QueryRow(`SELECT model_id, experiment_id, name, artifact_uri, status, status_message, model_type, source_run_id, creation_ms, updated_ms
		FROM logged_models WHERE model_id = ? AND lifecycle_stage = 'active'`, id).Scan(
		&m.Info.ModelID, &exp, &m.Info.Name, &m.Info.ArtifactURI, &m.Info.Status, &m.Info.StatusMessage,
		&m.Info.ModelType, &m.Info.SourceRunID, &m.Info.Created, &m.Info.Updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFound("Logged model with ID '%s' not found.", id)
	}
	if err != nil {
		return nil, err
	}
	m.Info.ExperimentID = strconv.FormatInt(exp, 10)
	if m.Info.Tags, err = s.tagRows(`SELECT key, value FROM logged_model_tags WHERE model_id = ? ORDER BY key`, id); err != nil {
		return nil, err
	}
	if m.Data.Params, err = s.tagRows(`SELECT key, value FROM logged_model_params WHERE model_id = ? ORDER BY key`, id); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT key, value, is_nan, timestamp, step, run_id, dataset_name, dataset_digest
		FROM logged_model_metrics WHERE model_id = ? ORDER BY key, step, timestamp`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var x Metric
		var v sql.NullFloat64
		var nan bool
		if err := rows.Scan(&x.Key, &v, &nan, &x.Timestamp, &x.Step, &x.RunID, &x.DatasetName, &x.DatasetDigest); err != nil {
			return nil, err
		}
		x.Value = Float(v.Float64)
		if nan {
			x.Value = Float(math.NaN())
		}
		x.ModelID = id
		m.Data.Metrics = append(m.Data.Metrics, x)
	}
	return &m, rows.Err()
}

// modelChange runs f in a transaction on an existing model, then bumps its update time.
func (s *Store) modelChange(id string, f func(tx *sql.Tx) error) error {
	if _, err := s.GetLoggedModel(id); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := f(tx); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE logged_models SET updated_ms = ? WHERE model_id = ?`, nowMs(), id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) FinalizeLoggedModel(id, status string) error {
	if !modelStatuses[status] {
		return invalid("Invalid model status '%s'.", status)
	}
	return s.modelChange(id, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE logged_models SET status = ? WHERE model_id = ?`, status, id)
		return err
	})
}

func (s *Store) DeleteLoggedModel(id string) error {
	return s.modelChange(id, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE logged_models SET lifecycle_stage = 'deleted' WHERE model_id = ?`, id)
		return err
	})
}

func (s *Store) SetLoggedModelTags(id string, tags []Tag) error {
	for _, t := range tags {
		if err := checkKey("Tag", t.Key); err != nil {
			return err
		}
	}
	return s.modelChange(id, func(tx *sql.Tx) error {
		for _, t := range tags {
			if _, err := tx.Exec(`INSERT OR REPLACE INTO logged_model_tags VALUES (?, ?, ?)`, id, t.Key, t.Value); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) DeleteLoggedModelTag(id, key string) error {
	return s.modelChange(id, func(tx *sql.Tx) error {
		res, err := tx.Exec(`DELETE FROM logged_model_tags WHERE model_id = ? AND key = ?`, id, key)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return notFound("No tag with key '%s' found for model with ID '%s'.", key, id)
		}
		return nil
	})
}

func (s *Store) LogLoggedModelParams(id string, params []Param) error {
	for _, p := range params {
		if err := checkKey("Param", p.Key); err != nil {
			return err
		}
	}
	return s.modelChange(id, func(tx *sql.Tx) error {
		for _, p := range params {
			if _, err := tx.Exec(`INSERT OR REPLACE INTO logged_model_params VALUES (?, ?, ?)`, id, p.Key, p.Value); err != nil {
				return err
			}
		}
		return nil
	})
}

// LogOutputs links a run to the models it made.
func (s *Store) LogOutputs(runID string, outs []ModelOutput) error {
	if _, err := s.activeRun(runID); err != nil {
		return err
	}
	for _, o := range outs {
		if _, err := s.GetLoggedModel(o.ModelID); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range outs {
		if _, err := s.db.Exec(`INSERT OR REPLACE INTO run_outputs VALUES (?, ?, ?)`, runID, o.ModelID, int64(o.Step)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) runOutputs(runID string) ([]ModelOutput, error) {
	rows, err := s.db.Query(`SELECT model_id, step FROM run_outputs WHERE run_uuid = ? ORDER BY rowid`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ModelOutput
	for rows.Next() {
		var o ModelOutput
		if err := rows.Scan(&o.ModelID, &o.Step); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// logModelMetric keeps a metric logged with model_id on the model too.
func logModelMetric(tx *sql.Tx, runID string, m Metric, stored any, nan bool) error {
	if m.ModelID == "" {
		return nil
	}
	_, err := tx.Exec(`INSERT INTO logged_model_metrics VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ModelID, m.Key, stored, nan, int64(m.Timestamp), int64(m.Step), runID, m.DatasetName, m.DatasetDigest)
	return err
}

// ---- search ----

var (
	modelAttrs        = map[string]bool{"name": true, "model_id": true, "model_type": true, "status": true, "source_run_id": true, "creation_timestamp": true, "last_updated_timestamp": true}
	modelNumericAttrs = map[string]bool{"creation_timestamp": true, "last_updated_timestamp": true}
)

// ModelOrder is one order_by entry of a model search.
type ModelOrder struct {
	FieldName     string `json:"field_name"`
	Ascending     *bool  `json:"ascending"`
	DatasetName   string `json:"dataset_name,omitempty"`
	DatasetDigest string `json:"dataset_digest,omitempty"`
}

// DatasetFilter limits the metrics a model search looks at to those of one dataset.
type DatasetFilter struct {
	DatasetName   string `json:"dataset_name"`
	DatasetDigest string `json:"dataset_digest,omitempty"`
}

func modelView(m *LoggedModel, datasets []DatasetFilter) view {
	v := view{metrics: map[string]float64{}, params: map[string]string{}, tags: map[string]string{},
		strAttrs: map[string]string{"name": m.Info.Name, "model_id": m.Info.ModelID, "model_type": m.Info.ModelType,
			"status": shortStatus[m.Info.Status], "source_run_id": m.Info.SourceRunID},
		numAttrs: map[string]float64{"creation_timestamp": float64(m.Info.Created), "last_updated_timestamp": float64(m.Info.Updated)}}
	for _, p := range m.Data.Params {
		v.params[p.Key] = p.Value
	}
	for _, t := range m.Info.Tags {
		v.tags[t.Key] = t.Value
	}
	// The latest value of each metric, among the datasets asked for.
	latest := map[string]Metric{}
	for _, x := range m.Data.Metrics {
		if len(datasets) > 0 && !inDatasets(x, datasets) {
			continue
		}
		if l, ok := latest[x.Key]; !ok || x.Step > l.Step || x.Step == l.Step && x.Timestamp >= l.Timestamp {
			latest[x.Key] = x
		}
	}
	for k, x := range latest {
		v.metrics[k] = float64(x.Value)
	}
	return v
}

func inDatasets(m Metric, ds []DatasetFilter) bool {
	for _, d := range ds {
		if m.DatasetName == d.DatasetName && (d.DatasetDigest == "" || m.DatasetDigest == d.DatasetDigest) {
			return true
		}
	}
	return false
}

const defaultModelResults = 100

func (s *Store) SearchLoggedModels(experimentIDs []string, filter string, datasets []DatasetFilter, maxResults int, orderBy []ModelOrder, pageToken string) ([]LoggedModel, string, error) {
	for _, d := range datasets {
		if d.DatasetName == "" {
			return nil, "", invalid("`dataset_name` in the `datasets` clause must be specified.")
		}
	}
	cs, err := parseFilterFor(filter, targetModels)
	if err != nil {
		return nil, "", err
	}
	for _, c := range cs {
		if c.kind == "attribute" && c.key == "status" {
			if err := checkStatusClause(c); err != nil {
				return nil, "", err
			}
		}
	}
	var ords []order
	for _, o := range orderBy {
		kind, key, err := entity(o.FieldName, targetModels)
		if err != nil {
			return nil, "", err
		}
		ords = append(ords, order{kind, key, o.Ascending != nil && !*o.Ascending})
	}
	ords = append(ords, order{"attribute", "creation_timestamp", true}, order{"attribute", "model_id", false})
	if maxResults <= 0 {
		maxResults = defaultModelResults
	}
	offset := 0
	if pageToken != "" {
		b, err := base64.StdEncoding.DecodeString(pageToken)
		var tok pageTokenData
		if err != nil || json.Unmarshal(b, &tok) != nil || tok.Offset < 0 {
			return nil, "", invalid("Invalid page token, could not base64-decode")
		}
		offset = tok.Offset
	}
	type item struct {
		m *LoggedModel
		v view
	}
	var items []item
	for _, eid := range experimentIDs {
		rows, err := s.db.Query(`SELECT model_id FROM logged_models WHERE experiment_id = ? AND lifecycle_stage = 'active'`, eid)
		if err != nil {
			return nil, "", err
		}
		var ids []string
		for rows.Next() {
			var id string
			rows.Scan(&id)
			ids = append(ids, id)
		}
		rows.Close()
		for _, id := range ids {
			m, err := s.GetLoggedModel(id)
			if err != nil {
				return nil, "", err
			}
			if v := modelView(m, datasets); v.matches(cs) {
				items = append(items, item{m, v})
			}
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		for _, o := range ords {
			less, equal := items[i].v.key(o).less(items[j].v.key(o), o.desc)
			if !equal {
				return less
			}
		}
		return false
	})
	if offset > len(items) {
		offset = len(items)
	}
	end := min(offset+maxResults, len(items))
	out := make([]LoggedModel, 0, end-offset)
	for _, it := range items[offset:end] {
		out = append(out, *it.m)
	}
	next := ""
	if end < len(items) {
		b, _ := json.Marshal(pageTokenData{Offset: end})
		next = base64.StdEncoding.EncodeToString(b)
	}
	return out, next, nil
}

type pageTokenData struct {
	Offset int `json:"offset"`
}

// ---- HTTP: /api/2.0/mlflow/logged-models/... ----

// loggedModels serves the routes with the model id in the path. ok is false for other paths.
func (s *Server) loggedModels(w http.ResponseWriter, r *http.Request, name string) bool {
	rest, ok := strings.CutPrefix(name, "logged-models")
	if !ok {
		return false
	}
	rest = strings.Trim(rest, "/")
	parts := strings.Split(rest, "/")
	q, err := readRequest(r)
	if err != nil {
		fail(w, err)
		return true
	}
	route := func() (any, error) {
		switch {
		case rest == "" && r.Method == http.MethodPost:
			return s.createLoggedModel(q)
		case rest == "search" && r.Method == http.MethodPost:
			return s.searchLoggedModels(q)
		case len(parts) == 1 && rest != "search":
			id := parts[0]
			switch r.Method {
			case http.MethodGet:
				return s.getModel(id)
			case http.MethodPatch:
				if err := s.Store.FinalizeLoggedModel(id, q.str("status")); err != nil {
					return nil, err
				}
				return s.getModel(id)
			case http.MethodDelete:
				return empty{}, s.Store.DeleteLoggedModel(id)
			}
		case len(parts) == 2 && parts[1] == "tags" && r.Method == http.MethodPatch:
			var tags []Tag
			if err := q.decode("tags", &tags); err != nil {
				return nil, err
			}
			if err := s.Store.SetLoggedModelTags(parts[0], tags); err != nil {
				return nil, err
			}
			return s.getModel(parts[0])
		case len(parts) == 3 && parts[1] == "tags" && r.Method == http.MethodDelete:
			return empty{}, s.Store.DeleteLoggedModelTag(parts[0], parts[2])
		case len(parts) == 2 && parts[1] == "params" && r.Method == http.MethodPost:
			var params []Param
			if err := q.decode("params", &params); err != nil {
				return nil, err
			}
			return empty{}, s.Store.LogLoggedModelParams(parts[0], params)
		case len(parts) == 3 && parts[1] == "artifacts" && parts[2] == "directories" && r.Method == http.MethodGet:
			return s.listModelArtifacts(parts[0], q.str("artifact_directory_path"))
		}
		return nil, &Error{EndpointNotFound, "No API endpoint found for " + r.Method + " " + r.URL.Path}
	}
	out, err := route()
	if err != nil {
		var e *Error
		if errors.As(err, &e) && e.Code == EndpointNotFound {
			writeError(w, e, http.StatusNotFound)
			return true
		}
		fail(w, err)
		return true
	}
	writeJSON(w, out)
	return true
}

func (s *Server) getModel(id string) (any, error) {
	m, err := s.Store.GetLoggedModel(id)
	if err != nil {
		return nil, err
	}
	return map[string]any{"model": m}, nil
}

func (s *Server) createLoggedModel(q *request) (any, error) {
	var params []Param
	var tags []Tag
	if err := q.decode("params", &params); err != nil {
		return nil, err
	}
	if err := q.decode("tags", &tags); err != nil {
		return nil, err
	}
	eid := q.str("experiment_id")
	if err := required("experiment_id", eid); err != nil {
		return nil, err
	}
	m, err := s.Store.CreateLoggedModel(eid, q.str("name"), q.str("model_type"), q.str("source_run_id"), params, tags)
	if err != nil {
		return nil, err
	}
	return map[string]any{"model": m}, nil
}

func (s *Server) searchLoggedModels(q *request) (any, error) {
	var datasets []DatasetFilter
	var order []ModelOrder
	if err := q.decode("datasets", &datasets); err != nil {
		return nil, err
	}
	if err := q.decode("order_by", &order); err != nil {
		return nil, err
	}
	max, _, err := q.int("max_results")
	if err != nil {
		return nil, err
	}
	models, next, err := s.Store.SearchLoggedModels(q.strings("experiment_ids"), q.str("filter"), datasets, int(max), order, q.str("page_token"))
	if err != nil {
		return nil, err
	}
	out := map[string]any{"models": models}
	if next != "" {
		out["next_page_token"] = next
	}
	return out, nil
}

func (s *Server) listModelArtifacts(id, dir string) (any, error) {
	m, err := s.Store.GetLoggedModel(id)
	if err != nil {
		return nil, err
	}
	rel, ok := strings.CutPrefix(m.Info.ArtifactURI, "mlflow-artifacts:/")
	if !ok {
		return nil, invalid("The model's artifacts are not on this server.")
	}
	// Within the model's own folder: not another model's, nor a run's.
	for _, part := range strings.Split(dir, "/") {
		if part == ".." {
			return nil, invalid("Invalid artifact directory path '%s'.", dir)
		}
	}
	base := path.Join(strings.TrimPrefix(rel, "/"), dir)
	full, err := s.artifactPath(base)
	if err != nil {
		return nil, err
	}
	items, err := os.ReadDir(full)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	files := []map[string]any{}
	for _, it := range items {
		if strings.HasPrefix(it.Name(), ".upload-") {
			continue
		}
		f := map[string]any{"path": path.Join(dir, it.Name()), "is_dir": it.IsDir()}
		if info, err := it.Info(); err == nil && !it.IsDir() {
			f["file_size"] = info.Size()
		}
		files = append(files, f)
	}
	return map[string]any{"root_uri": m.Info.ArtifactURI, "files": files}, nil
}
