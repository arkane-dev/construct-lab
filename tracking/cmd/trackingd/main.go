// trackingd runs the tracking server on its own, for the conformance suite and for debugging.
// The app runs the same server in-process for each open project, and runs this binary
// beside each job it sends to a cluster.
package main

import (
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"

	"research-companion/tracking"
)

func main() {
	db := flag.String("db", "mlflow.db", "SQLite file")
	art := flag.String("artifacts", "artifacts", "artifact folder")
	addr := flag.String("addr", "127.0.0.1:5000", "listen address")
	verbose := flag.Bool("v", false, "log each request")
	portFile := flag.String("portfile", "", "write the port here once listening (for -addr host:0)")
	flag.Parse()
	store, err := tracking.Open(*db)
	if err != nil {
		log.Fatal(err)
	}
	os.MkdirAll(*art, 0o755)
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	log.Printf("tracking server on %s", ln.Addr())
	if *portFile != "" {
		// Written then renamed, so a reader never sees half a number.
		tmp := *portFile + ".tmp"
		if err := os.WriteFile(tmp, []byte(strconv.Itoa(port)), 0o644); err != nil {
			log.Fatal(err)
		}
		if err := os.Rename(tmp, *portFile); err != nil {
			log.Fatal(err)
		}
	}
	var h http.Handler = &tracking.Server{Store: store, Artifacts: *art, Token: os.Getenv("MLFLOW_TRACKING_TOKEN")}
	if *verbose {
		inner := h
		h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			log.Printf("%s %s", r.Method, r.URL)
			inner.ServeHTTP(w, r)
		})
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(srv.Serve(ln))
}
