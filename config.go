package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"

	"gopkg.in/yaml.v3"
)

// Supported load-balancing algorithms.
const (
	AlgoRoundRobin         = "round-robin"
	AlgoWeightedRoundRobin = "weighted-round-robin"
)

// Config is the top-level configuration, mapped from config.yaml.
type Config struct {
	Port        int             `yaml:"port"`
	StatsPort   int             `yaml:"stats_port"`
	Algorithm   string          `yaml:"algorithm"` // "round-robin" or "weighted-round-robin"
	HealthCheck HealthCheckConf `yaml:"health_check"`
	Backends    []BackendConf   `yaml:"backends"`
}

// HealthCheckConf controls how often and how long we wait for health pings.
type HealthCheckConf struct {
	IntervalSeconds int    `yaml:"interval_seconds"` // seconds between checks
	TimeoutSeconds  int    `yaml:"timeout_seconds"`  // per-check HTTP timeout
	Path            string `yaml:"path"`             // e.g. "/health"
}

// BackendConf describes one upstream server.
type BackendConf struct {
	URL    string `yaml:"url"`
	Weight int    `yaml:"weight"` // used only by weighted-round-robin
}

// LoadConfig reads, parses, defaults and validates the YAML file at path.
func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	return ParseConfig(data)
}

// ParseConfig does the work of LoadConfig on raw bytes. Splitting it out
// keeps the function testable without touching the filesystem.
func ParseConfig(data []byte) (*Config, error) {
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	cfg.applyDefaults()
	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}
	return &cfg, nil
}

// applyDefaults fills in zero values so the YAML file can stay minimal:
// only `backends` is truly required.
func (c *Config) applyDefaults() {
	if c.Port == 0 {
		c.Port = 8080
	}
	if c.StatsPort == 0 {
		c.StatsPort = 8081
	}
	if c.Algorithm == "" {
		c.Algorithm = AlgoRoundRobin
	}
	if c.HealthCheck.IntervalSeconds == 0 {
		c.HealthCheck.IntervalSeconds = 10
	}
	if c.HealthCheck.TimeoutSeconds == 0 {
		c.HealthCheck.TimeoutSeconds = 3
	}
	if c.HealthCheck.Path == "" {
		c.HealthCheck.Path = "/health"
	}
	for i := range c.Backends {
		if c.Backends[i].Weight == 0 {
			c.Backends[i].Weight = 1
		}
	}
}

// validate rejects configs that would only fail later at runtime.
// errors.Join reports every problem at once instead of one per run.
func (c *Config) validate() error {
	var errs []error
	if c.Port == c.StatsPort {
		errs = append(errs, fmt.Errorf("port and stats_port must differ (both %d)", c.Port))
	}
	if c.Algorithm != AlgoRoundRobin && c.Algorithm != AlgoWeightedRoundRobin {
		errs = append(errs, fmt.Errorf("unknown algorithm %q", c.Algorithm))
	}
	if c.HealthCheck.IntervalSeconds < 0 || c.HealthCheck.TimeoutSeconds < 0 {
		errs = append(errs, errors.New("health_check durations must be positive"))
	}
	if len(c.Backends) == 0 {
		errs = append(errs, errors.New("at least one backend is required"))
	}
	for i, b := range c.Backends {
		u, err := url.Parse(b.URL)
		if err != nil || u.Scheme == "" || u.Host == "" {
			errs = append(errs, fmt.Errorf("backend %d: invalid url %q", i, b.URL))
		}
		if b.Weight < 0 {
			errs = append(errs, fmt.Errorf("backend %d: weight must be positive", i))
		}
	}
	return errors.Join(errs...)
}
