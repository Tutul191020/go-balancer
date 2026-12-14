// Command go-balancer is an HTTP load balancer built on Go's standard library.
//
// The real wiring (config, pool, health checks, stats, graceful shutdown)
// arrives in later commits; for now this only proves the module builds.
package main

import "log"

func main() {
	log.Println("[main] go-balancer: scaffold OK")
}
