PROJECTS := $(sort $(wildcard projects/*))

.PHONY: build test test-race vet bench fmt fmt-check verify clean

## build: compile every project module
build:
	@for p in $(PROJECTS); do echo "==> build $$p"; (cd $$p && go build ./...) || exit 1; done

## test: run unit tests for every project
test:
	@for p in $(PROJECTS); do echo "==> test $$p"; (cd $$p && go test ./...) || exit 1; done

## test-race: run tests with the race detector for every project
test-race:
	@for p in $(PROJECTS); do echo "==> test -race $$p"; (cd $$p && go test ./... -race) || exit 1; done

## vet: run go vet for every project
vet:
	@for p in $(PROJECTS); do echo "==> vet $$p"; (cd $$p && go vet ./...) || exit 1; done

## bench: run benchmarks for every project
bench:
	@for p in $(PROJECTS); do echo "==> bench $$p"; (cd $$p && go test ./... -bench=. -benchmem -run=^$$) || exit 1; done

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
