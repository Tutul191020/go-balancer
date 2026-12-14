# Architecture

## What a load balancer does

A load balancer is a **reverse proxy**. Clients know one address, the
balancer's. For each request, the balancer picks a backend, forwards the
request to it, and relays the response back as if it had produced it. Clients
never talk to a backend directly, so backends can be added, removed or crash
without clients noticing.

## Components

| Component | File | Owns | Talks to |
|---|---|---|---|
| `Config` | `config.go` | settings, defaults, validation | nothing (pure data) |
| `Backend` | `backend.go` | URL, weight, alive flag, its `ReverseProxy` | the real backend server |
| `Pool` | `backend.go` | the list of backends, selection state | `Backend` |
| `Balancer` | `balancer.go` | nothing. It orchestrates. | `Pool`, `Stats` |
| `HealthChecker` | `healthcheck.go` | interval, timeout, HTTP client | `Pool` |
| `Stats` | `stats.go` | per-backend counters | `Pool` (to read alive flags) |

Each component is a struct that receives its dependencies in a `NewXxx`
constructor. `main.go` is the only place that knows about all of them. This
is **dependency injection without a framework**, and it is why every
component can be tested on its own.

## Life of a request

```mermaid
sequenceDiagram
    participant C as Client
    participant B as Balancer (:8080)
    participant P as Pool
    participant RP as ReverseProxy
    participant S as Backend :9002
    participant ST as Stats

    C->>B: GET /api/users
    B->>P: Next(algorithm)
    P-->>B: backend :9002 (alive)
    B->>RP: ServeHTTP(statusRecorder, req)
    RP->>S: GET /api/users (+ X-Forwarded-For)
    S-->>RP: 200 OK + body
    RP-->>C: 200 OK + body (streamed)
    B->>ST: Record(:9002, latency, 200)
```

If `Pool.Next` returns `nil` (every backend is down), the balancer answers
**503 Service Unavailable**. If the backend refuses the connection, the
proxy's `ErrorHandler` answers **502 Bad Gateway** and marks that backend
dead at once, so the next request skips it. This is a *passive* health check.

## Goroutines at runtime

```
main goroutine ─── blocks in select { ctx.Done(), serverErr }
 ├── proxy server   ListenAndServe(:8080)  ─┐ net/http starts one goroutine
 ├── stats server   ListenAndServe(:8081)  ─┘ per connection under the hood
 └── HealthChecker.Run  ── ticker ──▶ CheckAll ──▶ one goroutine per backend ping
```

Shared state, and what guards it:

| State | Written by | Read by | Guard |
|---|---|---|---|
| `Backend.alive` | health checker, proxy error handler | every request, `/stats` | `Backend.mu` (`RWMutex`) |
| `Pool.current`, `Backend.currentWeight` | every request | every request | `Pool.mu` (`Mutex`) |
| `Stats.counters` | every request | `/stats` | `Stats.mu` (`Mutex`) |
| `Pool.backends` (the slice) | `NewPool` only | everyone | nothing needed: never changes after startup |

`go test -race ./...` proves these guards are enough. Try removing one
`Lock()` and running it again.

## Active vs passive health checks

- **Active** (`healthcheck.go`): every `interval_seconds`, ping `GET <backend>/health` in parallel. A 2xx within `timeout_seconds` means alive; anything else means dead. This is the only path that brings a backend **back**.
- **Passive** (`backend.go`, `ErrorHandler`): a real request failing to connect marks the backend dead right away, instead of up to one interval later.

## Graceful shutdown

```
SIGTERM ─▶ ctx cancelled ─┬─▶ main leaves select
                          └─▶ HealthChecker.Run returns (and in-flight pings abort)
main ─▶ proxyServer.Shutdown(15s) ─ stop accepting, wait for in-flight requests
     ─▶ statsServer.Shutdown(15s)
     ─▶ wait for health checker ─▶ exit 0
```

Kubernetes sends `SIGTERM` and waits about 30 seconds before `SIGKILL`, so a
15-second drain fits. A second Ctrl+C kills the process at once, because
`stop()` restores the default signal behaviour.
