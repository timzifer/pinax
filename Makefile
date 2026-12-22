# Everything runs locally; the oracle targets need Docker.
FUZZTIME ?= 10s
GHOSTTY_IMAGE := pinax-oracle-ghostty:1.4.0

.PHONY: check test wasm fuzz bench oracle conformance generate

check: test wasm conformance ## all that must pass before a merge

test:
	@test -z "$$(gofmt -l .)" || { gofmt -l .; exit 1; }
	go vet ./... && go test -race ./...

wasm: ## the core builds for every kind of target
	GOOS=js GOARCH=wasm go build ./...
	GOOS=wasip1 GOARCH=wasm go build ./...
	GOOS=windows GOARCH=amd64 go build ./...
	GOOS=linux GOARCH=386 go build ./...

fuzz:
	go test ./parse -run '^$$' -fuzz FuzzChunks -fuzztime $(FUZZTIME)
	go test ./screen -run '^$$' -fuzz FuzzScreen -fuzztime $(FUZZTIME)

bench:
	go test ./... -run '^$$' -bench .

oracle: ## build the containers the comparisons run in
	docker build -t $(GHOSTTY_IMAGE) conformance/ghostty

conformance: oracle
	cd conformance && go vet ./... && PINAX_FUZZTIME=$(FUZZTIME) go test -count=1 ./...

generate:
	cd uni && go generate
