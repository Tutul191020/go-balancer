package main

import (
	"context"
	"io"
	"log"
	"net/http"
	"sync"
	"time"
)

// HealthChecker pings every backend on a schedule and updates its
// alive flag, so dead backends leave the rotation and recovered ones
// come back without anyone restarting the balancer.
type HealthChecker struct {
	pool     *Pool
	interval time.Duration
	timeout  time.Duration
	path     string
	client   *http.Client
}

// NewHealthChecker creates a checker from config values.
func NewHealthChecker(pool *Pool, cfg HealthCheckConf) *HealthChecker {
	return &HealthChecker{
		pool:     pool,
		interval: time.Duration(cfg.IntervalSeconds) * time.Second,
		timeout:  time.Duration(cfg.TimeoutSeconds) * time.Second,
		path:     cfg.Path,
		client:   &http.Client{},
	}
}

// Run checks once immediately, then every interval, until ctx is
// cancelled. It blocks, so start it with: go hc.Run(ctx)
func (hc *HealthChecker) Run(ctx context.Context) {
	ticker := time.NewTicker(hc.interval)
	defer ticker.Stop()

	log.Printf("[healthcheck] started (every %s, timeout %s, path %s)", hc.interval, hc.timeout, hc.path)
	hc.CheckAll(ctx)

	for {
		select {
		case <-ticker.C:
			hc.CheckAll(ctx)
		case <-ctx.Done():
			log.Println("[healthcheck] stopped")
			return
		}
	}
}

// CheckAll pings every backend in parallel and waits for all of them.
// Running the pings concurrently means one hanging backend costs at most
// one timeout per round, not one timeout per backend.
func (hc *HealthChecker) CheckAll(ctx context.Context) {
	var wg sync.WaitGroup
	for _, b := range hc.pool.Backends() {
		wg.Add(1)
		go func() { // Go 1.22+: b is a fresh variable each iteration
			defer wg.Done()
			alive := hc.ping(ctx, b)
			was := b.SetAlive(alive)
			// Log only transitions, not every successful check.
			switch {
			case was && !alive:
				log.Printf("[healthcheck] %s is DOWN", b.URL.Host)
			case !was && alive:
				log.Printf("[healthcheck] %s is back UP", b.URL.Host)
			}
		}()
	}
	wg.Wait()
}

// ping sends GET <backend><path> and reports whether it answered 2xx
// within the timeout.
func (hc *HealthChecker) ping(ctx context.Context, b *Backend) bool {
	// Derive from the parent ctx, so shutdown also aborts in-flight pings.
	ctx, cancel := context.WithTimeout(ctx, hc.timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.URL.JoinPath(hc.path).String(), nil)
	if err != nil {
		return false
	}
	resp, err := hc.client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	// Drain the body so the TCP connection can be reused for the next ping.
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	return resp.StatusCode >= 200 && resp.StatusCode < 300
}
