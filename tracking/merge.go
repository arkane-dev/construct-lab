package tracking

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
)

// Merge brings the runs of another store into this one: the store a job on a cluster
// wrote, say. Experiments match by name and are made when missing. Run and model ids stay
// the same, so a run id the job printed still finds its run. A run or model already here is
// replaced, so merging the same file twice gives the same result. tags go on every run.
//
// The other store's artifacts are not moved: Merge returns the artifact URIs that change,
// and the caller moves each folder (ArtifactDir of the old URI under the other store's
// root, to ArtifactDir of the new one under this store's root).

type Move struct{ From, To string }

type Merged struct {
	Runs  []string `json:"runs"`
	Moves []Move   `json:"-"`
}

// Copied tables, by the column that names the run or model. The schema is this package's
// own on both sides, so whole rows copy.
var (
	runTables   = []string{"params", "tags", "metrics", "latest_metrics", "run_outputs"}
	modelTables = []string{"logged_model_params", "logged_model_tags", "logged_model_metrics"}
)

func (s *Store) Merge(srcPath string, tags []Tag) (*Merged, error) {
	// Opening the other store once brings its schema up to date and, on close, folds its
	// write-ahead log into the main file.
	other, err := Open(srcPath)
	if err != nil {
		return nil, err
	}
	other.Close()
	// ATTACH holds for one connection only, so everything runs on one.
	ctx := context.Background()
	s.mu.Lock()
	defer s.mu.Unlock()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `ATTACH DATABASE ? AS src`, srcPath); err != nil {
		return nil, fmt.Errorf("open %s: %w", srcPath, err)
	}
	defer conn.ExecContext(ctx, `DETACH DATABASE src`)
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	out := &Merged{Runs: []string{}}

	// Experiments: by name.
	type exp struct {
		id       int64
		name     string
		location string
	}
	var srcExps []exp
	rows, err := tx.Query(`SELECT experiment_id, name, artifact_location FROM src.experiments`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var e exp
		rows.Scan(&e.id, &e.name, &e.location)
		srcExps = append(srcExps, e)
	}
	rows.Close()
	expMap := map[int64]exp{} // src id -> this store's experiment
	for _, e := range srcExps {
		var d exp
		err := tx.QueryRow(`SELECT experiment_id, name, artifact_location FROM experiments WHERE name = ?`, e.name).Scan(&d.id, &d.name, &d.location)
		if err == sql.ErrNoRows {
			now := nowMs()
			res, err := tx.Exec(`INSERT INTO experiments (name, artifact_location, lifecycle_stage, creation_time, last_update_time)
				SELECT name, '', lifecycle_stage, creation_time, ? FROM src.experiments WHERE experiment_id = ?`, now, e.id)
			if err != nil {
				return nil, err
			}
			d.id, _ = res.LastInsertId()
			d.name = e.name
			d.location = "mlflow-artifacts:/" + strconv.FormatInt(d.id, 10)
			if _, err := tx.Exec(`UPDATE experiments SET artifact_location = ? WHERE experiment_id = ?`, d.location, d.id); err != nil {
				return nil, err
			}
		} else if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO experiment_tags SELECT ?, key, value FROM src.experiment_tags WHERE experiment_id = ?`, d.id, e.id); err != nil {
			return nil, err
		}
		expMap[e.id] = d
	}
	// A URI under the old experiment's folder moves under the new one's.
	remap := func(srcExp int64, uri string) string {
		var from string
		for _, e := range srcExps {
			if e.id == srcExp {
				from = e.location
			}
		}
		to := expMap[srcExp].location
		if from != "" && strings.HasPrefix(uri, strings.TrimRight(from, "/")+"/") {
			return strings.TrimRight(to, "/") + strings.TrimPrefix(uri, strings.TrimRight(from, "/"))
		}
		return uri
	}

	// Runs.
	type run struct {
		id  string
		exp int64
		uri string
	}
	var runs []run
	rows, err = tx.Query(`SELECT run_uuid, experiment_id, artifact_uri FROM src.runs`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var r run
		rows.Scan(&r.id, &r.exp, &r.uri)
		runs = append(runs, r)
	}
	rows.Close()
	for _, r := range runs {
		d, ok := expMap[r.exp]
		if !ok {
			continue // a run with no experiment: nothing to file it under
		}
		uri := remap(r.exp, r.uri)
		for _, t := range append([]string{"runs", "inputs", "input_tags"}, runTables...) {
			if _, err := tx.Exec(`DELETE FROM `+t+` WHERE run_uuid = ?`, r.id); err != nil {
				return nil, err
			}
		}
		if _, err := tx.Exec(`INSERT INTO runs SELECT run_uuid, ?, run_name, user_id, status, start_time, end_time, ?, lifecycle_stage, deleted_time
			FROM src.runs WHERE run_uuid = ?`, d.id, uri, r.id); err != nil {
			return nil, err
		}
		for _, t := range runTables {
			if _, err := tx.Exec(`INSERT INTO `+t+` SELECT * FROM src.`+t+` WHERE run_uuid = ?`, r.id); err != nil {
				return nil, fmt.Errorf("%s: %w", t, err)
			}
		}
		for _, tag := range tags {
			if _, err := tx.Exec(`INSERT OR REPLACE INTO tags VALUES (?, ?, ?)`, r.id, tag.Key, tag.Value); err != nil {
				return nil, err
			}
		}
		// Datasets are kept once per experiment, by name and digest.
		type input struct {
			ds   string
			seq  int64
			name string
			dig  string
		}
		var ins []input
		irows, err := tx.Query(`SELECT i.dataset_uuid, i.seq, d.name, d.digest FROM src.inputs i
			JOIN src.datasets d ON d.dataset_uuid = i.dataset_uuid WHERE i.run_uuid = ?`, r.id)
		if err != nil {
			return nil, err
		}
		for irows.Next() {
			var in input
			irows.Scan(&in.ds, &in.seq, &in.name, &in.dig)
			ins = append(ins, in)
		}
		irows.Close()
		for _, in := range ins {
			var here string
			err := tx.QueryRow(`SELECT dataset_uuid FROM datasets WHERE experiment_id = ? AND name = ? AND digest = ?`, d.id, in.name, in.dig).Scan(&here)
			if err == sql.ErrNoRows {
				here = in.ds
				if _, err := tx.Exec(`INSERT OR REPLACE INTO datasets SELECT dataset_uuid, ?, name, digest, source_type, source, schema, profile
					FROM src.datasets WHERE dataset_uuid = ?`, d.id, in.ds); err != nil {
					return nil, err
				}
			} else if err != nil {
				return nil, err
			}
			if _, err := tx.Exec(`INSERT OR REPLACE INTO inputs VALUES (?, ?, ?)`, r.id, here, in.seq); err != nil {
				return nil, err
			}
			if _, err := tx.Exec(`INSERT OR REPLACE INTO input_tags SELECT run_uuid, ?, key, value FROM src.input_tags
				WHERE run_uuid = ? AND dataset_uuid = ?`, here, r.id, in.ds); err != nil {
				return nil, err
			}
		}
		out.Runs = append(out.Runs, r.id)
		out.Moves = append(out.Moves, Move{r.uri, uri})
	}

	// Logged models.
	type model struct {
		id  string
		exp int64
		uri string
	}
	var models []model
	rows, err = tx.Query(`SELECT model_id, experiment_id, artifact_uri FROM src.logged_models`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var m model
		rows.Scan(&m.id, &m.exp, &m.uri)
		models = append(models, m)
	}
	rows.Close()
	for _, m := range models {
		d, ok := expMap[m.exp]
		if !ok {
			continue
		}
		uri := remap(m.exp, m.uri)
		for _, t := range append([]string{"logged_models"}, modelTables...) {
			if _, err := tx.Exec(`DELETE FROM `+t+` WHERE model_id = ?`, m.id); err != nil {
				return nil, err
			}
		}
		if _, err := tx.Exec(`INSERT INTO logged_models SELECT model_id, ?, name, ?, status, status_message, model_type,
			source_run_id, creation_ms, updated_ms, lifecycle_stage FROM src.logged_models WHERE model_id = ?`, d.id, uri, m.id); err != nil {
			return nil, err
		}
		for _, t := range modelTables {
			if _, err := tx.Exec(`INSERT INTO `+t+` SELECT * FROM src.`+t+` WHERE model_id = ?`, m.id); err != nil {
				return nil, fmt.Errorf("%s: %w", t, err)
			}
		}
		out.Moves = append(out.Moves, Move{m.uri, uri})
	}
	return out, tx.Commit()
}
