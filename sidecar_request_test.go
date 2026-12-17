package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 202 Accepted (a kernel run, a background job) is a success. 4xx and 5xx carry FastAPI's message.
func TestSidecarRequestStatuses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/ok":
			w.Write([]byte(`{"a":1}`))
		case "/accepted":
			w.WriteHeader(202)
			w.Write([]byte(`{"id":"r1"}`))
		default:
			w.WriteHeader(400)
			w.Write([]byte(`{"detail":"There is no code to run."}`))
		}
	}))
	defer srv.Close()
	_, portStr, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	port := 0
	for _, c := range portStr {
		port = port*10 + int(c-'0')
	}
	s := &Sidecar{token: "tok"}
	ctx := context.Background()
	if b, err := s.request(ctx, port, "GET", "/ok", ""); err != nil || string(b) != `{"a":1}` {
		t.Fatalf("200: %s %v", b, err)
	}
	if b, err := s.request(ctx, port, "POST", "/accepted", "{}"); err != nil || string(b) != `{"id":"r1"}` {
		t.Fatalf("202 should succeed: %s %v", b, err)
	}
	if _, err := s.request(ctx, port, "POST", "/bad", "{}"); err == nil || !strings.Contains(err.Error(), "There is no code to run.") {
		t.Fatalf("400 should fail with the detail: %v", err)
	}
}
