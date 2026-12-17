package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"research-companion/tracking"
)

// Each open project gets its own MLflow-compatible tracking server on a random local port.
// Runs go in <project>/runs/mlflow.db and artifacts in <project>/runs/artifacts. Code in the
// app's terminals and kernels finds it through MLFLOW_TRACKING_URI and MLFLOW_TRACKING_TOKEN.

type trackingServer struct {
	root  string
	store *tracking.Store
	srv   *http.Server
	url   string
	token string
}

type trackers struct {
	mu  sync.Mutex
	cur *trackingServer
}

// TrackingInfo is how code reaches the open project's tracking server.
type TrackingInfo struct {
	URI   string `json:"uri"`
	Token string `json:"token"`
	Store string `json:"store"` // the SQLite file
}

func (t *trackers) get(root string) (*trackingServer, error) {
	p, err := readProject(root)
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.cur != nil && t.cur.root == p.Path {
		return t.cur, nil
	}
	t.stopLocked()
	dir := filepath.Join(p.Path, "runs")
	if err := os.MkdirAll(filepath.Join(dir, "artifacts"), 0o755); err != nil {
		return nil, err
	}
	store, err := tracking.Open(filepath.Join(dir, "mlflow.db"))
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		store.Close()
		return nil, err
	}
	ts := &trackingServer{root: p.Path, store: store, url: "http://" + ln.Addr().String(), token: newToken()}
	ts.srv = &http.Server{
		Handler:           &tracking.Server{Store: store, Artifacts: filepath.Join(dir, "artifacts"), Token: ts.token},
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		if err := ts.srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			println("tracking server:", err.Error())
		}
	}()
	t.cur = ts
	return ts, nil
}

func (t *trackers) stopLocked() {
	if t.cur == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	t.cur.srv.Shutdown(ctx)
	t.cur.store.Close()
	t.cur = nil
}

func (t *trackers) stop() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.stopLocked()
}

// env is what a program needs to log runs to the project.
func (ts *trackingServer) env() []string {
	return []string{"MLFLOW_TRACKING_URI=" + ts.url, "MLFLOW_TRACKING_TOKEN=" + ts.token}
}

// TrackingInfo starts the project's tracking server if it isn't running, and says how to reach it.
func (a *App) TrackingInfo(root string) (TrackingInfo, error) {
	ts, err := a.tracking.get(root)
	if err != nil {
		return TrackingInfo{}, err
	}
	return TrackingInfo{URI: ts.url, Token: ts.token, Store: filepath.Join(ts.root, "runs", "mlflow.db")}, nil
}
