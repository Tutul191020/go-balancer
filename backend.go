package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sync"
)

// Backend represents a single upstream server.
type Backend struct {
	URL          *url.URL
	Weight       int
	ReverseProxy *httputil.ReverseProxy

	mu    sync.RWMutex // protects alive
	alive bool

	// currentWeight is the running score used by smooth weighted
	// round-robin. It is only touched while holding Pool.mu.
	currentWeight int
}

// SetAlive safely marks the backend as alive or dead.
// It returns the previous state so callers can log transitions.
func (b *Backend) SetAlive(alive bool) (was bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	was, b.alive = b.alive, alive
	return was
}

// IsAlive safely reads the backend's health status. Many request
// goroutines call this at once; RLock lets them all read in parallel.
func (b *Backend) IsAlive() bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.alive
}

// Pool holds all backends and the state needed to pick the next one.
type Pool struct {
	backends []*Backend // fixed after NewPool, so reading it needs no lock

	// mu guards the selection state below. It is a plain Mutex rather than
	// an RWMutex because every selection both reads and writes that state.
	mu      sync.Mutex
	current int // next index for round-robin
}

// NewPool builds a pool from the config. Every backend starts as alive;
// the health checker corrects that within one interval.
func NewPool(cfgBackends []BackendConf) (*Pool, error) {
	backends := make([]*Backend, 0, len(cfgBackends))
	for _, cb := range cfgBackends {
		u, err := url.Parse(cb.URL)
		if err != nil {
			return nil, fmt.Errorf("invalid backend URL %q: %w", cb.URL, err)
		}
		b := &Backend{URL: u, Weight: cb.Weight, alive: true}
		b.ReverseProxy = newReverseProxy(b)
		backends = append(backends, b)
	}
	return &Pool{backends: backends}, nil
}

// newReverseProxy wraps httputil's proxy with an error handler that
// answers 502 and takes the backend out of rotation straight away
// (a "passive" health check), instead of waiting for the next ping.
func newReverseProxy(b *Backend) *httputil.ReverseProxy {
	rp := httputil.NewSingleHostReverseProxy(b.URL)
	rp.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		// A client that hangs up is not the backend's fault.
		if errors.Is(err, context.Canceled) {
			return
		}
		log.Printf("[proxy] %s error: %v", b.URL.Host, err)
		if b.SetAlive(false) {
			log.Printf("[proxy] %s marked DOWN after proxy error", b.URL.Host)
		}
		http.Error(w, "bad gateway", http.StatusBadGateway)
	}
	return rp
}

// Next returns the next healthy backend for the given algorithm,
// or nil when every backend is down.
func (p *Pool) Next(algorithm string) *Backend {
	p.mu.Lock()
	defer p.mu.Unlock()
	if algorithm == AlgoWeightedRoundRobin {
		return p.smoothWeighted()
	}
	return p.roundRobin()
}

// roundRobin cycles A → B → C → A, skipping dead backends.
func (p *Pool) roundRobin() *Backend {
	n := len(p.backends)
	for i := 0; i < n; i++ {
		idx := (p.current + i) % n
		if p.backends[idx].IsAlive() {
			p.current = (idx + 1) % n
			return p.backends[idx]
		}
	}
	return nil
}

// smoothWeighted is Nginx's smooth weighted round-robin. Each round:
//
//  1. every alive backend adds its weight to its currentWeight
//  2. the backend with the highest currentWeight wins
//  3. the winner subtracts the total weight of all alive backends
//
// With weights A=3, B=1, C=1 this yields A B A C A: the right 3:1:1
// ratio, and A's turns are spread out rather than sent in a burst.
func (p *Pool) smoothWeighted() *Backend {
	var best *Backend
	total := 0
	for _, b := range p.backends {
		if !b.IsAlive() {
			continue
		}
		b.currentWeight += b.Weight
		total += b.Weight
		if best == nil || b.currentWeight > best.currentWeight {
			best = b
		}
	}
	if best != nil {
		best.currentWeight -= total
	}
	return best
}

// Backends returns every backend, alive or not. The slice is shared:
// callers must treat it as read-only.
func (p *Pool) Backends() []*Backend {
	return p.backends
}
