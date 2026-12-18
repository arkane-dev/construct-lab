package tracking

import (
	"path/filepath"
	"testing"
)

func TestMergeBringsRunsOver(t *testing.T) {
	dir := t.TempDir()
	src, err := Open(filepath.Join(dir, "src.db"))
	if err != nil {
		t.Fatal(err)
	}
	eid, _ := src.CreateExperiment("sweep", "", []Tag{{"team", "a"}})
	run, err := src.CreateRun(eid, "me", "r1", 0, []Tag{{"k", "v"}})
	if err != nil {
		t.Fatal(err)
	}
	id := run.Info.RunID
	if err := src.LogBatch(id, []Metric{{Key: "loss", Value: 0.5, Timestamp: 1, Step: 0}, {Key: "loss", Value: 0.25, Timestamp: 2, Step: 1}},
		[]Param{{"lr", "0.1"}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := src.LogInputs(id, []DatasetInput{{Dataset: Dataset{Name: "train", Digest: "abc", SourceType: "local", Source: "data/x"}}}); err != nil {
		t.Fatal(err)
	}
	m, err := src.CreateLoggedModel(eid, "net", "", id, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	end := int64(5)
	src.UpdateRun(id, "FINISHED", &end, "")
	src.Close()

	dst, err := Open(filepath.Join(dir, "dst.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	dst.CreateExperiment("other", "", nil) // ids differ between the stores
	dst.CreateExperiment("more", "", nil)
	for i := 0; i < 2; i++ { // twice: the second merge replaces, not duplicates
		got, err := dst.Merge(filepath.Join(dir, "src.db"), []Tag{{"rc.launch", "L1"}})
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Runs) != 1 || got.Runs[0] != id {
			t.Fatalf("runs %v", got.Runs)
		}
		if len(got.Moves) != 2 || got.Moves[0].From != "mlflow-artifacts:/1/"+id+"/artifacts" || got.Moves[0].To != "mlflow-artifacts:/3/"+id+"/artifacts" {
			t.Fatalf("moves %+v", got.Moves)
		}
	}
	e, err := dst.GetExperimentByName("sweep")
	if err != nil || e.ExperimentID != "3" {
		t.Fatalf("experiment %+v %v", e, err)
	}
	r, err := dst.GetRun(id)
	if err != nil {
		t.Fatal(err)
	}
	if r.Info.ExperimentID != "3" || r.Info.Status != "FINISHED" || r.Info.ArtifactURI != "mlflow-artifacts:/3/"+id+"/artifacts" {
		t.Fatalf("run info %+v", r.Info)
	}
	tags := map[string]string{}
	for _, tg := range r.Data.Tags {
		tags[tg.Key] = tg.Value
	}
	if tags["k"] != "v" || tags["rc.launch"] != "L1" {
		t.Fatalf("tags %v", tags)
	}
	if len(r.Data.Params) != 1 || len(r.Data.Metrics) != 1 || r.Data.Metrics[0].Value != 0.25 {
		t.Fatalf("data %+v", r.Data)
	}
	hist, _ := dst.MetricHistory(id, "loss")
	if len(hist) != 2 {
		t.Fatalf("history %v", hist)
	}
	if len(r.Inputs.DatasetInputs) != 1 {
		t.Fatalf("inputs %+v", r.Inputs)
	}
	got, err := dst.GetLoggedModel(m.Info.ModelID)
	if err != nil || got.Info.ExperimentID != "3" {
		t.Fatalf("model %+v %v", got, err)
	}
}
