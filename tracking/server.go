package tracking

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Server serves one store over MLflow's REST API, and its artifacts from a folder.
type Server struct {
	Store     *Store
	Artifacts string // the folder behind mlflow-artifacts:/ URIs
	// Token, if set, must come as "Authorization: Bearer <token>". The mlflow client sends
	// MLFLOW_TRACKING_TOKEN that way.
	Token string
	// Launches, if set, knows the tokens of programs the app started. Their runs get the
	// launch's tags, so every run links back to the command, code and environment behind it.
	Launches Launches
}

// Launches maps a launch's token to the tags its runs get. ok is false for unknown tokens.
type Launches interface {
	LaunchTags(token string) (tags []Tag, ok bool)
}

func bearer(r *http.Request) string {
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}

const (
	apiPrefix      = "/api/2.0/mlflow/"
	ajaxPrefix     = "/ajax-api/2.0/mlflow/"
	artifactPrefix = "/api/2.0/mlflow-artifacts/artifacts"
)

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.Token != "" {
		want := "Bearer " + s.Token
		ok := subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte(want)) == 1
		if !ok && s.Launches != nil {
			_, ok = s.Launches.LaunchTags(bearer(r))
		}
		if !ok {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeError(w, &Error{"UNAUTHENTICATED", "A valid MLFLOW_TRACKING_TOKEN is needed."}, http.StatusUnauthorized)
			return
		}
	}
	path := r.URL.Path
	switch {
	case path == "/health":
		io.WriteString(w, "OK")
	case strings.HasPrefix(path, artifactPrefix):
		s.artifacts(w, r, strings.TrimPrefix(strings.TrimPrefix(path, artifactPrefix), "/"))
	case strings.HasPrefix(path, apiPrefix):
		s.api(w, r, strings.TrimPrefix(path, apiPrefix))
	case strings.HasPrefix(path, ajaxPrefix):
		s.api(w, r, strings.TrimPrefix(path, ajaxPrefix))
	default:
		writeError(w, &Error{EndpointNotFound, "No API endpoint found for " + path}, http.StatusNotFound)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, e *Error, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(e)
}

func fail(w http.ResponseWriter, err error) {
	var e *Error
	if errors.As(err, &e) {
		writeError(w, e, e.status())
		return
	}
	writeError(w, &Error{InternalError, err.Error()}, http.StatusInternalServerError)
}

// request reads a call's arguments: the JSON body for POST, the query string for GET.
type request struct {
	r    *http.Request
	body map[string]json.RawMessage
}

func readRequest(r *http.Request) (*request, error) {
	q := &request{r: r, body: map[string]json.RawMessage{}}
	if r.Method == http.MethodPost || r.Method == http.MethodPatch || r.Method == http.MethodDelete {
		b, err := io.ReadAll(io.LimitReader(r.Body, 64<<20))
		if err != nil {
			return nil, err
		}
		if len(strings.TrimSpace(string(b))) > 0 {
			if err := json.Unmarshal(b, &q.body); err != nil {
				return nil, &Error{BadRequest, "Malformed JSON in request body: " + err.Error()}
			}
		}
	}
	return q, nil
}

func (q *request) str(name string) string {
	if raw, ok := q.body[name]; ok {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			return s
		}
		return strings.Trim(string(raw), `"`)
	}
	return q.r.URL.Query().Get(name)
}

func (q *request) int(name string) (int64, bool, error) {
	if raw, ok := q.body[name]; ok {
		var v Int64
		if err := json.Unmarshal(raw, &v); err != nil {
			return 0, false, invalid("Invalid value for parameter '%s': %s", name, raw)
		}
		return int64(v), true, nil
	}
	if s := q.r.URL.Query().Get(name); s != "" {
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return 0, false, invalid("Invalid value for parameter '%s': %s", name, s)
		}
		return v, true, nil
	}
	return 0, false, nil
}

func (q *request) strings(name string) []string {
	if raw, ok := q.body[name]; ok {
		var list []string
		if json.Unmarshal(raw, &list) == nil {
			return list
		}
		var one string
		if json.Unmarshal(raw, &one) == nil {
			return []string{one}
		}
	}
	return q.r.URL.Query()[name]
}

func (q *request) decode(name string, v any) error {
	raw, ok := q.body[name]
	if !ok {
		return nil
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return invalid("Invalid value for parameter '%s': %v", name, err)
	}
	return nil
}

func required(name, v string) error {
	if v == "" {
		return invalid("Missing value for required parameter '%s'. See the API docs for more information about request parameters.", name)
	}
	return nil
}

// runID takes run_id, or the older run_uuid.
func (q *request) runID() (string, error) {
	id := q.str("run_id")
	if id == "" {
		id = q.str("run_uuid")
	}
	return id, required("run_id", id)
}

type route struct {
	method string
	fn     func(*Server, *request) (any, error)
}

var routes = map[string]route{
	"experiments/create":             {"POST", (*Server).createExperiment},
	"experiments/get":                {"GET", (*Server).getExperiment},
	"experiments/get-by-name":        {"GET", (*Server).getExperimentByName},
	"experiments/search":             {"POST", (*Server).searchExperiments},
	"experiments/update":             {"POST", (*Server).updateExperiment},
	"experiments/delete":             {"POST", (*Server).deleteExperiment},
	"experiments/restore":            {"POST", (*Server).restoreExperiment},
	"experiments/set-experiment-tag": {"POST", (*Server).setExperimentTag},
	"runs/create":                    {"POST", (*Server).createRun},
	"runs/update":                    {"POST", (*Server).updateRun},
	"runs/get":                       {"GET", (*Server).getRun},
	"runs/delete":                    {"POST", (*Server).deleteRun},
	"runs/restore":                   {"POST", (*Server).restoreRun},
	"runs/log-metric":                {"POST", (*Server).logMetric},
	"runs/log-parameter":             {"POST", (*Server).logParam},
	"runs/set-tag":                   {"POST", (*Server).setTag},
	"runs/delete-tag":                {"POST", (*Server).deleteTag},
	"runs/log-batch":                 {"POST", (*Server).logBatch},
	"runs/search":                    {"POST", (*Server).searchRuns},
	"metrics/get-history":            {"GET", (*Server).metricHistory},
	"runs/log-inputs":                {"POST", (*Server).logInputs},
	"runs/outputs":                   {"POST", (*Server).logOutputs},
}

func (s *Server) api(w http.ResponseWriter, r *http.Request, name string) {
	if s.loggedModels(w, r, name) {
		return
	}
	rt, ok := routes[name]
	if !ok {
		writeError(w, &Error{EndpointNotFound, "No API endpoint found for " + r.URL.Path}, http.StatusNotFound)
		return
	}
	// MLflow's server takes search by GET too; everything else must use its method.
	if r.Method != rt.method && !(name == "runs/search" || name == "experiments/search") {
		writeError(w, &Error{EndpointNotFound, r.Method + " is not allowed for " + r.URL.Path}, http.StatusMethodNotAllowed)
		return
	}
	q, err := readRequest(r)
	if err != nil {
		fail(w, err)
		return
	}
	out, err := rt.fn(s, q)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, out)
}

type empty struct{}

func (s *Server) createExperiment(q *request) (any, error) {
	var tags []Tag
	if err := q.decode("tags", &tags); err != nil {
		return nil, err
	}
	name := q.str("name")
	if err := required("name", name); err != nil {
		return nil, err
	}
	id, err := s.Store.CreateExperiment(name, q.str("artifact_location"), tags)
	return map[string]string{"experiment_id": id}, err
}

func (s *Server) getExperiment(q *request) (any, error) {
	id := q.str("experiment_id")
	if err := required("experiment_id", id); err != nil {
		return nil, err
	}
	e, err := s.Store.GetExperiment(id)
	return map[string]any{"experiment": e}, err
}

func (s *Server) getExperimentByName(q *request) (any, error) {
	name := q.str("experiment_name")
	if err := required("experiment_name", name); err != nil {
		return nil, err
	}
	e, err := s.Store.GetExperimentByName(name)
	return map[string]any{"experiment": e}, err
}

func (s *Server) searchExperiments(q *request) (any, error) {
	max, _, err := q.int("max_results")
	if err != nil {
		return nil, err
	}
	list, next, err := s.Store.SearchExperiments(q.str("filter"), q.str("view_type"), int(max), q.strings("order_by"), q.str("page_token"))
	if err != nil {
		return nil, err
	}
	out := map[string]any{"experiments": list}
	if list == nil {
		out["experiments"] = []Experiment{}
	}
	if next != "" {
		out["next_page_token"] = next
	}
	return out, nil
}

func (s *Server) updateExperiment(q *request) (any, error) {
	id := q.str("experiment_id")
	if err := required("experiment_id", id); err != nil {
		return nil, err
	}
	if name := q.str("new_name"); name != "" {
		return empty{}, s.Store.RenameExperiment(id, name)
	}
	return empty{}, nil
}

func (s *Server) deleteExperiment(q *request) (any, error) {
	id := q.str("experiment_id")
	if err := required("experiment_id", id); err != nil {
		return nil, err
	}
	return empty{}, s.Store.SetExperimentLifecycle(id, true)
}

func (s *Server) restoreExperiment(q *request) (any, error) {
	id := q.str("experiment_id")
	if err := required("experiment_id", id); err != nil {
		return nil, err
	}
	return empty{}, s.Store.SetExperimentLifecycle(id, false)
}

func (s *Server) setExperimentTag(q *request) (any, error) {
	id := q.str("experiment_id")
	if err := required("experiment_id", id); err != nil {
		return nil, err
	}
	return empty{}, s.Store.SetExperimentTag(id, q.str("key"), q.str("value"))
}

func (s *Server) createRun(q *request) (any, error) {
	var tags []Tag
	if err := q.decode("tags", &tags); err != nil {
		return nil, err
	}
	start, _, err := q.int("start_time")
	if err != nil {
		return nil, err
	}
	if s.Launches != nil {
		// The launch's tags win: the client would name the copy of the script it ran,
		// not the project file.
		if extra, ok := s.Launches.LaunchTags(bearer(q.r)); ok {
			ours := map[string]bool{}
			for _, t := range extra {
				ours[t.Key] = true
			}
			kept := extra
			for _, t := range tags {
				if !ours[t.Key] {
					kept = append(kept, t)
				}
			}
			tags = kept
		}
	}
	run, err := s.Store.CreateRun(q.str("experiment_id"), q.str("user_id"), q.str("run_name"), start, tags)
	return map[string]any{"run": run}, err
}

func (s *Server) updateRun(q *request) (any, error) {
	id, err := q.runID()
	if err != nil {
		return nil, err
	}
	end, has, err := q.int("end_time")
	if err != nil {
		return nil, err
	}
	var endp *int64
	if has {
		endp = &end
	}
	info, err := s.Store.UpdateRun(id, q.str("status"), endp, q.str("run_name"))
	return map[string]any{"run_info": info}, err
}

func (s *Server) getRun(q *request) (any, error) {
	id, err := q.runID()
	if err != nil {
		return nil, err
	}
	run, err := s.Store.GetRun(id)
	return map[string]any{"run": run}, err
}

func (s *Server) deleteRun(q *request) (any, error) {
	id, err := q.runID()
	if err != nil {
		return nil, err
	}
	return empty{}, s.Store.SetRunLifecycle(id, true)
}

func (s *Server) restoreRun(q *request) (any, error) {
	id, err := q.runID()
	if err != nil {
		return nil, err
	}
	return empty{}, s.Store.SetRunLifecycle(id, false)
}

func (s *Server) logMetric(q *request) (any, error) {
	id, err := q.runID()
	if err != nil {
		return nil, err
	}
	var m Metric
	m.Key = q.str("key")
	if err := q.decode("value", &m.Value); err != nil {
		return nil, err
	}
	if _, ok := q.body["value"]; !ok {
		return nil, required("value", "")
	}
	ts, has, err := q.int("timestamp")
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, required("timestamp", "")
	}
	step, _, err := q.int("step")
	if err != nil {
		return nil, err
	}
	m.Timestamp, m.Step = Int64(ts), Int64(step)
	m.ModelID, m.DatasetName, m.DatasetDigest = q.str("model_id"), q.str("dataset_name"), q.str("dataset_digest")
	return empty{}, s.Store.LogBatch(id, []Metric{m}, nil, nil)
}

func (s *Server) logParam(q *request) (any, error) {
	id, err := q.runID()
	if err != nil {
		return nil, err
	}
	return empty{}, s.Store.LogBatch(id, nil, []Param{{Key: q.str("key"), Value: q.str("value")}}, nil)
}

func (s *Server) setTag(q *request) (any, error) {
	id, err := q.runID()
	if err != nil {
		return nil, err
	}
	return empty{}, s.Store.LogBatch(id, nil, nil, []Tag{{Key: q.str("key"), Value: q.str("value")}})
}

func (s *Server) deleteTag(q *request) (any, error) {
	id, err := q.runID()
	if err != nil {
		return nil, err
	}
	return empty{}, s.Store.DeleteTag(id, q.str("key"))
}

func (s *Server) logBatch(q *request) (any, error) {
	id, err := q.runID()
	if err != nil {
		return nil, err
	}
	var ms []Metric
	var ps []Param
	var ts []Tag
	if err := q.decode("metrics", &ms); err != nil {
		return nil, err
	}
	if err := q.decode("params", &ps); err != nil {
		return nil, err
	}
	if err := q.decode("tags", &ts); err != nil {
		return nil, err
	}
	return empty{}, s.Store.LogBatch(id, ms, ps, ts)
}

func (s *Server) searchRuns(q *request) (any, error) {
	max, _, err := q.int("max_results")
	if err != nil {
		return nil, err
	}
	runs, next, err := s.Store.SearchRuns(q.strings("experiment_ids"), q.str("filter"), q.str("run_view_type"), int(max), q.strings("order_by"), q.str("page_token"))
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	if len(runs) > 0 {
		out["runs"] = runs
	}
	if next != "" {
		out["next_page_token"] = next
	}
	return out, nil
}

func (s *Server) metricHistory(q *request) (any, error) {
	id, err := q.runID()
	if err != nil {
		return nil, err
	}
	key := q.str("metric_key")
	if err := required("metric_key", key); err != nil {
		return nil, err
	}
	ms, err := s.Store.MetricHistory(id, key)
	if err != nil {
		return nil, err
	}
	max, _, err := q.int("max_results")
	if err != nil {
		return nil, err
	}
	if max == 0 {
		max = 25000
	}
	list, next, err := page(ms, q.str("page_token"), int(max))
	if err != nil {
		return nil, err
	}
	out := map[string]any{"metrics": list}
	if next != "" {
		out["next_page_token"] = next
	}
	return out, nil
}

// ---- artifacts: mlflow-artifacts:/<experiment>/<run>/artifacts/... maps to a folder ----

func (s *Server) artifactPath(rel string) (string, error) {
	rel, err := url.PathUnescape(rel)
	if err != nil {
		return "", invalid("Invalid artifact path")
	}
	clean := filepath.Clean(filepath.FromSlash("/" + rel))
	if strings.Contains(rel, "..") && clean != filepath.FromSlash("/"+rel) {
		return "", invalid("Invalid artifact path: '%s'", rel)
	}
	full := filepath.Join(s.Artifacts, clean)
	back, err := filepath.Rel(s.Artifacts, full)
	if err != nil || back == ".." || strings.HasPrefix(back, ".."+string(filepath.Separator)) {
		return "", invalid("Invalid artifact path: '%s'", rel)
	}
	return full, nil
}

type fileInfo struct {
	Path     string `json:"path"`
	IsDir    bool   `json:"is_dir"`
	FileSize *int64 `json:"file_size,omitempty"`
}

func (s *Server) artifacts(w http.ResponseWriter, r *http.Request, rel string) {
	if s.Artifacts == "" {
		writeError(w, &Error{EndpointNotFound, "This server doesn't serve artifacts."}, http.StatusNotFound)
		return
	}
	if rel == "" && r.Method == http.MethodGet {
		s.listArtifacts(w, r.URL.Query().Get("path"))
		return
	}
	full, err := s.artifactPath(rel)
	if err != nil {
		fail(w, err)
		return
	}
	switch r.Method {
	case http.MethodPut:
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			fail(w, err)
			return
		}
		tmp, err := os.CreateTemp(filepath.Dir(full), ".upload-*")
		if err != nil {
			fail(w, err)
			return
		}
		_, err = io.Copy(tmp, r.Body)
		if cerr := tmp.Close(); err == nil {
			err = cerr
		}
		if err == nil {
			err = os.Rename(tmp.Name(), full)
		}
		if err != nil {
			os.Remove(tmp.Name())
			fail(w, err)
			return
		}
		writeJSON(w, empty{})
	case http.MethodGet:
		info, err := os.Stat(full)
		if err != nil || info.IsDir() {
			fail(w, notFound("Artifact '%s' does not exist", rel))
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeFile(w, r, full)
	case http.MethodDelete:
		if err := os.RemoveAll(full); err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, empty{})
	default:
		writeError(w, &Error{EndpointNotFound, r.Method + " is not allowed here"}, http.StatusMethodNotAllowed)
	}
}

func (s *Server) listArtifacts(w http.ResponseWriter, rel string) {
	dir, err := s.artifactPath(rel)
	if err != nil {
		fail(w, err)
		return
	}
	files := []fileInfo{}
	info, err := os.Stat(dir)
	switch {
	case err != nil:
	case !info.IsDir():
		size := info.Size()
		files = append(files, fileInfo{Path: filepath.Base(dir), FileSize: &size})
	default:
		items, _ := os.ReadDir(dir)
		for _, it := range items {
			if strings.HasPrefix(it.Name(), ".upload-") {
				continue
			}
			f := fileInfo{Path: it.Name(), IsDir: it.IsDir()}
			if !it.IsDir() {
				if i, err := it.Info(); err == nil {
					size := i.Size()
					f.FileSize = &size
				}
			}
			files = append(files, f)
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	writeJSON(w, map[string]any{"files": files})
}

func (s *Server) logInputs(q *request) (any, error) {
	id, err := q.runID()
	if err != nil {
		return nil, err
	}
	var inputs []DatasetInput
	if err := q.decode("datasets", &inputs); err != nil {
		return nil, err
	}
	return map[string]any{}, s.Store.LogInputs(id, inputs)
}

func (s *Server) logOutputs(q *request) (any, error) {
	id, err := q.runID()
	if err != nil {
		return nil, err
	}
	var outs []ModelOutput
	if err := q.decode("models", &outs); err != nil {
		return nil, err
	}
	return empty{}, s.Store.LogOutputs(id, outs)
}
