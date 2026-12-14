package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// flakyBackend answers /health with 200 or 503 depending on healthy.
func flakyBackend(t *testing.T, healthy *atomic.Bool) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			http.NotFound(w, r)
			return
		}
		if healthy.Load() {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newChecker(t *testing.T, timeout time.Duration, urls ...string) (*HealthChecker, *Pool) {
	t.Helper()
	var cfg []BackendConf
	for _, u := range urls {
		cfg = append(cfg, BackendConf{URL: u, Weight: 1})
	}
	pool, err := NewPool(cfg)
	if err != nil {
		t.Fatal(err)
	}
	hc := NewHealthChecker(pool, HealthCheckConf{IntervalSeconds: 1, TimeoutSeconds: 1, Path: "/health"})
	hc.timeout = timeout
	return hc, pool
}

func TestHealthCheck_DownThenBackUp(t *testing.T) {
	var healthy atomic.Bool
	healthy.Store(true)
	srv := flakyBackend(t, &healthy)
	hc, pool := newChecker(t, time.Second, srv.URL)
	b := pool.Backends()[0]
	ctx := context.Background()

	hc.CheckAll(ctx)
	if !b.IsAlive() {
		t.Fatal("should be alive")
	}
	healthy.Store(false)
	hc.CheckAll(ctx)
	if b.IsAlive() {
		t.Fatal("503 on /health should mark it down")
	}
	healthy.Store(true)
	hc.CheckAll(ctx)
	if !b.IsAlive() {
		t.Fatal("should recover once /health is 200 again")
	}
}

func TestHealthCheck_UnreachableIsDown(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	hc, pool := newChecker(t, time.Second, srv.URL)
	hc.CheckAll(context.Background())
	if pool.Backends()[0].IsAlive() {
		t.Fatal("closed port should be down")
	}
}

func TestHealthCheck_TimeoutAndParallelPings(t *testing.T) {
	release := make(chan struct{})
	slow := func() *httptest.Server {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-release:
			case <-r.Context().Done():
			}
		}))
		return s
	}
	s1, s2, s3 := slow(), slow(), slow()
	// Unblock handlers before closing, or Close waits for them.
	t.Cleanup(func() { close(release); s1.Close(); s2.Close(); s3.Close() })

	hc, pool := newChecker(t, 200*time.Millisecond, s1.URL, s2.URL, s3.URL)
	start := time.Now()
	hc.CheckAll(context.Background())
	elapsed := time.Since(start)

	for _, b := range pool.Backends() {
		if b.IsAlive() {
			t.Errorf("%s should be down after timing out", b.URL)
		}
	}
	// Sequential pings would take ~600ms; parallel ones take ~200ms.
	if elapsed > 500*time.Millisecond {
		t.Errorf("CheckAll took %s; pings are not running in parallel", elapsed)
	}
}

func TestHealthCheck_RunStopsOnCancel(t *testing.T) {
	var healthy atomic.Bool
	healthy.Store(true)
	hc, _ := newChecker(t, time.Second, flakyBackend(t, &healthy).URL)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		hc.Run(ctx)
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after ctx was cancelled")
	}
}
