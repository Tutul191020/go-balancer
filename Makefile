.PHONY: help run build test race cover vet fmt demo demo-weighted backends clean

help: ## list targets
	@grep -E '^[a-z-]+:.*##' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-14s %s\n", $$1, $$2}'

run: ## run the balancer with config.yaml
	go run . -config=config.yaml

build: ## build both binaries into ./bin
	go build -o bin/go-balancer .
	go build -o bin/testserver ./cmd/testserver

test: ## run all tests
	go test ./...

race: ## run all tests with the race detector
	go test -race -count=1 ./...

cover: ## test coverage summary + HTML report (coverage.html)
	go test -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -1
	go tool cover -html=coverage.out -o coverage.html

vet: ## static checks
	go vet ./...
	@test -z "$$(gofmt -l .)" || (echo "gofmt needed:"; gofmt -l .; exit 1)

fmt: ## format the code
	gofmt -w .

demo: ## end-to-end demo (round-robin)
	./scripts/demo.sh

demo-weighted: ## end-to-end demo (smooth weighted round-robin)
	ALGO=weighted-round-robin ./scripts/demo.sh

backends: build ## start 3 test backends in the foreground (Ctrl+C stops all)
	@trap 'kill 0' INT TERM; \
	./bin/testserver -port=9001 & ./bin/testserver -port=9002 & ./bin/testserver -port=9003 & wait

clean: ## remove build and coverage output
	rm -rf bin coverage.out coverage.html
