// Package tracking is an MLflow-compatible tracking server: MLflow's REST API 2.0 for
// experiments, runs, params, metrics, tags and artifacts, stored in SQLite.
//
// User code logs with the real mlflow client (mlflow-skinny), pointed here by
// MLFLOW_TRACKING_URI, so the same code runs against any MLflow server. The model
// registry, tracing and logged models are out of scope.
package tracking

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
)

// Int64 reads a JSON number or a numeric string: protobuf's JSON form allows both.
type Int64 int64

func (i *Int64) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		*i = 0
		return nil
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		f, ferr := strconv.ParseFloat(s, 64)
		if ferr != nil {
			return fmt.Errorf("not an integer: %s", s)
		}
		v = int64(f)
	}
	*i = Int64(v)
	return nil
}

// Float is a double that also reads and writes "NaN", "Infinity" and "-Infinity",
// as protobuf's JSON form does.
type Float float64

func (f *Float) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	switch s {
	case "NaN", "nan":
		*f = Float(math.NaN())
	case "Infinity", "inf", "+Infinity":
		*f = Float(math.Inf(1))
	case "-Infinity", "-inf":
		*f = Float(math.Inf(-1))
	default:
		v, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return fmt.Errorf("not a number: %s", s)
		}
		*f = Float(v)
	}
	return nil
}

func (f Float) MarshalJSON() ([]byte, error) {
	v := float64(f)
	switch {
	case math.IsNaN(v):
		return []byte(`"NaN"`), nil
	case math.IsInf(v, 1):
		return []byte(`"Infinity"`), nil
	case math.IsInf(v, -1):
		return []byte(`"-Infinity"`), nil
	}
	return json.Marshal(v)
}

type Tag struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type Param = Tag

type Metric struct {
	Key       string `json:"key"`
	Value     Float  `json:"value"`
	Timestamp Int64  `json:"timestamp"`
	Step      Int64  `json:"step"`
	RunID     string `json:"run_id,omitempty"`
	// Set when the metric was logged for a logged model, and for a dataset.
	ModelID       string `json:"model_id,omitempty"`
	DatasetName   string `json:"dataset_name,omitempty"`
	DatasetDigest string `json:"dataset_digest,omitempty"`
}

type Experiment struct {
	ExperimentID     string `json:"experiment_id"`
	Name             string `json:"name"`
	ArtifactLocation string `json:"artifact_location"`
	LifecycleStage   string `json:"lifecycle_stage"`
	LastUpdateTime   int64  `json:"last_update_time"`
	CreationTime     int64  `json:"creation_time"`
	Tags             []Tag  `json:"tags,omitempty"`
}

type RunInfo struct {
	RunID          string `json:"run_id"`
	RunUUID        string `json:"run_uuid"`
	RunName        string `json:"run_name"`
	ExperimentID   string `json:"experiment_id"`
	UserID         string `json:"user_id"`
	Status         string `json:"status"`
	StartTime      int64  `json:"start_time"`
	EndTime        *int64 `json:"end_time,omitempty"`
	ArtifactURI    string `json:"artifact_uri"`
	LifecycleStage string `json:"lifecycle_stage"`
}

type RunData struct {
	Metrics []Metric `json:"metrics,omitempty"`
	Params  []Param  `json:"params,omitempty"`
	Tags    []Tag    `json:"tags,omitempty"`
}

type Run struct {
	Info    RunInfo    `json:"info"`
	Data    RunData    `json:"data"`
	Inputs  RunInputs  `json:"inputs"`
	Outputs RunOutputs `json:"outputs"`
}

// RunInputs are the datasets a run used, logged with mlflow.log_input.
type RunInputs struct {
	DatasetInputs []DatasetInput `json:"dataset_inputs,omitempty"`
}

type DatasetInput struct {
	Tags    []Tag   `json:"tags,omitempty"`
	Dataset Dataset `json:"dataset"`
}

// Dataset is MLflow's record of a dataset: where it came from and a digest of its content.
// The data itself stays where it is.
type Dataset struct {
	Name       string  `json:"name"`
	Digest     string  `json:"digest"`
	SourceType string  `json:"source_type"`
	Source     string  `json:"source"`
	Schema     *string `json:"schema,omitempty"`
	Profile    *string `json:"profile,omitempty"`
}

// The tag that holds a dataset input's context, such as "training" or "eval".
const datasetContextTag = "mlflow.data.context"

// MLflow's error codes, with the HTTP status each one gets.
const (
	InvalidParameterValue = "INVALID_PARAMETER_VALUE"
	ResourceAlreadyExists = "RESOURCE_ALREADY_EXISTS"
	ResourceDoesNotExist  = "RESOURCE_DOES_NOT_EXIST"
	EndpointNotFound      = "ENDPOINT_NOT_FOUND"
	BadRequest            = "BAD_REQUEST"
	InternalError         = "INTERNAL_ERROR"
)

// Error is an MLflow API error: {"error_code": ..., "message": ...}.
type Error struct {
	Code    string `json:"error_code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func (e *Error) status() int {
	switch e.Code {
	case ResourceDoesNotExist, EndpointNotFound:
		return http.StatusNotFound
	case InternalError:
		return http.StatusInternalServerError
	}
	return http.StatusBadRequest
}

func invalid(format string, a ...any) error {
	return &Error{InvalidParameterValue, fmt.Sprintf(format, a...)}
}

func notFound(format string, a ...any) error {
	return &Error{ResourceDoesNotExist, fmt.Sprintf(format, a...)}
}

func exists(format string, a ...any) error {
	return &Error{ResourceAlreadyExists, fmt.Sprintf(format, a...)}
}
