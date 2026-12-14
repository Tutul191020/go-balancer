package main

import (
	"encoding/json"
	"math"
	"net/http"
	"sync"
	"time"
)

// BackendStats is one row of the /stats JSON response.
type BackendStats struct {
	URL          string  `json:"url"`
	Alive        bool    `json:"alive"`
	Weight       int     `json:"weight"`
	TotalReqs    int64   `json:"total_requests"`
	FailedReqs   int64   `json:"failed_requests"` // responses with status >= 500
	AvgLatencyMs float64 `json:"avg_latency_ms"`
}

// counter is the mutable state kept per backend. It stays private; the
// JSON shape above is built from it on demand.
type counter struct {
	total   int64
	failed  int64
	latency time.Duration // sum of all request durations
}

// Stats collects per-backend request metrics.
type Stats struct {
	pool *Pool

	mu       sync.Mutex // guards counters
	counters map[*Backend]*counter
}

// NewStats creates a counter for every backend in the pool.
func NewStats(pool *Pool) *Stats {
	counters := make(map[*Backend]*counter, len(pool.Backends()))
	for _, b := range pool.Backends() {
		counters[b] = &counter{}
	}
	return &Stats{pool: pool, counters: counters}
}

// Record adds one finished request for backend b.
func (s *Stats) Record(b *Backend, latency time.Duration, status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.counters[b]
	if !ok {
		return
	}
	c.total++
	c.latency += latency
	if status >= 500 {
		c.failed++
	}
}

// Snapshot returns a copy of the current metrics, in config order.
// Building a fresh slice means the lock is held only while copying,
// and callers can never see (or race on) the live counters.
func (s *Stats) Snapshot() []BackendStats {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([]BackendStats, 0, len(s.counters))
	for _, b := range s.pool.Backends() { // pool order is stable; map order is not
		c := s.counters[b]
		row := BackendStats{
			URL:        b.URL.String(),
			Alive:      b.IsAlive(),
			Weight:     b.Weight,
			TotalReqs:  c.total,
			FailedReqs: c.failed,
		}
		if c.total > 0 {
			// Float division keeps sub-millisecond precision; the spec's
			// Milliseconds() truncated fast backends to 0.
			avg := float64(c.latency) / float64(c.total) / float64(time.Millisecond)
			row.AvgLatencyMs = math.Round(avg*1000) / 1000 // 3 decimals
		}
		out = append(out, row)
	}
	return out
}

// Handler serves GET /stats as JSON.
func (s *Stats) Handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		_ = enc.Encode(s.Snapshot()) // the client may have gone; nothing useful to do on error
	}
}
