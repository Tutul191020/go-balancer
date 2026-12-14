package main

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func newTestPool(t *testing.T, weights ...int) *Pool {
	t.Helper()
	var cfg []BackendConf
	for i, w := range weights {
		cfg = append(cfg, BackendConf{URL: "http://backend-" + string(rune('a'+i)) + ":80", Weight: w})
	}
	p, err := NewPool(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// pick runs Next n times and returns the hosts it chose ("-" for nil).
func pick(p *Pool, algo string, n int) []string {
	var got []string
	for i := 0; i < n; i++ {
		if b := p.Next(algo); b != nil {
			got = append(got, b.URL.Hostname())
		} else {
			got = append(got, "-")
		}
	}
	return got
}

func assertSeq(t *testing.T, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestRoundRobin_Cycles(t *testing.T) {
	p := newTestPool(t, 1, 1, 1)
	assertSeq(t, pick(p, AlgoRoundRobin, 6),
		"backend-a", "backend-b", "backend-c", "backend-a", "backend-b", "backend-c")
}

func TestRoundRobin_SkipsDead(t *testing.T) {
	p := newTestPool(t, 1, 1, 1)
	p.Backends()[1].SetAlive(false)
	assertSeq(t, pick(p, AlgoRoundRobin, 4), "backend-a", "backend-c", "backend-a", "backend-c")
}

func TestNext_AllDeadReturnsNil(t *testing.T) {
	for _, algo := range []string{AlgoRoundRobin, AlgoWeightedRoundRobin} {
		p := newTestPool(t, 1, 2)
		for _, b := range p.Backends() {
			b.SetAlive(false)
		}
		if b := p.Next(algo); b != nil {
			t.Errorf("%s: got %s, want nil", algo, b.URL)
		}
	}
}

func TestSmoothWeighted_Sequence(t *testing.T) {
	p := newTestPool(t, 3, 1, 1)
	assertSeq(t, pick(p, AlgoWeightedRoundRobin, 5),
		"backend-a", "backend-b", "backend-a", "backend-c", "backend-a")
}

func TestSmoothWeighted_Ratio(t *testing.T) {
	p := newTestPool(t, 5, 3, 2)
	counts := map[string]int{}
	for _, h := range pick(p, AlgoWeightedRoundRobin, 1000) {
		counts[h]++
	}
	if counts["backend-a"] != 500 || counts["backend-b"] != 300 || counts["backend-c"] != 200 {
		t.Fatalf("want 500/300/200, got %v", counts)
	}
}

func TestSmoothWeighted_SkipsDead(t *testing.T) {
	p := newTestPool(t, 3, 1, 1)
	p.Backends()[0].SetAlive(false)
	for _, h := range pick(p, AlgoWeightedRoundRobin, 10) {
		if h == "backend-a" {
			t.Fatal("dead backend was chosen")
		}
	}
}

// Run with -race: many goroutines select while another flips health.
func TestPool_ConcurrentAccess(t *testing.T) {
	p := newTestPool(t, 3, 1, 1)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 1000; i++ {
				p.Next(AlgoWeightedRoundRobin)
				p.Next(AlgoRoundRobin)
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 1000; i++ {
			p.Backends()[i%3].SetAlive(i%2 == 0)
		}
	}()
	wg.Wait()
}

func TestReverseProxy_ErrorMarksBackendDown(t *testing.T) {
	// Start a server, grab its address, then close it so the port refuses.
	srv := httptest.NewServer(http.NotFoundHandler())
	addr := srv.URL
	srv.Close()

	p, err := NewPool([]BackendConf{{URL: addr, Weight: 1}})
	if err != nil {
		t.Fatal(err)
	}
	b := p.Backends()[0]

	rec := httptest.NewRecorder()
	b.ReverseProxy.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if rec.Code != http.StatusBadGateway {
		t.Errorf("status = %d, want 502", rec.Code)
	}
	if b.IsAlive() {
		t.Error("backend should be marked down after a proxy error")
	}
}
