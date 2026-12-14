package main

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
)

func TestParseConfig_AppliesDefaults(t *testing.T) {
	cfg, err := ParseConfig([]byte(`
backends:
  - url: "http://localhost:9001"
`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Port != 8080 || cfg.StatsPort != 8081 {
		t.Errorf("ports = %d/%d, want 8080/8081", cfg.Port, cfg.StatsPort)
	}
	if cfg.Algorithm != AlgoRoundRobin {
		t.Errorf("algorithm = %q, want %q", cfg.Algorithm, AlgoRoundRobin)
	}
	hc := cfg.HealthCheck
	if hc.IntervalSeconds != 10 || hc.TimeoutSeconds != 3 || hc.Path != "/health" {
		t.Errorf("health check defaults wrong: %+v", hc)
	}
	if cfg.Backends[0].Weight != 1 {
		t.Errorf("weight = %d, want 1", cfg.Backends[0].Weight)
	}
}

// Table-driven tests: the idiomatic Go way to cover many cases with one loop.
func TestParseConfig_Invalid(t *testing.T) {
	tests := []struct {
		name    string
		yaml    string
		wantErr string
	}{
		{"no backends", `port: 8080`, "at least one backend"},
		{"bad algorithm", "algorithm: random\nbackends: [{url: 'http://a:1'}]", "unknown algorithm"},
		{"same ports", "port: 9000\nstats_port: 9000\nbackends: [{url: 'http://a:1'}]", "must differ"},
		{"url without scheme", "backends: [{url: 'localhost:9001'}]", "invalid url"},
		{"negative weight", "backends: [{url: 'http://a:1', weight: -2}]", "weight must be positive"},
		{"broken yaml", "backends: [", "parse config"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseConfig([]byte(tt.yaml))
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestLoadConfig_SampleFile(t *testing.T) {
	cfg, err := LoadConfig("config.yaml")
	if err != nil {
		t.Fatalf("sample config.yaml should load: %v", err)
	}
	if len(cfg.Backends) != 3 || cfg.Backends[0].Weight != 3 {
		t.Errorf("unexpected backends: %+v", cfg.Backends)
	}
}

// %w wrapping keeps the original error reachable through errors.Is.
func TestLoadConfig_MissingFileIsWrapped(t *testing.T) {
	_, err := LoadConfig("does-not-exist.yaml")
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("want fs.ErrNotExist in chain, got %v", err)
	}
}
