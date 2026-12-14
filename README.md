# go-balancer

An HTTP load balancer written in Go using only the standard library
(plus `gopkg.in/yaml.v3` for config parsing).

It sits in front of a pool of backend servers, spreads requests across them
with **round-robin** or **smooth weighted round-robin**, removes unhealthy
backends through concurrent health checks, restores them when they recover,
and exposes per-backend metrics on a separate admin port.

> Status: work in progress. See the commit history for how it is built step by step.

## Requirements

- Go 1.27+

## Quick start

```bash
go run .
```
