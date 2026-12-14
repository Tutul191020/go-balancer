package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// startBackends runs n real HTTP servers that answer with their own name.
func startBackends(t *testing.T, n int) []*httptest.Server {
	t.Helper()
	var servers []*httptest.Server
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("backend-%d", i+1)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/boom" {
				http.Error(w, "boom", http.StatusInternalServerError)
				return
			}
			fmt.Fprintf(w, "%s %s", name, r.URL.Path)
		}))
		t.Cleanup(srv.Close)
		servers = append(servers, srv)
	}
	return servers
}

func newTestBalancer(t *testing.T, algo string, servers []*httptest.Server, weights ...int) (*Balancer, *Stats) {
	t.Helper()
	var cfg []BackendConf
	for i, s := range servers {
		w := 1
		if i < len(weights) {
			w = weights[i]
		}
		cfg = append(cfg, BackendConf{URL: s.URL, Weight: w})
	}
	pool, err := NewPool(cfg)
	if err != nil {
		t.Fatal(err)
	}
	stats := NewStats(pool)
	return NewBalancer(pool, algo, stats), stats
}

func get(t *testing.T, h http.Handler, path string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	body, _ := io.ReadAll(rec.Body)
	return rec.Code, string(body)
}

func TestBalancer_RoundRobinThroughRealServers(t *testing.T) {
	lb, stats := newTestBalancer(t, AlgoRoundRobin, startBackends(t, 3))

	want := []string{"backend-1", "backend-2", "backend-3", "backend-1"}
	for _, w := range want {
		code, body := get(t, lb, "/api/users")
		if code != http.StatusOK || body != w+" /api/users" {
			t.Fatalf("got %d %q, want 200 %q", code, body, w+" /api/users")
		}
	}
	snap := stats.Snapshot()
	if snap[0].TotalReqs != 2 || snap[1].TotalReqs != 1 || snap[2].TotalReqs != 1 {
		t.Errorf("stats = %+v", snap)
	}
}

func TestBalancer_RecordsFailedStatus(t *testing.T) {
	lb, stats := newTestBalancer(t, AlgoRoundRobin, startBackends(t, 1))
	if code, _ := get(t, lb, "/boom"); code != http.StatusInternalServerError {
		t.Fatalf("code = %d, want 500", code)
	}
	if got := stats.Snapshot()[0].FailedReqs; got != 1 {
		t.Errorf("failed = %d, want 1", got)
	}
}

func TestBalancer_AllDownReturns503(t *testing.T) {
	lb, _ := newTestBalancer(t, AlgoRoundRobin, startBackends(t, 2))
	for _, b := range lb.pool.Backends() {
		b.SetAlive(false)
	}
	if code, _ := get(t, lb, "/"); code != http.StatusServiceUnavailable {
		t.Fatalf("code = %d, want 503", code)
	}
}

func TestBalancer_DeadBackendFailsOverOnNextRequest(t *testing.T) {
	servers := startBackends(t, 2)
	lb, _ := newTestBalancer(t, AlgoRoundRobin, servers)
	servers[0].Close() // backend-1 dies without the health checker noticing

	if code, _ := get(t, lb, "/"); code != http.StatusBadGateway {
		t.Fatalf("first request: code = %d, want 502", code)
	}
	// The proxy error marked backend-1 down, so traffic now goes to backend-2.
	for i := 0; i < 3; i++ {
		if code, body := get(t, lb, "/"); code != http.StatusOK || body != "backend-2 /" {
			t.Fatalf("request %d: got %d %q", i, code, body)
		}
	}
}
