# go-lab — Core-Go Learning Lab

**One repo. Five standalone Go projects. Three mid-level, two advanced. Zero frameworks, zero AI — just Go, learned by building real systems.**

> [!IMPORTANT]
> Working agreement: **nothing is implemented until you ask and approve.** Every project goes through a full lifecycle plan (design → develop → test → deploy) that you review *before* code is written. One project at a time, one branch per project.

---

## 1. Why this lab exists

Most "learn Go" paths stop at syntax tours. This lab is the opposite: **five small but real systems**, each built almost entirely with Go's standard library, each engineered to teach one cluster of concepts deeply. The standard library is deliberately used *instead of* popular libraries (cobra, testify, chi, x/sync) — reimplementing the small-scale version of each is the exercise itself.

The one exception: Project 2 uses [`modernc.org/sqlite`](https://pkg.go.dev/modernc.org/sqlite) (pure-Go SQLite, no C compiler needed) for real SQL persistence.

## 2. The curriculum at a glance

| # | Project | Level | What you build | Core concepts you learn |
|---|---------|-------|----------------|-------------------------|
| P1 | **taskflow** | Mid | Concurrent task-pipeline CLI | goroutines, channels, `select`, `context`, `sync`, worker pools, retry/backoff, graceful shutdown |
| P2 | **ledger** | Mid | Accounting REST API + SQLite | `net/http` (1.22 routing), middleware, `database/sql`, transactions, `slog`, `httptest` |
| P3 | **streampipe** | Mid | Streaming log-analysis CLI | `io.Reader/Writer`, `bufio`, generics, `regexp`, `sync.Pool`, benchmarks, `pprof`, fuzzing |
| P4 | **distkv** | Advanced | Replicated key-value store | TCP binary protocol, WAL durability, snapshots, leader election + log replication (Raft-lite), fault-injection testing |
| P5 | **lintlite** | Advanced | AST-based static analyzer | `go/parser`, `go/ast`, `go/types`, rule-engine design, parallel analysis, golden-file tests |

## 3. Learning path — why this order

```
P1 taskflow          P2 ledger           P3 streampipe        P4 distkv            P5 lintlite
concurrency    ──►   use ctx in a   ──►  stream the      ──►  distribute the ──►  read Go itself
primitives          real service         data pipeline         state, prove it       as a tree
(channels,ctx)       (http, SQL, tx)      (io, generics)        (net, WAL, raft)      (ast, types)
```

Each project **reuses what the previous one taught** — P2's handlers take `context` from P1; P3's pipeline channels come from P1; P4's test harness is P1's deterministic-fake discipline; P5's engine runs a P1-style parallel pool. Nothing is learned once and dropped.

## 4. Repository layout

```
go-lab/
├── README.md                  ← you are here (curriculum guide)
├── go.work                    ← Go workspace file: ties the 5 modules together
├── Makefile                   ← lab-wide targets (test, vet, race, fmt-check)
├── .github/workflows/ci.yml   ← CI matrix: builds & tests every project
└── projects/
    ├── 01-taskflow/     go.mod + cmd/ + internal/ + tests + NOTES.md
    ├── 02-ledger/       go.mod + cmd/ + internal/ + tests + NOTES.md
    ├── 03-streampipe/   go.mod + cmd/ + internal/ + tests + benchmarks + NOTES.md
    ├── 04-distkv/       go.mod + cmd/ + internal/ + tests + NOTES.md
    └── 05-lintlite/     go.mod + cmd/ + internal/ + tests + testdata/ + NOTES.md
```

**Multi-module, explained simply.** In Go, a *module* is a folder with a `go.mod` file — the unit `go build`/`go test` work on. This lab uses **five separate modules** so each project is a self-contained program: `cd projects/01-taskflow && go test ./...` tests just that project, and the folder can later be lifted out as its own GitHub repo unchanged. The root `go.work` (Go's *workspace* feature) stitches them back into one unit for editing and running commands across the whole repo, without merging their dependency lists.

## 5. Golden rules of this lab

1. **Stdlib-first** — the only non-stdlib dependency in the whole lab is `modernc.org/sqlite` (P2).
2. **No stubs, no TODOs** — every project ships working, runnable code.
3. **`go test ./... -race` must be green** — the race detector is always on.
4. **Deterministic tests** — injected clocks, seeded RNG, simulated networks. No `time.Sleep`-and-pray tests.
5. **Every project ships `NOTES.md`** — a concept → file map with the *why* behind each design decision, plus exercises.
6. **Review gates** — nothing moves to the next project without your explicit go-ahead.
7. **Every project demos itself** — each README includes a demo section with *real terminal output* (progress, retries, report summary); projects with a UI (P2) serve it from the same binary. A project only looks complete when its README proves it works.

## 6. The five projects, end to end

### P1 — `taskflow` · Concurrent Task-Pipeline CLI *(mid)*

**Branch:** `p1-taskflow` · **Status:** planned

Reads a JSON task list (`{"id", "kind": "compute|sleep|fetch", "duration_ms", "might_fail"}`) and runs it through a bounded worker pool with per-task timeouts, transient-error retry (exponential backoff + jitter), rate limiting, live progress, SIGINT/SIGTERM drain, and a JSON results report with wall-time vs serial-time comparison.

- **Key types:** `Task`, `Result`, `Runner.Run(ctx, tasks) (<-chan Result, error)`, pool options (`Workers`, `MaxAttempts`, `BaseBackoff`, `TaskTimeout`, `RatePerSec`, injectable `Clock`)
- **You learn:** goroutines, buffered/directional channels, `select`+`default`, `context` cancellation/timeout/`Cause`, `WaitGroup`, `sync.Mutex` vs channel ownership, `atomic.Int64`, `signal.NotifyContext`, error wrapping + `errors.Is/As`, fake-clock testing, goroutine-leak checks
- **Accept when:** worker bound never exceeded, rate limit respected, Ctrl-C drains in bounded time, zero goroutine leaks, `-race` clean, summary math correct

### P2 — `ledger` · Accounting REST API + SQLite *(mid)*

**Branch:** `p2-ledger` · **Status:** planned

Double-entry-lite personal ledger: accounts, integer-cents transactions, atomic two-account transfers in one SQL transaction, filtered/paginated history, monthly reports, idempotency keys, migrations on open.

- **Endpoints:** `GET /healthz` · `POST|GET /api/v1/accounts[/{id}]` · `POST /api/v1/transfers` · `GET /api/v1/transactions?account_id=&limit=&cursor=` · `GET /api/v1/reports/monthly?year=&month=`
- **Stack:** stdlib `net/http` (1.22 method+wildcard routing), middleware chain (request-ID, `slog` logging, panic-recovery → JSON 500, optional bearer auth), strict JSON decoding, `database/sql` + `BeginTx`/deferred `Rollback`, WAL mode + `busy_timeout`
- **Dashboard:** an embedded HTML UI served by the **same binary** — `//go:embed` + `html/template`, no JS toolchain, no npm — so the demo of the API is a real web page in a browser, not just curl output
- **You learn:** DI via constructor-injected interfaces, error taxonomy → HTTP codes (400/404/409/422), `httptest` golden tests, graceful `http.Server.Shutdown`, `//go:embed` (templates compiled into the binary), `html/template` (context-aware auto-escaping)
- **Accept when:** mid-transfer failure leaves both balances untouched (proven), idempotent retries return the original transfer, cent arithmetic exact, `-race` green

### P3 — `streampipe` · Streaming Log-Analysis CLI *(mid)*

**Branch:** `p3-streampipe` · **Status:** planned

Streams access logs (NDJSON + Apache Common Log via regex) from file/stdin/gzip through `Reader → Decoder → Filter → Aggregate → Encoder` — top-K URIs, status histogram, p95 latency — **never buffering the whole input**. Optional live progress and pprof profiling.

- **You learn:** `io.Reader/Writer` composition, `io.Pipe`, `bufio.Scanner.Buffer` pitfalls, generics (`TopK[K, V]`, `Stats[T]`), package-init `regexp.MustCompile`, `sync.Pool`, `testing` benchmarks + `AllocsPerRun`, `runtime/pprof`, fuzzing (`FuzzDecodeLine`)
- **Accept when:** flat memory from 100K to 1M lines, allocation count strictly reduced baseline→optimized (numbers recorded), streaming output starts before EOF

### P4 — `distkv` · Replicated Key-Value Store *(advanced)*

**Branch:** `p4-distkv` · **Status:** planned

Three-node cluster over localhost TCP (`dkv node --id n1 --peers ...`) + client CLI (`dkv put/get/delete`). Custom versioned binary frames (`magic|version|type|len|crc32|payload`), write-ahead log with checksums and `fsync`, atomic snapshots + log compaction, leader election with randomized timeouts, `AppendEntries` replication with conflict truncation, majority commit.

- **Scope honesty (Raft-lite):** terms, election, replication, snapshots — *not* membership changes, pre-vote, or sharding. All state mutates on one owner goroutine (actor loop).
- **You learn:** `encoding/binary` framing, `net.Conn` deadlines + lifecycle, `time.Timer` reset discipline (and the `time.After` leak trap), WAL/crash recovery, seeded fault-injection sim net (drop/delay/partition)
- **Accept when:** one leader per term, majority replication before ack, restart recovers identical state from WAL+snapshot, torn write at any byte offset → clean error, minority-partition leader can't commit, 100 start/stop cycles leak nothing

### P5 — `lintlite` · AST-Based Static Analyzer *(advanced)*

**Branch:** `p5-lintlite` · **Status:** planned

CLI `lintlite ./... [--format=json|text]` that loads packages **without** `x/tools` (drives `go list -json` + `go/parser`), runs a pluggable rule registry in a bounded parallel pool, prints `file:line:col [rule] message`, exits 1 on findings, and lints itself in CI.

- **Initial rules (6):** `blank-err`, `no-default-ctx`, `http-no-timeout`, `defer-in-loop`, `printf-directive`, `ignored-json-error`
- **You learn:** `go/token.FileSet` → positions, `ast.Inspect` with parent stacks, `types.Info` type-checking with graceful degradation, `ast.CommentMap` suppressions (`//lintlite:ignore`), golden `// want` test harness, deterministic parallel output
- **Accept when:** all rules flag fixtures with zero false positives on this lab's own code, output stable under parallelism, JSON output matches schema

## 7. Development lifecycle — how every project is built

Every project (including P1) follows the same full lifecycle, **planned and approved before any code**:

| Phase | What happens | What you get to review |
|-------|--------------|------------------------|
| **1. Plan** | Full step-by-step plan for *this project only* — every design decision, file, function signature, test, and run instruction | The plan document — approve before development starts |
| **2. Design** | Types, interfaces, package layout, data flow diagrams committed in the plan | Included in phase 1 |
| **3. Develop** | Implementation in milestone-sized steps, each one compiling | Nothing — this phase only runs after your approval |
| **4. Test** | Unit + integration + race + (P3) benchmarks + (P4) fault-injection scenarios, all green | Test output + what each test proves |
| **5. Review** | Recap: concept → file map, design tradeoffs, 2–3 exercises for you | Recap report — **hard stop until you say continue** |
| **6. Deploy** | Learning-lab deployment: `go build` release binaries, README run instructions, (P2/P4) optional container; branch merged forward to the next project's base | Built artifacts + how to run them |

## 8. Repository & branch strategy

### 8.1 One repo while learning, five repos when published

This lab is developed as **one repository containing five independent Go modules**.
That is the right shape *while learning* — one clone, one `go.work`, one CI, and the
whole learning path visible side by side.

For a **GitHub profile**, the five modules become **five separate public repositories**
once each project is finished. Why: a pinned repository is one tile on a profile, and
GitHub allows **six pins**. A monorepo would permanently use one slot for five
projects, so each finished project gets its own repo, its own description, its own
topics, and its own pin.

| Phase | When | What happens |
|-------|------|--------------|
| 1. Learn | now | Build inside `go-lab`, one branch per project, PR → `master` |
| 2. Extract | as each project merges | `git filter-repo` the project folder into its own repo, history intact |
| 3. Polish | after extraction | Per-repo README (problem → design → demo output), topics, release tag |
| 4. Pin | when 2–3 projects are done | Pin all five finished projects (limit: 6) |
| 5. Profile | at the end | Create public `chanchalvdev/chanchalvdev` with a README.md → your profile shows the journey |

`go-lab` stays public as the **curriculum** repo: its README is the learning path, which
is itself a credible artifact.

The exact, repeatable extraction recipe (commands, import-path rewrite, README template,
topic list per project) lives in **[`docs/plans/extraction-playbook.md`](docs/plans/extraction-playbook.md)**.

### 8.2 Branches

```
master (base: README + lab scaffolding + merged projects)
  ├── p1-taskflow   ← current
  ├── p2-ledger
  ├── p3-streampipe
  ├── p4-distkv
  └── p5-lintlite
```

- One branch per project; **linear progression** — each project branches from the point
  where the previous project merged into `master`, so every project's diff against
  `master` contains only its own work.
- `go.work` is **canonical**: it lists all five modules identically on every branch, so
  no branch ever has to edit it and merges never conflict there.
- Nothing is pushed, force-pushed, or merged without explicit approval.

## 9. Prerequisites

- **Go 1.27+** (`go version`) — verified installed (go1.27.5 darwin/arm64)
- `git`, `make` (optional — plain `go` commands work everywhere)
- Comfortable with Go basics: structs, slices, maps, interfaces, functions, `defer`. Everything else is taught in-project.

## 9b. The documentation portal

Everything in the lab is documented on **one port**:

```bash
make apidocs            # serves on http://localhost:8080
make apidocs-install    # installs it as a macOS background service
```

The `apidocs-install` target registers a `launchd` agent, so the portal
is up whenever the machine is on and restarts itself if it dies.

It serves the guide and notes of every project, the Go API of every
package, and an **OpenAPI reference** rendered by [Scalar](https://scalar.com).

Two things make it worth having:

- **The OpenAPI document is generated from the Go source**, so it cannot
  drift from the code it describes. A hand-written `openapi.yaml` is a
  second source of truth that goes stale the moment a field is renamed.
- **The Scalar bundle is vendored** into the binary, so the portal works
  with no internet connection — the same no-npm rule P2's dashboard
  follows.

It is built with the standard library only, including the OpenAPI
generator (`go/ast` + `go/types`). See
[`tools/apidocs/README.md`](tools/apidocs/README.md) for the details.

## 10. How to study each project

1. Read the project's `NOTES.md` **before** the code — concept → file map.
2. Run `go test ./... -race -v` and read the test names; they're the spec.
3. Run the CLI itself with the README examples.
4. Do the exercises at the end of `NOTES.md` (they extend, not repeat, the code).
5. Break something on purpose (change a buffer size, remove a `ctx` check) and watch the tests catch it.

## 11. Current status

| Branch | Project | Status |
|--------|---------|--------|
| `p1-taskflow` | Concurrent pipeline CLI | 🟢 Complete — worker pool, timeouts, retry with backoff, rate limit, graceful stop, JSON report |
| `p2-ledger` | REST + SQLite API | ⚪ Planned |
| `p3-streampipe` | Streaming analysis CLI | ⚪ Planned |
| `p4-distkv` | Replicated KV store | ⚪ Planned |
| `p5-lintlite` | Static analyzer | ⚪ Planned |

---

*Detailed engineering plan: [`docs/plans/go-lab-curriculum.md`](docs/plans/go-lab-curriculum.md) · Project plans: [`docs/plans/`](docs/plans/)*
