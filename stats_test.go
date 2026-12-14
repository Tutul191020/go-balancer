package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestStats_RecordAndSnapshot(t *testing.T) {
	p := newTestPool(t, 3, 1)
	s := NewStats(p)
	a, b := p.Backends()[0], p.Backends()[1]

	s.Record(a, 2*time.Millisecond, 200)
	s.Record(a, 1500*time.Microsecond, 502)
	b.SetAlive(false)

	got := s.Snapshot()
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	if got[0].URL != a.URL.String() || got[1].URL != b.URL.String() {
		t.Fatalf("rows not in config order: %+v", got)
	}
	if got[0].TotalReqs != 2 || got[0].FailedReqs != 1 {
		t.Errorf("a counts = %d/%d, want 2/1", got[0].TotalReqs, got[0].FailedReqs)
	}
	if got[0].AvgLatencyMs != 1.75 {
		t.Errorf("avg = %v, want 1.75 (sub-ms precision kept)", got[0].AvgLatencyMs)
	}
	if !got[0].Alive || got[1].Alive {
		t.Errorf("alive flags wrong: %+v", got)
	}
	if got[1].TotalReqs != 0 || got[1].AvgLatencyMs != 0 {
		t.Errorf("b should be empty: %+v", got[1])
	}
}

func TestStats_Handler(t *testing.T) {
	p := newTestPool(t, 1)
	s := NewStats(p)
	s.Record(p.Backends()[0], time.Millisecond, 200)

	rec := httptest.NewRecorder()
	s.Handler()(rec, httptest.NewRequest(http.MethodGet, "/stats", nil))

	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("content-type = %q", ct)
	}
	var rows []BackendStats
	if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil {
		t.Fatalf("bad JSON: %v\n%s", err, rec.Body)
	}
	if len(rows) != 1 || rows[0].TotalReqs != 1 {
		t.Errorf("rows = %+v", rows)
	}

	rec = httptest.NewRecorder()
	s.Handler()(rec, httptest.NewRequest(http.MethodPost, "/stats", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST status = %d, want 405", rec.Code)
	}
}

func TestStats_ConcurrentRecord(t *testing.T) {
	p := newTestPool(t, 1)
	s := NewStats(p)
	b := p.Backends()[0]
	var wg sync.WaitGroup
	for g := 0; g < 10; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				s.Record(b, time.Millisecond, 200)
				_ = s.Snapshot()
			}
		}()
	}
	wg.Wait()
	if got := s.Snapshot()[0].TotalReqs; got != 1000 {
		t.Fatalf("total = %d, want 1000 (lost updates?)", got)
	}
}
