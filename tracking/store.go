package tracking

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

// Limits and rules from MLflow's validation, so a run that logs here also logs to MLflow.
const (
	maxKeyLength      = 250
	maxParamValue     = 6000
	maxTagValue       = 8000
	maxExperimentName = 500
	maxBatchMetrics   = 1000
	maxBatchParams    = 100
	maxBatchTags      = 100
	maxBatchTotal     = 1000
	maxSearchResults  = 50000
	defaultMaxResults = 1000

	stageActive  = "active"
	stageDeleted = "deleted"

	// DefaultExperiment is where runs go when the code names no experiment.
	DefaultExperiment = "0"
	runNameTag        = "mlflow.runName"
)

var keyRe = regexp.MustCompile(`^[/\w.\- ]*$`)

var runStatuses = map[string]bool{"RUNNING": true, "SCHEDULED": true, "FINISHED": true, "FAILED": true, "KILLED": true}

const schema = `
PRAGMA journal_mode = WAL;
CREATE TABLE IF NOT EXISTS experiments (
  experiment_id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE, artifact_location TEXT NOT NULL,
  lifecycle_stage TEXT NOT NULL, creation_time INTEGER NOT NULL, last_update_time INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS experiment_tags (
  experiment_id INTEGER NOT NULL, key TEXT NOT NULL, value TEXT NOT NULL, PRIMARY KEY (experiment_id, key));
CREATE TABLE IF NOT EXISTS runs (
  run_uuid TEXT PRIMARY KEY, experiment_id INTEGER NOT NULL, run_name TEXT NOT NULL, user_id TEXT NOT NULL,
  status TEXT NOT NULL, start_time INTEGER NOT NULL, end_time INTEGER, artifact_uri TEXT NOT NULL,
  lifecycle_stage TEXT NOT NULL, deleted_time INTEGER);
CREATE INDEX IF NOT EXISTS runs_experiment ON runs(experiment_id, start_time);
CREATE TABLE IF NOT EXISTS params (
  run_uuid TEXT NOT NULL, key TEXT NOT NULL, value TEXT NOT NULL, PRIMARY KEY (run_uuid, key));
CREATE TABLE IF NOT EXISTS tags (
  run_uuid TEXT NOT NULL, key TEXT NOT NULL, value TEXT NOT NULL, PRIMARY KEY (run_uuid, key));
CREATE TABLE IF NOT EXISTS metrics (
  run_uuid TEXT NOT NULL, key TEXT NOT NULL, value REAL, is_nan INTEGER NOT NULL DEFAULT 0,
  timestamp INTEGER NOT NULL, step INTEGER NOT NULL,
  PRIMARY KEY (run_uuid, key, timestamp, step, value, is_nan));
CREATE TABLE IF NOT EXISTS datasets (
  dataset_uuid TEXT PRIMARY KEY, experiment_id INTEGER NOT NULL, name TEXT NOT NULL, digest TEXT NOT NULL,
  source_type TEXT NOT NULL, source TEXT NOT NULL, schema TEXT, profile TEXT, UNIQUE (experiment_id, name, digest));
CREATE TABLE IF NOT EXISTS inputs (
  run_uuid TEXT NOT NULL, dataset_uuid TEXT NOT NULL, seq INTEGER NOT NULL, PRIMARY KEY (run_uuid, dataset_uuid));
CREATE TABLE IF NOT EXISTS input_tags (
  run_uuid TEXT NOT NULL, dataset_uuid TEXT NOT NULL, key TEXT NOT NULL, value TEXT NOT NULL,
  PRIMARY KEY (run_uuid, dataset_uuid, key));
CREATE TABLE IF NOT EXISTS latest_metrics (
  run_uuid TEXT NOT NULL, key TEXT NOT NULL, value REAL, is_nan INTEGER NOT NULL DEFAULT 0,
  timestamp INTEGER NOT NULL, step INTEGER NOT NULL, PRIMARY KEY (run_uuid, key));
`

// Store keeps one project's experiments and runs in a SQLite file.
type Store struct {
	db *sql.DB
	mu sync.Mutex // one writer at a time: SQLite allows no more
}

// Open opens or makes the store, with the Default experiment (id 0) in place.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(schema + modelSchema); err != nil {
		db.Close()
		return nil, fmt.Errorf("tracking store %s: %w", path, err)
	}
	s := &Store{db: db}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM experiments WHERE experiment_id = 0`).Scan(&n)
	if n == 0 {
		now := nowMs()
		if _, err := db.Exec(`INSERT INTO experiments VALUES (0, 'Default', ?, ?, ?, ?)`,
			"mlflow-artifacts:/0", stageActive, now, now); err != nil {
			db.Close()
			return nil, err
		}
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func nowMs() int64 { return time.Now().UnixMilli() }

func newRunID() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40 // a version 4 UUID, written without dashes as MLflow does
	b[8] = (b[8] & 0x3f) | 0x80
	return hex.EncodeToString(b)
}

func checkKey(kind, key string) error {
	if key == "" {
		return invalid("Missing value for required parameter 'key'. See the API docs for more information about request parameters.")
	}
	if len(key) > maxKeyLength {
		return invalid("%s name '%s' had length %d, which exceeded length limit of %d", kind, key, len(key), maxKeyLength)
	}
	if !keyRe.MatchString(key) {
		return invalid("Invalid %s name: '%s'. Names may only contain alphanumerics, underscores (_), dashes (-), periods (.), spaces ( ), and slashes (/).", strings.ToLower(kind), key)
	}
	// Keys become file paths in some stores: no climbing out.
	clean := "/" + key + "/"
	if strings.Contains(clean, "/../") || strings.Contains(clean, "/./") || strings.HasPrefix(key, "/") {
		return invalid("Invalid %s name: '%s'. Names cannot contain path traversal or start with a slash.", strings.ToLower(kind), key)
	}
	return nil
}

// ---- experiments ----

func (s *Store) CreateExperiment(name, artifactLocation string, tags []Tag) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", invalid("Invalid experiment name: '%s'", name)
	}
	if len(name) > maxExperimentName {
		return "", invalid("Experiment name exceeds the maximum length of %d characters", maxExperimentName)
	}
	for _, t := range tags {
		if err := checkKey("Tag", t.Key); err != nil {
			return "", err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var taken int
	tx.QueryRow(`SELECT COUNT(*) FROM experiments WHERE name = ?`, name).Scan(&taken)
	if taken > 0 {
		return "", exists("Experiment '%s' already exists.", name)
	}
	now := nowMs()
	res, err := tx.Exec(`INSERT INTO experiments (name, artifact_location, lifecycle_stage, creation_time, last_update_time)
		VALUES (?, '', ?, ?, ?)`, name, stageActive, now, now)
	if err != nil {
		return "", err
	}
	id, _ := res.LastInsertId()
	eid := strconv.FormatInt(id, 10)
	if artifactLocation == "" {
		artifactLocation = "mlflow-artifacts:/" + eid
	}
	if _, err := tx.Exec(`UPDATE experiments SET artifact_location = ? WHERE experiment_id = ?`, artifactLocation, id); err != nil {
		return "", err
	}
	for _, t := range tags {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO experiment_tags VALUES (?, ?, ?)`, id, t.Key, t.Value); err != nil {
			return "", err
		}
	}
	return eid, tx.Commit()
}

func parseExperimentID(id string) (int64, error) {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return 0, invalid("Invalid experiment ID: '%s'", id)
	}
	return n, nil
}

func (s *Store) GetExperiment(id string) (*Experiment, error) {
	n, err := parseExperimentID(id)
	if err != nil {
		return nil, notFound("No Experiment with id=%s exists", id)
	}
	return s.experimentWhere(`experiment_id = ?`, n, fmt.Sprintf("No Experiment with id=%s exists", id))
}

func (s *Store) GetExperimentByName(name string) (*Experiment, error) {
	return s.experimentWhere(`name = ?`, name, fmt.Sprintf("Could not find experiment with name '%s'", name))
}

func (s *Store) experimentWhere(where string, arg any, missing string) (*Experiment, error) {
	list, err := s.experiments(`WHERE `+where, arg)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, notFound("%s", missing)
	}
	return &list[0], nil
}

func (s *Store) experiments(where string, args ...any) ([]Experiment, error) {
	rows, err := s.db.Query(`SELECT experiment_id, name, artifact_location, lifecycle_stage, creation_time, last_update_time
		FROM experiments `+where, args...)
	if err != nil {
		return nil, err
	}
	var out []Experiment
	for rows.Next() {
		var e Experiment
		var id int64
		if err := rows.Scan(&id, &e.Name, &e.ArtifactLocation, &e.LifecycleStage, &e.CreationTime, &e.LastUpdateTime); err != nil {
			rows.Close()
			return nil, err
		}
		e.ExperimentID = strconv.FormatInt(id, 10)
		out = append(out, e)
	}
	rows.Close()
	for i := range out {
		out[i].Tags, err = s.tagRows(`SELECT key, value FROM experiment_tags WHERE experiment_id = ? ORDER BY key`, out[i].ExperimentID)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) tagRows(q string, args ...any) ([]Tag, error) {
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Tag
	for rows.Next() {
		var t Tag
		if err := rows.Scan(&t.Key, &t.Value); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

func (s *Store) activeExperiment(id string) (*Experiment, error) {
	e, err := s.GetExperiment(id)
	if err != nil {
		return nil, err
	}
	if e.LifecycleStage != stageActive {
		return nil, invalid("The experiment %s must be in the 'active' state. Current state is %s.", id, e.LifecycleStage)
	}
	return e, nil
}

func (s *Store) RenameExperiment(id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return invalid("Invalid experiment name: '%s'", name)
	}
	e, err := s.GetExperiment(id)
	if err != nil {
		return err
	}
	if e.LifecycleStage != stageActive {
		return invalid("Cannot rename a non-active experiment.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var taken int
	s.db.QueryRow(`SELECT COUNT(*) FROM experiments WHERE name = ? AND experiment_id != ?`, name, id).Scan(&taken)
	if taken > 0 {
		// MLflow answers BAD_REQUEST here, unlike on create.
		return &Error{BadRequest, fmt.Sprintf("Experiment '%s' already exists.", name)}
	}
	_, err = s.db.Exec(`UPDATE experiments SET name = ?, last_update_time = ? WHERE experiment_id = ?`, name, nowMs(), id)
	return err
}

// SetExperimentLifecycle deletes or restores an experiment, and its runs with it.
func (s *Store) SetExperimentLifecycle(id string, deleted bool) error {
	e, err := s.GetExperiment(id)
	if err != nil {
		return err
	}
	from, to := stageActive, stageDeleted
	if !deleted {
		from, to = stageDeleted, stageActive
	}
	if e.LifecycleStage != from {
		return invalid("Cannot %s experiment %s: it is %s.", map[bool]string{true: "delete", false: "restore"}[deleted], id, e.LifecycleStage)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := nowMs()
	if _, err := s.db.Exec(`UPDATE experiments SET lifecycle_stage = ?, last_update_time = ? WHERE experiment_id = ?`, to, now, id); err != nil {
		return err
	}
	var dt any
	if deleted {
		dt = now
	}
	_, err = s.db.Exec(`UPDATE runs SET lifecycle_stage = ?, deleted_time = ? WHERE experiment_id = ? AND lifecycle_stage = ?`, to, dt, id, from)
	return err
}

func (s *Store) SetExperimentTag(id, key, value string) error {
	if err := checkKey("Tag", key); err != nil {
		return err
	}
	if len(value) > maxTagValue {
		return invalid("Tag value exceeded length limit of %d", maxTagValue)
	}
	if _, err := s.activeExperiment(id); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(`INSERT OR REPLACE INTO experiment_tags VALUES (?, ?, ?)`, id, key, value)
	return err
}

// ---- runs ----

func (s *Store) CreateRun(experimentID, userID, runName string, startTime int64, tags []Tag) (*Run, error) {
	if experimentID == "" {
		experimentID = DefaultExperiment
	}
	e, err := s.activeExperiment(experimentID)
	if err != nil {
		return nil, err
	}
	for _, t := range tags {
		if err := checkKey("Tag", t.Key); err != nil {
			return nil, err
		}
		if t.Key == runNameTag && runName != "" && t.Value != runName {
			return nil, invalid("Both 'run_name' argument and 'mlflow.runName' tag are specified, but with different values (run_name='%s', mlflow.runName='%s').", runName, t.Value)
		}
		if t.Key == runNameTag && runName == "" {
			runName = t.Value
		}
	}
	if runName == "" {
		runName = randomName()
	}
	if startTime == 0 {
		startTime = nowMs()
	}
	id := newRunID()
	uri := strings.TrimRight(e.ArtifactLocation, "/") + "/" + id + "/artifacts"
	s.mu.Lock()
	tx, err := s.db.Begin()
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	_, err = tx.Exec(`INSERT INTO runs VALUES (?, ?, ?, ?, 'RUNNING', ?, NULL, ?, ?, NULL)`,
		id, experimentID, runName, userID, startTime, uri, stageActive)
	for _, t := range tags {
		if err == nil && t.Key != runNameTag {
			_, err = tx.Exec(`INSERT OR REPLACE INTO tags VALUES (?, ?, ?)`, id, t.Key, t.Value)
		}
	}
	if err == nil {
		_, err = tx.Exec(`INSERT OR REPLACE INTO tags VALUES (?, ?, ?)`, id, runNameTag, runName)
	}
	if err == nil {
		err = tx.Commit()
	} else {
		tx.Rollback()
	}
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return s.GetRun(id)
}

func (s *Store) runInfo(id string) (*RunInfo, error) {
	var r RunInfo
	var eid int64
	var end sql.NullInt64
	err := s.db.QueryRow(`SELECT run_uuid, experiment_id, run_name, user_id, status, start_time, end_time, artifact_uri, lifecycle_stage
		FROM runs WHERE run_uuid = ?`, id).Scan(&r.RunID, &eid, &r.RunName, &r.UserID, &r.Status, &r.StartTime, &end, &r.ArtifactURI, &r.LifecycleStage)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFound("Run with id=%s not found", id)
	}
	if err != nil {
		return nil, err
	}
	r.RunUUID = r.RunID
	r.ExperimentID = strconv.FormatInt(eid, 10)
	if end.Valid {
		v := end.Int64
		r.EndTime = &v
	}
	return &r, nil
}

func (s *Store) GetRun(id string) (*Run, error) {
	info, err := s.runInfo(id)
	if err != nil {
		return nil, err
	}
	run := &Run{Info: *info}
	if run.Inputs.DatasetInputs, err = s.datasetInputs(id); err != nil {
		return nil, err
	}
	if run.Outputs.ModelOutputs, err = s.runOutputs(id); err != nil {
		return nil, err
	}
	if run.Data.Metrics, err = s.metricRows(`SELECT key, value, is_nan, timestamp, step FROM latest_metrics WHERE run_uuid = ? ORDER BY key`, id); err != nil {
		return nil, err
	}
	if run.Data.Params, err = s.tagRows(`SELECT key, value FROM params WHERE run_uuid = ? ORDER BY key`, id); err != nil {
		return nil, err
	}
	if run.Data.Tags, err = s.tagRows(`SELECT key, value FROM tags WHERE run_uuid = ? ORDER BY key`, id); err != nil {
		return nil, err
	}
	return run, nil
}

func (s *Store) metricRows(q string, args ...any) ([]Metric, error) {
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Metric
	for rows.Next() {
		var m Metric
		var v sql.NullFloat64
		var nan bool
		if err := rows.Scan(&m.Key, &v, &nan, &m.Timestamp, &m.Step); err != nil {
			return nil, err
		}
		m.Value = Float(v.Float64)
		if nan {
			m.Value = Float(math.NaN())
		}
		out = append(out, m)
	}
	return out, nil
}

func (s *Store) activeRun(id string) (*RunInfo, error) {
	info, err := s.runInfo(id)
	if err != nil {
		return nil, err
	}
	if info.LifecycleStage != stageActive {
		return nil, invalid("The run %s must be in the 'active' state. Current state is %s.", id, info.LifecycleStage)
	}
	return info, nil
}

func (s *Store) UpdateRun(id, status string, endTime *int64, runName string) (*RunInfo, error) {
	if _, err := s.activeRun(id); err != nil {
		return nil, err
	}
	if status != "" && !runStatuses[status] {
		return nil, invalid("Invalid run status: %s", status)
	}
	s.mu.Lock()
	tx, err := s.db.Begin()
	if err == nil {
		if status != "" {
			_, err = tx.Exec(`UPDATE runs SET status = ? WHERE run_uuid = ?`, status, id)
		}
		if err == nil && endTime != nil {
			_, err = tx.Exec(`UPDATE runs SET end_time = ? WHERE run_uuid = ?`, *endTime, id)
		}
		if err == nil && runName != "" {
			if _, err = tx.Exec(`UPDATE runs SET run_name = ? WHERE run_uuid = ?`, runName, id); err == nil {
				_, err = tx.Exec(`INSERT OR REPLACE INTO tags VALUES (?, ?, ?)`, id, runNameTag, runName)
			}
		}
		if err == nil {
			err = tx.Commit()
		} else {
			tx.Rollback()
		}
	}
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return s.runInfo(id)
}

func (s *Store) SetRunLifecycle(id string, deleted bool) error {
	info, err := s.runInfo(id)
	if err != nil {
		return err
	}
	to, dt := stageActive, any(nil)
	if deleted {
		to, dt = stageDeleted, nowMs()
	} else if _, err := s.activeExperiment(info.ExperimentID); err != nil {
		return invalid("Cannot restore run %s: its experiment %s is deleted.", id, info.ExperimentID)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err = s.db.Exec(`UPDATE runs SET lifecycle_stage = ?, deleted_time = ? WHERE run_uuid = ?`, to, dt, id)
	return err
}

// LogBatch logs metrics, params and tags in one go: the shape every single-value call takes too.
func (s *Store) LogBatch(id string, metrics []Metric, params []Param, tags []Tag) error {
	if len(metrics) > maxBatchMetrics || len(params) > maxBatchParams || len(tags) > maxBatchTags ||
		len(metrics)+len(params)+len(tags) > maxBatchTotal {
		return invalid("A batch logging request can contain at most %d metrics, %d params and %d tags, and at most %d items in total. Got %d metrics, %d params and %d tags.",
			maxBatchMetrics, maxBatchParams, maxBatchTags, maxBatchTotal, len(metrics), len(params), len(tags))
	}
	if _, err := s.activeRun(id); err != nil {
		return err
	}
	seen := map[string]string{}
	for _, p := range params {
		if err := checkKey("Param", p.Key); err != nil {
			return err
		}
		if len(p.Value) > maxParamValue {
			return invalid("Param value '%s' had length %d, which exceeded length limit of %d", p.Value[:50]+"...", len(p.Value), maxParamValue)
		}
		if v, ok := seen[p.Key]; ok && v != p.Value {
			return invalid("Duplicate parameter keys have been submitted: [%s]. Please ensure the request contains only one param value per param key.", p.Key)
		}
		seen[p.Key] = p.Value
	}
	for _, m := range metrics {
		if err := checkKey("Metric", m.Key); err != nil {
			return err
		}
	}
	for _, t := range tags {
		if err := checkKey("Tag", t.Key); err != nil {
			return err
		}
		if len(t.Value) > maxTagValue {
			return invalid("Tag value exceeded length limit of %d", maxTagValue)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, p := range params {
		var old string
		err := tx.QueryRow(`SELECT value FROM params WHERE run_uuid = ? AND key = ?`, id, p.Key).Scan(&old)
		if err == nil && old != p.Value {
			return invalid("Changing param values is not allowed. Params were already logged='[{'key': '%s', 'old_value': '%s', 'new_value': '%s'}]' for run ID='%s'.", p.Key, old, p.Value, id)
		}
		if errors.Is(err, sql.ErrNoRows) {
			if _, err := tx.Exec(`INSERT INTO params VALUES (?, ?, ?)`, id, p.Key, p.Value); err != nil {
				return err
			}
		}
	}
	for _, m := range metrics {
		if err := logMetric(tx, id, m); err != nil {
			return err
		}
	}
	for _, t := range tags {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO tags VALUES (?, ?, ?)`, id, t.Key, t.Value); err != nil {
			return err
		}
		if t.Key == runNameTag {
			if _, err := tx.Exec(`UPDATE runs SET run_name = ? WHERE run_uuid = ?`, t.Value, id); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func logMetric(tx *sql.Tx, id string, m Metric) error {
	v := float64(m.Value)
	// MLflow's SQL store keeps infinities as the largest finite doubles. Do the same, so
	// runs read back alike from either server.
	if math.IsInf(v, 1) {
		v = math.MaxFloat64
	} else if math.IsInf(v, -1) {
		v = -math.MaxFloat64
	}
	nan := math.IsNaN(v)
	var stored any = v
	if nan {
		stored = nil
	}
	if _, err := tx.Exec(`INSERT OR IGNORE INTO metrics VALUES (?, ?, ?, ?, ?, ?)`, id, m.Key, stored, nan, int64(m.Timestamp), int64(m.Step)); err != nil {
		return err
	}
	if err := logModelMetric(tx, id, m, stored, nan); err != nil {
		return err
	}
	// The latest value is the one with the highest (step, timestamp, value).
	var lv sql.NullFloat64
	var lnan bool
	var lts, lstep int64
	err := tx.QueryRow(`SELECT value, is_nan, timestamp, step FROM latest_metrics WHERE run_uuid = ? AND key = ?`, id, m.Key).Scan(&lv, &lnan, &lts, &lstep)
	newer := errors.Is(err, sql.ErrNoRows)
	if err == nil {
		step, ts := int64(m.Step), int64(m.Timestamp)
		switch {
		case step != lstep:
			newer = step > lstep
		case ts != lts:
			newer = ts > lts
		default:
			newer = nan && !lnan || (!nan && !lnan && v > lv.Float64)
		}
	} else if !newer {
		return err
	}
	if newer {
		_, err = tx.Exec(`INSERT OR REPLACE INTO latest_metrics VALUES (?, ?, ?, ?, ?, ?)`, id, m.Key, stored, nan, int64(m.Timestamp), int64(m.Step))
		return err
	}
	return nil
}

func (s *Store) DeleteTag(id, key string) error {
	if _, err := s.activeRun(id); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.Exec(`DELETE FROM tags WHERE run_uuid = ? AND key = ?`, id, key)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return notFound("No tag with name: %s in run with id %s", key, id)
	}
	return nil
}

// MetricHistory is every value logged for one metric, in step then timestamp order.
func (s *Store) MetricHistory(id, key string) ([]Metric, error) {
	if _, err := s.runInfo(id); err != nil {
		return nil, err
	}
	ms, err := s.metricRows(`SELECT key, value, is_nan, timestamp, step FROM metrics WHERE run_uuid = ? AND key = ?
		ORDER BY step, timestamp, value`, id, key)
	for i := range ms {
		ms[i].RunID = id
	}
	return ms, err
}

// RunCounts is the number of active runs in each experiment.
func (s *Store) RunCounts() (map[string]int, error) {
	rows, err := s.db.Query(`SELECT experiment_id, COUNT(*) FROM runs WHERE lifecycle_stage = ? GROUP BY experiment_id`, stageActive)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[strconv.FormatInt(id, 10)] = n
	}
	return out, nil
}

// ArtifactDir is where a run's artifacts are on disk, under the server's artifact folder,
// or "" if they are somewhere else (an S3 bucket, say).
func ArtifactDir(artifactRoot, artifactURI string) string {
	rest, ok := strings.CutPrefix(artifactURI, "mlflow-artifacts:/")
	if !ok || strings.Contains(rest, "..") {
		return ""
	}
	return filepath.Join(artifactRoot, filepath.FromSlash(strings.TrimPrefix(rest, "/")))
}

// Dataset limits, as in MLflow.
const (
	maxDatasetName   = 500
	maxDatasetDigest = 36
	maxDatasetSource = 65535
	maxDatasetSchema = 1048575
)

// LogInputs records the datasets a run used. A dataset is kept once per experiment, by name
// and digest. Logging the same dataset to a run again changes nothing: the first tags stay.
func (s *Store) LogInputs(runID string, inputs []DatasetInput) error {
	info, err := s.activeRun(runID)
	if err != nil {
		return err
	}
	for _, in := range inputs {
		d := in.Dataset
		switch {
		// Only lengths: MLflow's server takes empty names and digests too.
		case len(d.Name) > maxDatasetName:
			return invalid("Dataset name is longer than %d characters.", maxDatasetName)
		case len(d.Digest) > maxDatasetDigest:
			return invalid("Dataset digest is longer than %d characters.", maxDatasetDigest)
		case len(d.Source) > maxDatasetSource:
			return invalid("Dataset source is longer than %d characters.", maxDatasetSource)
		case d.Schema != nil && len(*d.Schema) > maxDatasetSchema:
			return invalid("Dataset schema is longer than %d characters.", maxDatasetSchema)
		}
		for _, t := range in.Tags {
			if t.Key == "" {
				return invalid("Dataset input tag keys can't be empty.")
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, in := range inputs {
		d := in.Dataset
		var dsID string
		err := tx.QueryRow(`SELECT dataset_uuid FROM datasets WHERE experiment_id = ? AND name = ? AND digest = ?`,
			info.ExperimentID, d.Name, d.Digest).Scan(&dsID)
		if errors.Is(err, sql.ErrNoRows) {
			dsID = newRunID()
			_, err = tx.Exec(`INSERT INTO datasets VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, dsID, info.ExperimentID, d.Name, d.Digest, d.SourceType, d.Source, d.Schema, d.Profile)
		}
		if err != nil {
			return err
		}
		res, err := tx.Exec(`INSERT OR IGNORE INTO inputs VALUES (?, ?, (SELECT COUNT(*) FROM inputs WHERE run_uuid = ?))`, runID, dsID, runID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			continue // already an input of this run
		}
		for _, t := range in.Tags {
			if _, err := tx.Exec(`INSERT OR REPLACE INTO input_tags VALUES (?, ?, ?, ?)`, runID, dsID, t.Key, t.Value); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func (s *Store) datasetInputs(runID string) ([]DatasetInput, error) {
	rows, err := s.db.Query(`SELECT d.dataset_uuid, d.name, d.digest, d.source_type, d.source, d.schema, d.profile
		FROM inputs i JOIN datasets d ON d.dataset_uuid = i.dataset_uuid WHERE i.run_uuid = ? ORDER BY i.seq`, runID)
	if err != nil {
		return nil, err
	}
	var out []DatasetInput
	var ids []string
	for rows.Next() {
		var in DatasetInput
		var id string
		var schema, profile sql.NullString
		if err := rows.Scan(&id, &in.Dataset.Name, &in.Dataset.Digest, &in.Dataset.SourceType, &in.Dataset.Source, &schema, &profile); err != nil {
			rows.Close()
			return nil, err
		}
		if schema.Valid {
			in.Dataset.Schema = &schema.String
		}
		if profile.Valid {
			in.Dataset.Profile = &profile.String
		}
		out = append(out, in)
		ids = append(ids, id)
	}
	rows.Close()
	for i, id := range ids {
		if out[i].Tags, err = s.tagRows(`SELECT key, value FROM input_tags WHERE run_uuid = ? AND dataset_uuid = ? ORDER BY key`, runID, id); err != nil {
			return nil, err
		}
	}
	return out, nil
}
