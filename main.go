// Command go-balancer is an HTTP load balancer built on Go's standard
// library. It spreads requests over a pool of backends (round-robin or
// smooth weighted round-robin), health-checks them in the background,
// and serves per-backend metrics on a separate admin port.
//
// Usage:
//
//	go run . -config=config.yaml
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	configPath := flag.String("config", "config.yaml", "path to config file")
	flag.Parse()

	if err := run(*configPath); err != nil {
		log.Fatalf("[main] %v", err)
	}
}

// run holds the real program. Returning an error instead of calling
// log.Fatal everywhere lets deferred cleanup run and keeps main tiny.
func run(configPath string) error {
	// 1. Configuration.
	cfg, err := LoadConfig(configPath)
	if err != nil {
		return err
	}
	log.Printf("[main] loaded config: %d backends, algorithm=%s", len(cfg.Backends), cfg.Algorithm)

	// 2. Components. Each one receives exactly the dependencies it needs.
	pool, err := NewPool(cfg.Backends)
	if err != nil {
		return err
	}
	stats := NewStats(pool)
	balancer := NewBalancer(pool, cfg.Algorithm, stats)

	// 3. ctx is cancelled on SIGINT (Ctrl+C) or SIGTERM (what Docker and
	//    Kubernetes send). Everything long-running watches it.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// 4. Background health checks.
	hc := NewHealthChecker(pool, cfg.HealthCheck)
	hcDone := make(chan struct{})
	go func() {
		hc.Run(ctx)
		close(hcDone)
	}()

	// 5. Two servers: public proxy traffic and an internal admin port.
	statsMux := http.NewServeMux()
	statsMux.HandleFunc("GET /stats", stats.Handler())

	proxyServer := newServer(cfg.Port, balancer)
	statsServer := newServer(cfg.StatsPort, statsMux)

	// A failing listener (say, port already in use) reports here instead
	// of killing the process from inside a goroutine.
	serverErr := make(chan error, 2)
	for name, srv := range map[string]*http.Server{"load balancer": proxyServer, "stats server": statsServer} {
		go func() {
			log.Printf("[main] %s listening on %s", name, srv.Addr)
			if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				serverErr <- fmt.Errorf("%s: %w", name, err)
			}
		}()
	}

	// 6. Block until a signal arrives or a server dies.
	var runErr error
	select {
	case <-ctx.Done():
		log.Println("[main] shutdown signal received")
	case runErr = <-serverErr:
		log.Printf("[main] %v", runErr)
	}
	stop() // a second Ctrl+C now kills the process immediately

	// 7. Graceful shutdown: stop accepting connections, let in-flight
	//    requests finish, but give up after 15 seconds.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := proxyServer.Shutdown(shutdownCtx); err != nil {
		runErr = errors.Join(runErr, fmt.Errorf("proxy shutdown: %w", err))
	}
	if err := statsServer.Shutdown(shutdownCtx); err != nil {
		runErr = errors.Join(runErr, fmt.Errorf("stats shutdown: %w", err))
	}
	<-hcDone // ctx is cancelled, so the health checker exits promptly
	log.Println("[main] shutdown complete")
	return runErr
}

// newServer builds an http.Server with timeouts. The zero-value server
// has none, which lets slow or idle clients hold connections forever.
func newServer(port int, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              fmt.Sprintf(":%d", port),
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,   // defends against slowloris
		IdleTimeout:       120 * time.Second, // closes idle keep-alive connections
	}
}
