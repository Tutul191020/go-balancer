// Command testserver is a tiny backend for trying out go-balancer.
//
//	go run ./cmd/testserver -port=9001
//
// Endpoints:
//
//	GET  /          says which backend answered
//	GET  /health    200 while healthy, 503 after POST /toggle
//	POST /toggle    flips the health state (simulate a sick backend without killing it)
//	GET  /slow?ms=N sleeps N milliseconds before answering
package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"sync/atomic"
	"time"
)

func main() {
	port := flag.Int("port", 9001, "port to listen on")
	flag.Parse()

	var healthy atomic.Bool
	healthy.Store(true)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "Hello from backend on port %d! Path: %s\n", *port, r.URL.Path)
	})
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if !healthy.Load() {
			http.Error(w, "unhealthy", http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintln(w, "ok")
	})
	mux.HandleFunc("POST /toggle", func(w http.ResponseWriter, r *http.Request) {
		now := !healthy.Load()
		healthy.Store(now)
		fmt.Fprintf(w, "port %d healthy=%t\n", *port, now)
	})
	mux.HandleFunc("GET /slow", func(w http.ResponseWriter, r *http.Request) {
		ms, _ := strconv.Atoi(r.URL.Query().Get("ms"))
		select {
		case <-time.After(time.Duration(ms) * time.Millisecond):
			fmt.Fprintf(w, "port %d answered after %dms\n", *port, ms)
		case <-r.Context().Done(): // client gave up
		}
	})

	addr := fmt.Sprintf(":%d", *port)
	log.Printf("test server listening on %s", addr)
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(srv.ListenAndServe())
}
