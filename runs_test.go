package main

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestTrackingServerPerProject(t *testing.T) {
	a, root := project(t)
	defer a.tracking.stop()
	info, err := a.TrackingInfo(root)
	if err != nil {
		t.Fatal(err)
	}
	get := func(url, token string) int {
		req, _ := http.NewRequest("GET", url+"/api/2.0/mlflow/experiments/get?experiment_id=0", nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return -1
		}
		res.Body.Close()
		return res.StatusCode
	}
	if c := get(info.URI, info.Token); c != 200 {
		t.Fatalf("with the token: %d", c)
	}
	if c := get(info.URI, ""); c != 401 {
		t.Fatalf("without it: %d", c)
	}
	if _, err := os.Stat(filepath.Join(root, "runs", "mlflow.db")); err != nil {
		t.Fatal("the store is in runs/")
	}
	again, _ := a.TrackingInfo(root)
	if again.URI != info.URI {
		t.Fatal("the same project keeps its server")
	}
	// Another project: the first server stops.
	_, other := project(t)
	if _, err := a.TrackingInfo(other); err != nil {
		t.Fatal(err)
	}
	if c := get(info.URI, info.Token); c != -1 {
		t.Fatalf("the old server still answers: %d", c)
	}
	if _, err := a.TrackingInfo(t.TempDir()); err == nil {
		t.Fatal("a folder that isn't a project is refused")
	}
}
