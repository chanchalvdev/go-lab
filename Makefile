PROJECTS := $(sort $(wildcard projects/*))

# Modules whose implementation has not started yet (docs + go.mod only)
# are skipped automatically: go vet / go test fail on packages that have
# no Go files, so the lab-wide targets guard on that.
.PHONY: build test test-race vet bench fmt fmt-check loccheck apidocs apidocs-build apidocs-install apidocs-uninstall verify clean

# The address the documentation portal listens on.
APIDOCS_ADDR ?= localhost:8080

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

## loccheck: fail if any file or function exceeds the size limits
#
# The tool lives in tools/loccheck, its own module, and is deliberately not
# part of go.work: the workspace file has to stay identical on every
# branch. GOWORK=off keeps it out of the workspace, and it is run from
# inside its own directory because `go run` resolves the package path
# relative to the current module.
#
# The limits themselves live in loccheck.json at the repo root, so the
# numbers can be changed without touching Go code.
loccheck:
	@echo "==> loccheck (size limits)"
	@cd tools/loccheck && GOWORK=off go run . -root ../.. -limits ../../loccheck.json

## apidocs: serve the documentation portal for the whole lab
#
# One port: the guide and notes of every project, the Go API of every
# package, and an OpenAPI reference generated from the source. The Scalar
# bundle is vendored, so it works with no internet connection.
apidocs:
	@cd tools/apidocs && GOWORK=off go run ./cmd/apidocs -root ../.. -addr $(APIDOCS_ADDR)

## apidocs-build: build the portal binary into bin/
apidocs-build:
	@mkdir -p bin
	@cd tools/apidocs && GOWORK=off go build -o ../../bin/apidocs ./cmd/apidocs
	@echo "==> built bin/apidocs"

## apidocs-install: install the portal as a macOS background service
#
# launchd is the right mechanism for something that should be up whenever
# the machine is on: it starts at login and restarts the service if it
# dies. The plist is edited to point at this checkout, so it has to be
# reinstalled after moving the repository.
apidocs-install: apidocs-build
	@mkdir -p $(HOME)/Library/LaunchAgents
	@sed -e 's|/Users/chanchal/Desktop/Chanchal/go-lab/.worktrees/p1-taskflow|$(CURDIR)|g' \
		tools/apidocs/com.example.go-lab.apidocs.plist > $(HOME)/Library/LaunchAgents/com.example.go-lab.apidocs.plist
	@launchctl unload $(HOME)/Library/LaunchAgents/com.example.go-lab.apidocs.plist 2>/dev/null || true
	@launchctl load $(HOME)/Library/LaunchAgents/com.example.go-lab.apidocs.plist
	@sleep 1
	@echo "==> the portal is serving on $(APIDOCS_ADDR)"
	@echo "    stop it with: launchctl unload $(HOME)/Library/LaunchAgents/com.example.go-lab.apidocs.plist"

## apidocs-uninstall: stop the portal service
apidocs-uninstall:
	@launchctl unload $(HOME)/Library/LaunchAgents/com.example.go-lab.apidocs.plist 2>/dev/null || true
	@rm -f $(HOME)/Library/LaunchAgents/com.example.go-lab.apidocs.plist
	@echo "==> the portal service is removed"

## verify: the gate that must pass before any review (fmt + vet + race tests + size limits)
verify: fmt-check vet test-race loccheck

## clean: remove build artifacts
clean:
	rm -rf bin
