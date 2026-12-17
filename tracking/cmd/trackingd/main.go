// trackingd runs the tracking server on its own, for the conformance suite and for debugging.
// The app runs the same server in-process for each open project.
package main

import (
	"flag"
	"log"
	"net/http"
	"os"

	"research-companion/tracking"
)

func main() {
	db := flag.String("db", "mlflow.db", "SQLite file")
	art := flag.String("artifacts", "artifacts", "artifact folder")
	addr := flag.String("addr", "127.0.0.1:5000", "listen address")
	verbose := flag.Bool("v", false, "log each request")
	flag.Parse()
	store, err := tracking.Open(*db)
	if err != nil {
		log.Fatal(err)
	}
	os.MkdirAll(*art, 0o755)
	log.Printf("tracking server on http://%s", *addr)
	var h http.Handler = &tracking.Server{Store: store, Artifacts: *art, Token: os.Getenv("MLFLOW_TRACKING_TOKEN")}
	if *verbose {
		inner := h
		h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			log.Printf("%s %s", r.Method, r.URL)
			inner.ServeHTTP(w, r)
		})
	}
	log.Fatal(http.ListenAndServe(*addr, h))
}
