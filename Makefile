# Everything runs locally; the oracle targets need Docker.
FUZZTIME ?= 10s
GHOSTTY_IMAGE := pinax-oracle-ghostty:1.4.0

.PHONY: check test wasm fuzz bench bench-allocs oracle corpus xterm esctest conformance compare generate

check: test wasm conformance ## all that must pass before a merge

test:
	@test -z "$$(gofmt -l .)" || { gofmt -l .; exit 1; }
	go vet ./... && go test -race ./...
	GOEXPERIMENT=simd go vet ./vec && GOEXPERIMENT=simd go test ./vec ./parse ./render
	cd export/pdf && go vet ./... && go test -race ./...
	cd tuitest/bubble && go vet ./... && go test -race ./...

wasm: ## the core builds for every kind of target
	GOOS=js GOARCH=wasm go build ./...
	GOOS=wasip1 GOARCH=wasm go build ./...
	GOOS=windows GOARCH=amd64 go build ./...
	GOOS=linux GOARCH=386 go build ./...
	GOEXPERIMENT=simd GOOS=js GOARCH=wasm go build ./...
	GOEXPERIMENT=simd GOOS=linux GOARCH=arm64 go build ./...
	GOEXPERIMENT=simd GOOS=linux GOARCH=386 go build ./...

fuzz:
	go test ./parse -run '^$$' -fuzz FuzzChunks -fuzztime $(FUZZTIME)
	go test ./screen -run '^$$' -fuzz FuzzScreen -fuzztime $(FUZZTIME)
	go test ./screen -run '^$$' -fuzz FuzzImages -fuzztime $(FUZZTIME) -fuzzminimizetime 5x
	go test ./screen -run '^$$' -fuzz FuzzRestore -fuzztime $(FUZZTIME) -fuzzminimizetime 5x
	go test ./record -run '^$$' -fuzz FuzzOpen -fuzztime $(FUZZTIME) -fuzzminimizetime 5x
	go test ./screen -run '^$$' -fuzz FuzzReplies -fuzztime $(FUZZTIME) -fuzzminimizetime 5x
	go test ./access -run '^$$' -fuzz FuzzReader -fuzztime $(FUZZTIME) -fuzzminimizetime 5x
	go test ./text -run '^$$' -fuzz FuzzParse -fuzztime $(FUZZTIME) -fuzzminimizetime 5x

bench:
	go test ./... -run '^$$' -bench .
	GOEXPERIMENT=simd go test ./vec ./parse ./render -run '^$$' -bench .

bench-allocs: ## the table of allocations in the README
	go test ./parse ./screen -p 1 -run '^$$' -bench '^Benchmark(Parse|Steady)$$' -benchtime 500x

oracle: ## build the containers the comparisons run in
	docker build -t $(GHOSTTY_IMAGE) conformance/ghostty
	docker build -t pinax-shells conformance/shells
	docker build -t pinax-pdf conformance/pdf
	docker build -t pinax-apps conformance/apps

corpus: ## record the programs of the corpus again
	docker build -t pinax-corpus conformance/corpus
	docker run --rm --hostname sample -v "$(CURDIR)/conformance/corpus/testdata:/out" pinax-corpus
	cd tuitest/bubble && go test . -run TestCorpus -corpus "$(CURDIR)/conformance/corpus/testdata/bubbletea.vt"
	cd conformance && go test . -run TestCorpus -update

xterm: ## look up again what a real xterm does with the cases
	docker build -t pinax-xterm conformance/xterm
	docker run --rm -v "$(CURDIR)/conformance/xterm:/out" pinax-xterm /out/xterm.tsv

esctest: ## run esctest2 with pinax as the terminal
	docker build -t pinax-esctest -f conformance/esctest/Dockerfile .
	conformance/esctest/run.sh conformance/out

conformance: oracle compare

# Five tests run for FUZZTIME each, side by side only as far as there are CPUs.
compare: ## conformance with containers that are already built
	cd conformance && go vet ./... && PINAX_FUZZTIME=$(FUZZTIME) go test -count=1 -timeout 45m ./...
	mkdir -p conformance/out && cd export/pdf && go test -count=1 . -run TestSession -out "$(CURDIR)/conformance/out/session.pdf"
	docker run --rm -v "$(CURDIR)/conformance/out:/w" pinax-pdf qpdf --check session.pdf

generate:
	cd uni && go generate
