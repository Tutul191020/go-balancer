# Exercises: extend it yourself

Ordered from easy to hard. Each one teaches something new. Write the test first.

### 1. `X-Served-By` response header *(easy: headers)*
Add a header telling the client which backend answered. Hint: set it in
`Balancer.ServeHTTP` before calling the proxy, or use `ReverseProxy.ModifyResponse`.
Then make it optional via config.

### 2. Least-connections algorithm *(easy–medium: atomics)*
Add `algorithm: least-connections`. Keep an `atomic.Int64` of in-flight
requests on each `Backend`: increment before proxying, `defer` the decrement.
Pick the alive backend with the lowest count. Test it with `/slow?ms=500` on
the test server.

### 3. Retry on another backend *(medium: request bodies)*
When a backend refuses the connection, retry the request on the next backend,
up to N times, before returning 502. Watch out: a request body can only be
read once. Retry only idempotent methods (GET, HEAD), or buffer the body.

### 4. Prometheus `/metrics` *(medium: text formats)*
Serve the same counters on `stats_port` in the Prometheus text format, by hand
without the client library:
`go_balancer_requests_total{backend="http://localhost:9001"} 142`.

### 5. Health-check thresholds *(medium: state machines)*
Mark a backend down only after `unhealthy_threshold` failures in a row, and up
only after `healthy_threshold` successes in a row. This prevents flapping.

### 6. Hot reload on SIGHUP *(hard: swapping shared state)*
Reload `config.yaml` on `SIGHUP` without dropping connections. Build a new
`Pool` and swap it in atomically (`atomic.Pointer[Pool]`). Keep stats for
backends that survive the reload.

### 7. Rate limiting per client IP *(hard: token bucket)*
Middleware that wraps the balancer: `func RateLimit(next http.Handler) http.Handler`.
Give each IP a token bucket, and remember to evict old entries.

### 8. Restructure into packages *(refactor: Go project layout)*
Move everything except `main.go` into `internal/balancer`, and export only
what `main` needs. Notice what has to become capitalised, and why `internal/`
stops other modules importing it.

### 9. Dockerise it *(ops)*
A multi-stage `Dockerfile` (build with `golang:1.27`, run on `gcr.io/distroless/static`)
and a `docker-compose.yml` with 3 testservers plus the balancer. Check that
`docker stop` triggers the graceful shutdown log lines.

### 10. Benchmark it *(performance)*
Add `BenchmarkPoolNext` in `backend_test.go` and run `go test -bench=. -benchmem`.
Then load test with `hey -n 100000 -c 100 http://localhost:8080/` and profile
with `net/http/pprof` on the stats port. Where does the time go?
