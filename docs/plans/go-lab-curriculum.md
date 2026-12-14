# go-lab — Core-Go Learning Lab: 5 Projects from Mid to Advanced

> Supersedes the earlier `go-ai-lead` AI lead-scoring plan (abandoned: user wants **core Go only**, multiple projects, learning-first).

## Goal

Build a learning lab of **5 independent, runnable Go projects** — 3 mid-level, 2 advanced — each chosen to teach a distinct cluster of Go concepts, sequenced so every project reuses what the previous one taught. Deliver full end-to-end designs now, then **implement one project at a time**, pausing after each for the learner's review and a concept recap.

**Curriculum (approved by user):**

| # | Project | Level | What you build | Primary concept cluster |
|---|---|---|---|---|
| P1 | `taskflow` | Mid | Concurrent task-pipeline CLI | goroutines, channels, `select`, `context`, `sync`, worker pools, error handling |
| P2 | `ledger` | Mid | Accounting REST API with SQLite | `net/http`, middleware, `database/sql`, transactions, `slog`, API testing |
| P3 | `streampipe` | Mid | Streaming log-analysis CLI | `io`/`bufio`, generics, regexp, profiling/benchmarks, memory optimization |
| P4 | `distkv` | Advanced | Replicated key-value store | network/binary protocols, WAL, snapshots, consensus-lite, concurrency safety |
| P5 | `lintlite` | Advanced | AST-based Go static analyzer | `go/ast`/`go/parser`/`go/types`, rule engine, parallel analysis, golden tests |

## Constraints

- **Core Go only. No AI, no LLM calls, no Kimchi API.**
- **Stdlib-first.** The *only* non-stdlib dependency across the whole lab is `modernc.org/sqlite` in P2 (verified CGO-free, driver name `"sqlite"`). Everything else uses Go's standard library — `errgroup`, cobra, viper, testify etc. are deliberately excluded: reimplementing them small-scale *is* the exercise.
- **Go 1.27.5** (verified installed at `/opt/homebrew/bin/go`, Homebrew). Module directive `go 1.27`, released features only (Go 1.22 routing/mux patterns OK).
- Teaching delivery: plain-text diagrams, comments that explain *why* (not *what*), short `NOTES.md` per project with a concept-to-code map. No hand-wavy stubs, no `TODO` placeholders in shipped code.
- Local development only: no remote pushes, no GitHub repo renames, no publishing without explicit user approval. Remote repo is currently `chanchalvdev/go-ai-lead`.
- Secrets/service work: none. All projects are offline except P2's local REST calls and P4's localhost networking.

## Repository layout (multi-module + workspace)

```
go-lab/
├── go.work                     # stitches the 5 modules together (go work init/use)
├── Makefile                    # lab-wide targets: test, vet, race, fmt-check, loccheck, bench
├── loccheck.json               # size limits (max file/function lines, max line length)
├── tools/loccheck/             # the tool that enforces loccheck.json (own module, outside go.work)
├── README.md                   # curriculum map, learning order, how to run each project
├── .gitignore
├── .github/workflows/ci.yml    # matrix job over the 5 projects
├── .kimchi/plans/              # this plan
└── projects/
    ├── 01-taskflow/   go.mod + cmd/... + internal/... + NOTES.md + tests
    ├── 02-ledger/     go.mod + cmd/... + internal/... + NOTES.md + tests
    ├── 03-streampipe/ go.mod + cmd/... + internal/... + NOTES.md + tests + benchmarks
    ├── 04-distkv/     go.mod + cmd/... + internal/... + NOTES.md + tests
    └── 05-lintlite/   go.mod + cmd/... + internal/... + NOTES.md + testdata/
```

**Why 5 modules (not one):** each project is a self-contained program you can `cd` into and run/test in isolation, exactly like five small repos. `go.work` (`work use ./projects/*`) makes the workspace act as one unit for tooling (`go test ./...` from root, editor gopls) without merging dependency graphs. Module paths: `github.com/chanchalvdev/go-lab/taskflow`, `.../ledger`, etc. (local path only; see Open Questions for remote rename).

**Cleanup of abandoned AI bootstrap:** delete `go.mod`, `go.sum` at root (were for the single-module AI app), rewrite root `Makefile`/`.gitignore`, replace `.env.example` (remove all KIMCHI_* vars).

## Execution process (approved workflow)

1. This plan approved once, up front.
2. Implement **P1 → P2 → P3 → P4 → P5** in order. No parallel projects; each finished and green before the next begins.
3. After each project: `make vet test` for that module, then a **recap report** — concepts covered, file-by-file map, tricky design tradeoffs, 2–3 suggested exercises for the learner. **Pause for user review/learning; resume next project on user's go-ahead.**
4. Plan is the source of truth; any deviation is logged in a Decision Log delta.

## Verification Strategy (all projects)

- Per module: `gofmt -l .` empty, `go vet ./...`, `go test ./... -race` green, `go build ./...`.
- Workspace: `go work sync` clean; CI matrix runs the above for all 5.
- **Size limits:** `make loccheck` (also part of `make verify` and CI) enforces the per-file, per-function and per-line limits in `loccheck.json`. See AGENTS.md section 4b.
- Each project's own "Accept When" below is the acceptance gate. Tests use only stdlib (`testing`, `httptest`, `testing/quick`, fuzzing where useful) — no assertion library.
- No live network credentials needed anywhere. P2 storage tests use `t.TempDir()`.

---

## Chunk P1 — `taskflow`: Concurrent Task-Pipeline CLI (Mid)

**Mental model**: Go concurrency is *communication via channels + ownership by one goroutine* — not shared memory + locks. Cancellation must be *cooperative* through `context`.

**What it does**: reads a JSON list of tasks (shell-free simulated work: `{"id":"a", "kind":"compute|sleep|fetch", "duration_ms":N}`), runs them through a bounded worker pool with per-task timeout, retry with exponential backoff + jitter on classified-transient errors, rate limiting via `time.Ticker`, live progress on stdout, graceful SIGINT/SIGTERM drain, writes a JSON results report and a summary (succeeded/failed/retried, wall time vs serial time).

**Concepts → code map**

| Concept | Where it's exercised |
|---|---|
| goroutines + `sync.WaitGroup` | workers, result collector, progress reporter |
| buffered/directional channels (`chan<- Task`, `<-chan Result`) | queue, results |
| `select` + `default` | non-blocking send, backpressure/drop policy |
| `context.WithCancel/WithTimeout/WithDeadline`, `context.Cause` | per-task timeout, global shutdown |
| `sync.Mutex` vs channel-ownership (both, with rationale) | stats counters (two implementations compared in NOTES.md) |
| `atomic.Int64` | progress counter |
| `signal.NotifyContext` | graceful drain: stop intake, wait in-flight with timeout |
| error wrapping `%w`, `errors.Is/As`, sentinel vs typed | transient/permanent classification → retry policy |
| deterministic concurrency tests | injected `clock func()/sleep` so no wall-clock sleeps |

**Public interfaces**

```go
type Task struct { ID, Kind string; DurationMS int; MightFail bool }
type Result struct { TaskID string; Status Status; Attempts int; Duration time.Duration; Err string }
type Runner interface { Run(ctx context.Context, tasks []Task) (<-chan Result, error) }
// Pool options: Workers, MaxAttempts, BaseBackoff, TaskTimeout, RatePerSec, Clock (fake in tests)
```

**Files Changed**: `projects/01-taskflow/go.mod`, `cmd/taskflow/main.go`, `internal/task/task.go` (+`parse.go` JSON input, validation), `internal/runner/pool.go`, `internal/runner/retry.go`, `internal/runner/clock.go`, `internal/stats/stats.go`, `internal/report/report.go`, `*_test.go` beside each, `NOTES.md`, `README.md`, `testdata/tasks.json`.

**Accept When**: runnable CLI; pool respects worker bound & rate limit; SIGINT drains with bounded wait (verified in test); no goroutine leaks (post-run goroutine count returns to baseline); `-race` clean; summary math correct (concurrent speedup = serial sum / wall time within tolerance).

**Test Coverage**: parse+validation; pool concurrency invariant (in-flight never exceeds N) proven with a blocking task + counters; timeout fires; retried-then-succeeds; permanent error not retried; cancellation mid-run; stats correctness under `-race`; deterministic tests via fake clock; one benchmark (`BenchmarkPool`).

**Depends On**: repo scaffold. **Open Questions**: none.

---

## Chunk P2 — `ledger`: Accounting REST API + SQLite (Mid)

**Mental model**: dependency injection by *constructor injection of interfaces*, so HTTP, storage and domain logic are testable alone; a transaction = a unit of atomicity with explicit `DeferRollback` discipline.

**What it does**: double-entry-lite personal ledger: accounts, transactions (amount stored as **integer cents**, never float), transfer between two accounts atomically in one SQL transaction, filtered list + running balance, monthly report. Migrations applied on open.

**Concepts → code map**

| Concept | Where |
|---|---|
| `http.Server`, 1.22 `ServeMux` patterns (`GET /api/v1/accounts/{id}`), method+wildcard routing | router |
| middleware chain (`func(http.Handler) http.Handler` composition), request-scoped values | logging, request ID, panic recovery → JSON 500, optional bearer auth |
| `encoding/json` strict decode (`DisallowUnknownFields`), 400 vs 422 taxonomy, `{error,fields}` envelope | handlers |
| `database/sql`, prepared statements, `sql.Tx`, `BeginTx` + deferred `Rollback` | transfer (both rows + balance update atomically) |
| `sql.ErrNoRows` → domain sentinel → 404 | repository |
| `modernc.org/sqlite` (only non-stdlib dep), DSN `_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)`, `SetMaxOpenConns(1)` for writer | store |
| `slog` + custom `slog.Handler` context attrs (request ID via middleware logger) | logging |
| graceful shutdown `http.Server.Shutdown(ctx)` + signal | main |
| `//go:embed` + `html/template` (embedded dashboard, no JS toolchain) | `internal/web/` |
| API tests `httptest.NewServer`, golden JSON, `t.Cleanup` | tests |

**Public interfaces**

```go
type Store interface {
    CreateAccount(ctx, NewAccount) (Account, error)
    Transfer(ctx, fromID, toID int64, cents int64, memo string) (TransferID, error) // atomic
    ListTransactions(ctx, f Filter) ([]Transaction, int, error) // filter + pagination
    MonthlyReport(ctx, year int, month int) ([]CategoryTotal, error)
}
```

Endpoints: `GET /healthz`; `POST/GET /api/v1/accounts[/{id}]`; `POST /api/v1/transfers`; `GET /api/v1/transactions?account_id=&limit=&cursor=`; `GET /api/v1/reports/monthly?year=&month=`. Idempotent transfers via client `Idempotency-Key` header (insert-ignore + return original).

**Files Changed**: `projects/02-ledger/go.mod` (+`go.sum`), `cmd/ledger/main.go`, `internal/config/config.go`, `internal/store/store.go` `migrations.go` `accounts.go` `transfers.go`, `internal/domain/domain.go` (errors, money), `internal/api/server.go` `middleware.go` `handlers_*.go` `json.go`, `internal/web/` (embedded dashboard: `//go:embed` templates + `html/template` + tests), `*_test.go`, `testdata/golden/*.json`, `NOTES.md`, `README.md`, `.env.example` (ledger-only vars).

**Accept When**: transfer atomicity proven (failure mid-transfer leaves both balances unchanged — tested via injected constraint); cent arithmetic exact ($0.10 + $0.20 == 30); 404/400/409/422 mapping; idempotency: same key twice → one transfer; pagination cursor stable; graceful shutdown completes in-flight request; embedded dashboard renders from templates with context-safe escaping (script-injection test passes); `-race` green.

**Test Coverage**: store round-trips per entity, transaction rollback case, idempotency, report aggregation via seeded months; full HTTP integration with real SQLite in temp dir + strict-decode rejection cases; middleware panic & auth tests; money math property test with `testing/quick`.

**Depends On**: P1 (worker's `context` discipline reused; not a code dependency). **Open Questions**: none.

---

## Chunk P3 — `streampipe`: Streaming Log-Analysis CLI (Mid)

**Mental model**: `io.Reader`/`Writer` compose like Lego — pipelines that never hold the whole input in memory; generics let one algorithm serve many types; performance is *measured*, not guessed (bench + pprof).

**What it does**: reads access logs (NDJSON + a sample Apache-like regex format) from file/stdin, applies a composable pipeline `Reader → Decoder → Filter → Aggregate → Encoder`; emits top-K URIs by count/latency, per-status histogram, p95 latency; never buffers full input. Optional `gzip` reader. Flags choose input format, time window, top-K, output JSON/CSV/text.

**Concepts → code map**

| Concept | Where |
|---|---|
| `io.Reader`, `bufio.Scanner` with explicit `Buffer(max)`, `Scanner` line-limit pitfall shown and fixed | decoder |
| `io.Pipe` + goroutines for decoder→aggregator, `io.MultiWriter` for output tee | pipeline |
| generics (type params, `comparable`, ordered constraint) | `Stats[T Numeric]`, `TopK[K comparable,V Numeric]`, generic `Map/Filter[T,U]` |
| `regexp.MustCompile` at package init (not per line) + named groups | Apache-format parser |
| `time.Ticker` periodic progress emitter to stderr | progress |
| `runtime/pprof` + `net/http/pprof` (guarded flag) | CPU/heap profiling |
| benchmark + `AllocsPerRun` + `sync.Pool` buffer reuse | hot loop optimization, before/after numbers |
| `flag.NewFlagSet` subcommands (`analyze`, `generate`) + usage | CLI |
| fuzzing `FuzzDecodeLine` (Go 1.18+, stdlib) | parser robustness |

**Files Changed**: `projects/03-streampipe/go.mod`, `cmd/streampipe/main.go`, `internal/source/{file,stdin,gzip}.go`, `internal/format/{ndjson,apache,record}.go`, `internal/query/{filter,aggregate,topk}.go`, `internal/engine/engine.go` (generic pipeline), `internal/output/{json,csv,text}.go`, `*_test.go`, `testdata/*.log|.ndjson`, `NOTES.md` (with benchmark numbers), `README.md`.

**Accept When**: processes a synthetic 1 M-line file under configurable memory ceiling (assert RSS/heap from `runtime.ReadMemStats` in test baseline stays flat across 100 K vs 1 M, ±tolerance); topK/p95 verified against sample fixture; streaming writes (output begins before EOF); `go test -bench=. -benchmem` shows the optimized decoder strictly fewer allocations than baseline (both kept, numbers recorded in NOTES.md); profile flag dumps a loadable `.pprof`.

**Test Coverage**: decoder for both formats incl. malformed lines; scanner-buffer limit regression test; generic TopK correctness edge cases (ties, k>n); aggregator golden results; end-to-end over generated fixture; fuzz target; 2 benchmarks baseline-vs-optimized.

**Depends On**: P1 (channels/pipeline mental model). **Open Questions**: none.

---

## Chunk P4 — `distkv`: Replicated Key-Value Store (Advanced)

**Mental model**: safe distributed systems are boring code — protocol is bytes with a version byte, durability is `fsync`, availability is one leader + majority, correctness is proven with *networks you can break in tests*. All state mutates on **one owner's goroutine** (actor loop) — no lock soup.

**Scope honestly stated (Raft-*lite*)**: terms, randomized election timeouts, leader election (RequestVote vote granted with term/log up-to-dateness), `AppendEntries` heartbeat + log replication with conflict truncation, majority commit, snapshot + WAL truncation, client linearizable reads on leader (lease-free, serialized via leader log). **Explicit non-goals**: membership changes, pre-vote, sharding, byzantine faults, production globality. Single region, 3 nodes in-process for tests, real TCP for the CLI.

**What it does**: `cmd/dkv node --id n1 --peers ...` 3-node cluster over localhost TCP; `cmd/dkv put/get/delete` client with retry+leader redirect. Binary protocol versioned frames (`magic u16 | version u8 | type u8 | len u32 | crc32 u32 | payload`), numeric op enum.

**Concepts → code map**

| Concept | Where |
|---|---|
| `encoding/binary`, length-prefixed framing, crc32 checksum, `MaxFrameSize` guard | `internal/wire` |
| `net.Listener/Conn`, read/write deadlines, per-connection goroutine lifecycle, closed-conn cleanup | `internal/server` |
| actor-loop ownership (`for { select { case cmd := <-applyCh: ... } }`), `chan chan` reply pattern | `internal/node/state.go` |
| randomized `time.Timer` reset discipline, `time.After` leak trap explained | `internal/node/election.go` |
| WAL append + `f.Sync`, checksum on read, torn-write recovery | `internal/storage/wal.go` |
| atomic snapshot (`tmp` + `os.Rename`) + WAL truncation | `internal/storage/snapshot.go` |
| `testing` deterministic sim net (drop/delay/partition hooks, seeded RNG) | `internal/nettest` |
| `slog` with per-node attrs, `sync.Once`, `errors.Join` cleanup | throughout |

**Public interfaces**

```go
type Transport interface { Send(ctx, to PeerID, msg Message) error; Recv() <-chan Envelope }
type Store interface { Get(k string) ([]byte, bool); Apply(cmd Command) (Result, error); Snapshot() ([]byte, error); Restore([]byte) error }
type Node interface { Propose(ctx, cmd Command) (Result, error) } // leader-only write path, read-only follower redirect
```

**Files Changed**: `projects/04-distkv/go.mod`, `cmd/dkv/main.go` (node/client subcommands), `internal/wire/frame.go`+`message.go`, `internal/server/conn.go`+`server.go`, `internal/node/{node,election,replication,apply}.go`, `internal/storage/{wal,snapshot,store}.go`, `internal/nettest/{net,transport}.go`, `internal/client/client.go`, `*_test.go`, `NOTES.md` (safety argument + invariant list!), `README.md`.

**Accept When** (all verifiable in tests): (a) leader elected exactly once per term in a stable sim net; (b) proposed writes replicated to majority before client ack; (c) kill-and-restart node recovers identical state from WAL+snapshot; torn at arbitrary byte offset returns clean error, no partial apply; (d) network partition: minority leader can't ack new writes; rejoin heals and log-converges; (e) corruption of CRC frame rejected without panic; (f) no goroutine leak across 100 start/stop cycles; `-race` green.

**Test Coverage**: wire round-trip and fuzz; WAL crash recovery with byte-offset fault injection; snapshot/compaction; election randomized-timeout determinism via fake clock; election safety and leader-availability sim scenarios (seeded, logged so failures reproduce); end-to-end real-TCP 3-node smoke; invariant helper: committed entries never differ between nodes (checked after each scenario step).

**Depends On**: P1 (channels/select/context discipline), P2 (interfaces for test seams). **Open Questions**: none (Raft non-goals as above are the scope line).

---

## Chunk P5 — `lintlite`: AST Static Analyzer (Advanced)

**Mental model**: a Go source file is a tree you can walk cheaply (`go/parser`/`ast.Inspect`); semantic meaning comes from `go/types`. Syntax-only rules are cheap and fast; type-aware rules catch real bugs.

**What it does**: CLI `lintlite ./... [--format=json|text]` loads packages **without** `x/tools` (drives `go list -json ./...`, then parses files with `go/parser` — stdlib only), runs a pluggable rule registry in a bounded parallel pool (P1 skill replay), prints `file:line:col [rule] message` diagnostics. Golden `// want` annotation tests, dogfoods itself as CI lint.

**Initial rules (6, each with rationale + false-positive notes in NOTES.md)**

| Rule | Level | Catches |
|---|---|---|
| `blank-err` | syntax+types | `x, _ := f()` where the blank is an `error` type |
| `no-default-ctx` | syntax | `context.Background()`/`TODO()` inside a non-main function taking no ctx param |
| `http-no-timeout` | types | `http.Client{}`/`&http.Client{}` literals with zero `Timeout` |
| `defer-in-loop` | syntax | `defer` directly in loop body (fd leak risk) |
| `printf-directive` | syntax+types | `fmt.Printf` verb count vs arg count for constant format strings |
| `ignored-json-error` | syntax | `json.Unmarshal(b, &v)` error return discarded via single assignment |

**Concepts → code map**: `go/token.FileSet`→`Position` mapping; `ast.Inspect` visitor+parent stacks; `types.Config`+`types.Info{Types,Defs,Uses}` (`go/importer` for stdlib deps, gracefully degrade to syntax-only when type info unavailable); rule plugin interface `Rule{Name() string; Apply(ctx *FileContext) []Diagnostic}` + registry `[]Rule`; `ast.CommentMap` for `//lintlite:ignore <rule>` suppression; golden harness parsing `// want rule@line`. Output `--format=json|text`, exit code 1 on any finding (CI-friendly). **Decision: v1 has no autofix; `--fix` flag omitted to avoid unsafe rewrites.**

**Files Changed**: `projects/05-lintlite/go.mod`, `cmd/lintlite/main.go`, `internal/load/packages.go` (`go list -json` parse), `internal/engine/{rule,registry,engine}.go`, `internal/engine/{filectx,diag}.go`, `internal/rules/*.go` (one file per rule + tests), `internal/report/{text,json}.go`, `internal/golden/golden_test.go` + `testdata/src/...` annotated fixtures, `NOTES.md` (syntax vs type-aware tradeoff), `README.md`.

**Accept When**: all 6 rules flag their fixture cases and produce zero false positives on the fixture package's clean file AND on this lab's own modules (self-run output clean or explicitly allow-listed with reasons); parallel engine deterministic output (sorted file:line); type-unavailable fallback degrades rules, not crash; `--format=json` validates against a documented schema; exit codes correct; `-race` green; `go vet ./...` on lintlite itself clean.

**Test Coverage**: per-rule golden `// want` suites incl. negative cases; FileSet position accuracy test; suppression comment test; engine determinism under parallelism; JSON output schema golden; end-to-end `lintlite ./testdata/src/...` snapshot; one benchmark analyzing a synthetic 200-file package.

**Depends On**: P1 (parallel pool). **Open Questions**: none.

---

## Verification Strategy (project order & gates)

1. `go work sync` after each module is added.
2. Per chunk: `cd projects/NN-... && go build ./... && go vet ./... && go test ./... -race` green; root `make verify` green (gofmt check + all projects + size limits).
3. P2 runs live REST smoke via `httptest` integration tests (no external service).
4. P3 benchmark numbers baseline-vs-optimized recorded in NOTES.md.
5. P4 sim scenarios seeded; failures print seed for repro. Local 3-node smoke optional, not required offline.
6. P5 self-analysis clean.
7. After each: recap + pause for user review (see Execution process).

## Decision Log

| Decision | Rationale / alternative rejected |
|---|---|
| Drop the AI project entirely | User pivot: core Go only, learning-first. Old plan superseded (this file). |
| 5 separate Go modules + `go.work` | Each project standalone `cd`+run/test-able, isolated deps; workspace keeps cross-project tooling. Rejected single monolithic module (blurs project boundaries). |
| Stdlib-only except `modernc.org/sqlite` (P2, CGO-free, verified) | Learning internals beats gluing libraries; no C toolchain hassle. Rejected chi/gin, cobra, testify, x/sync errgroup, x/tools/go/packages. |
| Project order P1→P5 | Concurrency primitives first; HTTP/DB reuse `context`; generics after channels; distributed & AST last (need all previous). |
| P4 = leader+replication+WAL/snapshot, not full Raft | Full Raft (membership/pre-vote) is months; a safe, testable subset teaches the core safety model. Non-goals stated explicitly. |
| P5 uses `go list` + stdlib instead of `x/tools/go/packages` | Same lesson, zero deps; acceptable perf/accuracy cost documented in NOTES.md. |
| P5 ships no autofix (`--fix` omitted) | Unsafe rewrites are worse than no fix; diagnostics-only is honest v1. |
| Deterministic fakes (clock, network, RNG) over sleeps | Flake-free concurrency tests; the *testing mindset* is itself a lab outcome. |
| Module path `github.com/chanchalvdev/go-lab/...` while remote still `go-ai-lead` | Local path is cosmetic for internal builds; remote rename needs explicit user approval. |

## Open Questions (outside chunks)

1. **GitHub repo rename `go-ai-lead` → `go-lab`** — user chose the rename, but renaming the *remote* is an irreversible-ish remote action: **do not do it without explicit second confirmation**; default this build renames only local module paths.
2. Timing: build P1 first, then user says go for P2 etc. (already user-specified).

## Risks

- **Advanced chunks are big.** Mitigation: P4/P5 internally sequenced (wire → storage → election → replication; parser → rules → engine), each step green. Never ship half-working projects.
- **Learner pacing.** Project size differences are stark (P1 ~1 day of writing vs P4 ~3). Recaps and pause gates prevent overwhelm; per-project NOTES.md is the study artifact.
- **P4 network-sim test complexity** could balloon. Mitigation: fixed 5 named scenarios (above), seeded RNG, no property-based exploration in v1.
- **P5 type-checking via stdlib `go/importer`** may miss local cross-package types: mitigated by rules requiring only same-file type info + documented graceful degradation.
- Historical remote repo name mismatch (above) — cosmetic only unless user requests rename.
