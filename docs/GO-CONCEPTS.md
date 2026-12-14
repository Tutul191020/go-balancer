# Go concepts in this project

Each section names the concept, points to the code, explains it, and ends
with a line you can say in an interview.

---

## 1. Interfaces: `http.Handler`

`balancer.go`: `func (lb *Balancer) ServeHTTP(w http.ResponseWriter, r *http.Request)`

```go
type Handler interface {
    ServeHTTP(ResponseWriter, *Request)
}
```

Go interfaces are satisfied **implicitly**. `Balancer` never says
"implements Handler"; having the method is enough, so `&http.Server{Handler: balancer}`
compiles. `http.HandlerFunc` (used in `stats.go`) is the same idea for a plain
function: a function type with a `ServeHTTP` method that calls itself.

> "My balancer *is* an `http.Handler`. Any type with `ServeHTTP` plugs into Go's HTTP server, with no inheritance or registration."

## 2. Embedding: wrapping `ResponseWriter`

`balancer.go`: `statusRecorder`

```go
type statusRecorder struct {
    http.ResponseWriter // embedded: Header() and Write() are promoted
    status int
}
func (r *statusRecorder) WriteHeader(code int) { r.status = code; r.ResponseWriter.WriteHeader(code) }
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }
```

Embedding gives you the inner type's methods for free. You override only what
you need, which makes it the decorator pattern. `Unwrap` matters: wrapping
hides optional interfaces like `http.Flusher`, and `http.ResponseController`
uses `Unwrap` to find them again. Without it, streaming responses through the
proxy would not flush.

> "I needed the status code for metrics, so I embedded `ResponseWriter` and overrode one method. That's composition, not inheritance."

## 3. Goroutines

`main.go`: `go func() { hc.Run(ctx); close(hcDone) }()`, one per server.
`healthcheck.go`: one goroutine per backend ping.

A goroutine starts with a few KB of stack, and the Go runtime schedules
goroutines onto OS threads. `net/http` already starts one per connection. We
add a handful for background work.

The loop in `CheckAll` captures `b` inside `go func()`. Since **Go 1.22**,
each loop iteration gets a fresh variable, so this is safe. Before 1.22 every
goroutine would have seen the last `b`, a classic interview question.

> "Health checks run in parallel goroutines joined by a `sync.WaitGroup`, so one hanging backend costs one timeout per round, not one per backend."

## 4. `sync.WaitGroup`

`healthcheck.go`: `wg.Add(1)` before `go`, `defer wg.Done()` inside, `wg.Wait()` after the loop.

Always call `Add` **before** starting the goroutine. If you call it inside,
`Wait` can run before `Add` and return early.

## 5. Mutexes: `sync.Mutex` vs `sync.RWMutex`

| Where | Type | Why |
|---|---|---|
| `Backend.mu` | `RWMutex` | read on every request, written rarely, so readers share |
| `Pool.mu` | `Mutex` | every `Next()` **writes** (index or scores), so a read lock would be wrong |
| `Stats.mu` | `Mutex` | every `Record()` writes |

An `RWMutex` is only faster when reads far outnumber writes. When every
caller writes, it is just a slower `Mutex`.

`Stats.Snapshot` copies the data out under the lock and returns the copy, so
the JSON encoding (slow, and it writes to the network) happens **outside** the
lock.

> "I use RLock for the hot read path, `IsAlive`, and a plain Mutex where every caller mutates. `go test -race` verifies it."

## 6. `sync/atomic`

`cmd/testserver/main.go` and `healthcheck_test.go`: `atomic.Bool`.

For a single flag or counter, `atomic` types are simpler than a mutex. The
balancer uses a mutex for `alive` to show the RWMutex pattern; `atomic.Bool`
would work too. Good follow-up talking point.

## 7. `context.Context`: cancellation and timeouts

- `main.go`: `signal.NotifyContext` gives a `ctx` that is cancelled on SIGINT/SIGTERM.
- `healthcheck.go`: `Run` selects on `ctx.Done()`; `ping` derives `context.WithTimeout(ctx, timeout)`.
- `http.NewRequestWithContext` ties the HTTP call to that context.

Contexts form a tree. Cancel the parent and every child is cancelled, so
shutdown also aborts in-flight health pings. Always `defer cancel()`, or the
timer leaks until it fires.

> "Cancellation flows down a context tree: one signal stops the ticker loop and every in-flight ping."

## 8. `select` and `time.Ticker`

```go
for {
    select {
    case <-ticker.C:   hc.CheckAll(ctx)
    case <-ctx.Done(): return
    }
}
```

`select` waits on several channels at once. `time.NewTicker` reuses one
channel; `defer ticker.Stop()` releases it. `time.After` in a loop would
create a new timer every round.

## 9. Graceful shutdown

`main.go`: `server.Shutdown(ctx)` closes the listeners, then waits for active
requests to finish, up to the context's deadline. `ListenAndServe` then
returns `http.ErrServerClosed`, which is **not** a failure; we check it with
`errors.Is`.

> "On SIGTERM I stop accepting connections and drain in-flight requests within 15 seconds. That's what Kubernetes expects."

## 10. Errors: wrapping, `errors.Is`, `errors.Join`

- `config.go`: `fmt.Errorf("read config: %w", err)` adds context but keeps the cause.
- `config_test.go`: `errors.Is(err, fs.ErrNotExist)` still matches through the wrapper.
- `config.go` `validate()`: `errors.Join(errs...)` reports every config problem at once.
- `main.go`: `run()` returns an error and `main` decides to exit. Deferred cleanup still runs, which `log.Fatal` would skip.

## 11. Struct tags and YAML/JSON

`config.go`: `` `yaml:"interval_seconds"` ``; `stats.go`: `` `json:"total_requests"` ``.
Tags are metadata that `yaml.v3` and `encoding/json` read through reflection.
Only exported (capitalised) fields are serialised.

## 12. `httputil.ReverseProxy`

`backend.go`: `httputil.NewSingleHostReverseProxy(url)` rewrites the request
URL, adds `X-Forwarded-For`, removes hop-by-hop headers (`Connection`,
`Keep-Alive`, ...), streams the body both ways, and reuses connections. We
only customise `ErrorHandler`.

> "I compose the standard library's reverse proxy instead of copying bytes myself. Traefik and Caddy build on the same type."

## 13. Server hardening

`main.go` `newServer`: a zero-value `http.Server` has **no timeouts**.
`ReadHeaderTimeout` stops slowloris clients that send headers byte by byte;
`IdleTimeout` closes idle keep-alive connections.

## 14. Go 1.22+ `ServeMux` patterns

`main.go`: `"GET /stats"`; `cmd/testserver`: `"POST /toggle"`. The method in
the pattern makes the mux answer 405 to other methods automatically.

## 15. Testing

- **Table-driven tests**: `config_test.go` `TestParseConfig_Invalid`.
- **`t.Run` subtests**: each case gets a name, e.g. `go test -run 'Invalid/bad_algorithm'`.
- **`net/http/httptest`**: `httptest.NewServer` starts real servers on random ports; `httptest.NewRecorder` captures a response without any network.
- **`t.Helper()` / `t.Cleanup()`**: helpers report the caller's line; cleanup runs even when a test fails.
- **Race detector**: `go test -race`. `TestPool_ConcurrentAccess` exists mainly to give it something to catch.
- **Timing assertion**: `TestHealthCheck_TimeoutAndParallelPings` fails if the pings run one after another.

## 16. Project layout

One `package main` at the root, plus `cmd/testserver` for a second binary in
the same module. This is fine for a small service. When it grows, move the
logic into `internal/balancer` and keep `main.go` thin. See exercise 8.
