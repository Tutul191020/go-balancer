package main

import (
	"log"
	"net/http"
	"time"
)

// Balancer is the front-door HTTP handler: it picks a backend for each
// request and proxies the request to it.
type Balancer struct {
	pool      *Pool
	algorithm string
	stats     *Stats
}

// NewBalancer creates a balancer wired to the given pool and stats.
func NewBalancer(pool *Pool, algorithm string, stats *Stats) *Balancer {
	return &Balancer{pool: pool, algorithm: algorithm, stats: stats}
}

// ServeHTTP makes *Balancer satisfy the http.Handler interface, so it can
// be passed straight to http.Server as its Handler.
func (lb *Balancer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	backend := lb.pool.Next(lb.algorithm)
	if backend == nil {
		log.Printf("[balancer] no alive backend for %s %s", r.Method, r.URL.Path)
		http.Error(w, "all backends are down", http.StatusServiceUnavailable)
		return
	}

	start := time.Now()
	rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

	backend.ReverseProxy.ServeHTTP(rec, r)

	elapsed := time.Since(start)
	lb.stats.Record(backend, elapsed, rec.status)
	log.Printf("[balancer] %s %s -> %s %d (%s)",
		r.Method, r.URL.Path, backend.URL.Host, rec.status, elapsed.Round(time.Microsecond))
}

// statusRecorder wraps http.ResponseWriter to remember the status code,
// which the plain interface never exposes. Embedding the interface
// "inherits" Write and Header; we override only WriteHeader.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.ResponseController (used by ReverseProxy to flush
// streaming responses) reach the original writer underneath the wrapper.
func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}
