PROJECTS := $(sort $(wildcard projects/*))

# Modules whose implementation has not started yet (docs + go.mod only)
# are skipped automatically: go vet / go test fail on packages that have
# no Go files, so the lab-wide targets guard on that.
.PHONY: build test test-race vet bench fmt fmt-check verify clean

## build: compile every project module
build:
	@for p in $(PROJECTS); do \
		if [ -z "$$(find $$p -name '*.go' -print -quit 2>/dev/null)" ]; then echo "==> build $$p (skipped: no Go files yet)"; continue; fi; \
		echo "==> build $$p"; (cd $$p && go build ./...) || exit 1; \
	done

## test: run unit tests for every project
test:
	@for p in $(PROJECTS); do \
		if [ -z "$$(find $$p -name '*.go' -print -quit 2>/dev/null)" ]; then echo "==> test $$p (skipped: no Go files yet)"; continue; fi; \
		echo "==> test $$p"; (cd $$p && go test ./...) || exit 1; \
	done

## test-race: run tests with the race detector for every project
test-race:
	@for p in $(PROJECTS); do \
		if [ -z "$$(find $$p -name '*.go' -print -quit 2>/dev/null)" ]; then echo "==> test -race $$p (skipped: no Go files yet)"; continue; fi; \
		echo "==> test -race $$p"; (cd $$p && go test ./... -race) || exit 1; \
	done

## vet: run go vet for every project
vet:
	@for p in $(PROJECTS); do \
		if [ -z "$$(find $$p -name '*.go' -print -quit 2>/dev/null)" ]; then echo "==> vet $$p (skipped: no Go files yet)"; continue; fi; \
		echo "==> vet $$p"; (cd $$p && go vet ./...) || exit 1; \
	done

## bench: run benchmarks for every project
bench:
	@for p in $(PROJECTS); do \
		if [ -z "$$(find $$p -name '*.go' -print -quit 2>/dev/null)" ]; then echo "==> bench $$p (skipped: no Go files yet)"; continue; fi; \
		echo "==> bench $$p"; (cd $$p && go test ./... -bench=. -benchmem -run=^$$) || exit 1; \
	done

## fmt: format the whole lab
fmt:
	gofmt -w .

## fmt-check: fail if anything is not gofmt-clean
fmt-check:
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "gofmt needed on:"; echo "$$out"; exit 1; fi

## verify: the gate that must pass before any review (fmt + vet + race tests)
verify: fmt-check vet test-race

## clean: remove build artifacts
clean:
	rm -rf bin
