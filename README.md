# go-balancer

An HTTP load balancer written in Go with the standard library, plus
`gopkg.in/yaml.v3` for the config file.

It sits in front of a pool of backend servers and:

- spreads requests with **round-robin** or **smooth weighted round-robin** (the algorithm Nginx uses)
- runs **concurrent health checks** in the background, taking dead backends out of rotation and putting them back when they recover
- takes a backend out **immediately** when a proxied request to it fails (passive health check)
- serves **per-backend metrics** as JSON on a separate admin port
- **shuts down gracefully** on `SIGINT` / `SIGTERM`, letting in-flight requests finish

```
             ┌──────────────────────── go-balancer ────────────────────────┐
 client ───▶ │ :8080  Balancer.ServeHTTP ─▶ Pool.Next ─▶ ReverseProxy ──────┼──▶ backend :9001
             │                                                              │──▶ backend :9002
             │ HealthChecker (goroutine, every N s) ── GET /health ────────┼──▶ backend :9003
             │ :8081  GET /stats ◀── Stats                                  │
             └──────────────────────────────────────────────────────────────┘
```

## Quick start

Requires Go 1.27+.

```bash
make demo              # builds, starts 3 backends + the balancer, sends traffic, prints /stats
make demo-weighted     # the same with weighted-round-robin (weights 3:1:1)
```

Or step by step in separate terminals:

```bash
make backends                          # terminal 1: test backends on 9001, 9002, 9003
make run                               # terminal 2: the balancer on :8080, stats on :8081

curl localhost:8080/                   # terminal 3: rotates 9001 → 9002 → 9003
curl -X POST localhost:9002/toggle     # make 9002 report unhealthy
curl localhost:8081/stats              # 9002 shows "alive": false within one interval
```

## Configuration

`config.yaml`. Only `backends` is required; everything else has a default.

| Key | Default | Meaning |
|---|---|---|
| `port` | `8080` | port for client traffic |
| `stats_port` | `8081` | admin port serving `GET /stats` |
| `algorithm` | `round-robin` | `round-robin` or `weighted-round-robin` |
| `health_check.interval_seconds` | `10` | time between health-check rounds |
| `health_check.timeout_seconds` | `3` | per-ping timeout |
| `health_check.path` | `/health` | path pinged on each backend; any 2xx counts as healthy |
| `backends[].url` | required | absolute URL, e.g. `http://localhost:9001` |
| `backends[].weight` | `1` | share of traffic in weighted mode |

Bad configs are rejected at startup with every problem listed together.

Run with another file: `go run . -config=prod.yaml`.

## `/stats` response

```json
[
  {
    "url": "http://localhost:9001",
    "alive": true,
    "weight": 3,
    "total_requests": 142,
    "failed_requests": 0,
    "avg_latency_ms": 0.289
  }
]
```

Rows follow config order. `failed_requests` counts responses with status 500 or above.

## Project layout

```
.
├── main.go            wiring, two HTTP servers, signal handling, graceful shutdown
├── config.go          YAML → structs, defaults, validation
├── backend.go         Backend, Pool, round-robin, smooth weighted round-robin
├── balancer.go        the http.Handler that picks a backend and proxies
├── healthcheck.go     background goroutine pinging backends in parallel
├── stats.go           per-backend counters + GET /stats
├── *_test.go          unit and integration tests (httptest servers)
├── cmd/testserver/    a tiny backend to balance across
├── scripts/demo.sh    end-to-end demo, also run in CI
├── config.yaml        sample configuration
└── docs/              learning notes (start here)
```

## Make targets

```
make test | race | cover | vet | fmt | build | run | backends | demo | demo-weighted | clean
```

## Learning docs

The point of this project is to learn Go. Read these alongside the code:

1. [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md): how a request flows through the system, and which goroutines exist
2. [docs/ALGORITHMS.md](docs/ALGORITHMS.md): round-robin and smooth weighted round-robin, worked by hand
3. [docs/GO-CONCEPTS.md](docs/GO-CONCEPTS.md): every Go concept in the code, where it is, and how to explain it in an interview
4. [docs/EXERCISES.md](docs/EXERCISES.md): features to add next, from easy to hard
