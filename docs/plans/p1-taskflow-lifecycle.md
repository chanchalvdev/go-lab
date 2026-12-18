# P1 · taskflow — Full Development Lifecycle Plan

> Branch: `p1-taskflow` · Level: mid · Status: **complete** — all nine milestones delivered, pushed and green in CI
> Repo root: `/Users/chanchal/Desktop/Chanchal/go-lab` · Module: `github.com/chanchalvdev/go-lab/taskflow`

---

## 1. Goal (what "done" means for P1)

Build a CLI, `taskflow`, that takes a JSON list of tasks and executes them concurrently through a bounded worker pool, with per-task timeouts, retry-with-backoff on transient failures, rate limiting, live progress, graceful Ctrl-C drain, and a JSON report.

**Done = all of:**
1. `go build ./...`, `go vet ./...`, `go test ./... -race` all green; `gofmt -l .` empty.
2. CLI runs end-to-end from `testdata/tasks.json` and writes a valid report.
3. Every test below exists and passes (≈16 tests).
4. `NOTES.md` updated with the final concept→file map, the design tradeoffs, and 3 exercises.
5. `README.md` in the project folder with run instructions you can copy-paste, **plus a demo section showing real terminal output** (progress lines, a retry, and the report summary) so the project reads as complete at a glance.
6. Committed on `p1-taskflow` and pushed. No PR opened without your say-so.

---

## 2. Design — the system on paper

### 2.1 Data flow

```
tasks.json ──▶ task.Parse ──▶ []task.Task
                                  │
                                  ▼
                        runner.Pool.Run(ctx, tasks)
                                  │
              ┌───────────────────┼───────────────────┐
              ▼                   ▼                   ▼
         task queue         rate limiter         results chan
         (buffered)         (ticker gate)        (buffered)
              │                   │                   │
              └────────┬──────────┘                   │
                       ▼                              │
              N worker goroutines                     │
              each: ctx timeout →                     │
                     execute → retry loop              │
                     (backoff+jitter)                  │
                       │                              │
                       └──────────▶ Result ───────────┘
                                        │
                                        ▼
                              stats.Aggregator ──▶ report.Write ──▶ report.json
```

### 2.2 Package layout (final)

```
projects/01-taskflow/
├── go.mod                       module github.com/chanchalvdev/go-lab/taskflow
├── README.md                    how to run + examples
├── NOTES.md                     concept→file map, tradeoffs, exercises
├── testdata/
│   ├── tasks.json               8 tasks: ok, flaky, failing, slow
│   └── tasks_invalid.json       used by parse tests
├── cmd/taskflow/
│   └── main.go                  flags, wiring, signal handling, exit codes
└── internal/
    ├── task/
    │   ├── task.go               Task, Result, Status types + validation
    │   ├── task_test.go
    │   ├── parse.go              JSON loading (strict decode)
    │   └── parse_test.go
    ├── runner/
    │   ├── pool.go               the worker pool
    │   ├── pool_test.go
    │   ├── retry.go              backoff + jitter + error classification
    │   ├── retry_test.go
    │   ├── clock.go              Clock interface: real + fake
    │   └── clock_test.go
    ├── stats/
    │   ├── stats.go              Aggregator (mutex impl)
    │   ├── stats_channel.go      same API, channel-ownership impl (teaching pair)
    │   └── stats_test.go
    └── report/
        ├── report.go             report struct + JSON writer
        └── report_test.go
```

### 2.3 Type signatures (the contract — you approve this before code)

**`internal/task/task.go`**
```go
type Status string

const (
    StatusSucceeded Status = "succeeded"
    StatusFailed    Status = "failed"
    StatusTimedOut  Status = "timed_out"
    StatusCanceled  Status = "canceled"
)

type Kind string

const (
    KindCompute Kind = "compute"
    KindSleep   Kind = "sleep"
    KindFetch   Kind = "fetch"
)

type Task struct {
    ID         string `json:"id"`
    Kind       Kind   `json:"kind"`
    DurationMS int    `json:"duration_ms"`
    MightFail   bool   `json:"might_fail"`
}

func (t Task) Validate() error

type Result struct {
    TaskID   string        `json:"task_id"`
    Status   Status        `json:"status"`
    Attempts int           `json:"attempts"`
    Duration time.Duration `json:"duration_ns"`
    Err      string        `json:"error,omitempty"`
}
```

**`internal/task/parse.go`**
```go
// Parse reads a JSON array of tasks from r.
// Unknown fields are rejected so typos in task files fail loudly.
func Parse(r io.Reader) ([]Task, error)
```

**`internal/runner/clock.go`**
```go
// Clock abstracts time so tests never sleep on the wall clock.
type Clock interface {
    Now() time.Time
    Sleep(ctx context.Context, d time.Duration) error
    NewTicker(d time.Duration) Ticker
}

type Ticker interface {
    C() <-chan time.Time
    Stop()
}
```
Real implementation uses `time`; fake implementation advances a virtual clock and lets a test fire ticks on demand.

**`internal/runner/retry.go`**
```go
// PermanentError marks a failure that must not be retried.
type PermanentError struct{ Err error }
func (e *PermanentError) Error() string
func (e *PermanentError) Unwrap() error

func IsPermanent(err error) bool

// Backoff computes the delay before attempt n (1-based).
// Exponential: base * 2^(n-1), capped at max, plus jitter in [0, jitterFactor).
func Backoff(base, max time.Duration, attempt int, jitterFactor float64, rand float64) time.Duration
```

**`internal/runner/pool.go`**
```go
type Options struct {
    Workers     int
    MaxAttempts int
    BaseBackoff time.Duration
    MaxBackoff  time.Duration
    TaskTimeout time.Duration
    RatePerSec  int           // 0 = unlimited
    Clock       Clock         // nil = real clock
    Rand        func() float64 // nil = math/rand/v2.Float64
}

type Pool struct { /* ... */ }

func New(opts Options) (*Pool, error)   // validates options

// Run starts the pool and returns a channel of Results.
// The channel is closed when every task has reached a terminal state.
// The returned cancel func stops intake and drains in-flight work.
func (p *Pool) Run(ctx context.Context, tasks []task.Task) (<-chan task.Result, context.CancelFunc, error)
```

**`internal/stats/stats.go`** (and `stats_channel.go`, same API)
```go
type Aggregator struct { /* ... */ }

func New() *Aggregator
func (a *Aggregator) Add(r task.Result)
func (a *Aggregator) Snapshot() Snapshot

type Snapshot struct {
    Total     int
    Succeeded int
    Failed    int
    TimedOut  int
    Canceled  int
    Retried   int     // sum of (attempts-1) over all results
    Wall      time.Duration
    Serial    time.Duration // sum of per-task durations
}
```

**`internal/report/report.go`**
```go
type Report struct {
    StartedAt time.Time      `json:"started_at"`
    FinishedAt time.Time     `json:"finished_at"`
    Summary   stats.Snapshot `json:"summary"`
    Results   []task.Result  `json:"results"`
}

func Write(w io.Writer, rep Report) error
```

### 2.4 Key design decisions (and what I rejected)

| Decision | Why | Rejected |
|---|---|---|
| Results channel is closed by the pool after the last result | Caller can `range` over it — no sentinel values | Returning a slice after waiting (loses streaming progress) |
| Worker count fixed at pool creation; tasks fed via one buffered queue channel | One queue = one backpressure point; bounded memory regardless of task count | Unbounded queue (memory blow-up), one goroutine per task (no bound) |
| Rate limiting inside the worker loop before each attempt | Simple, per-node, no extra goroutine | Token-bucket with a dedicated ticker goroutine (more moving parts) |
| Retry only wraps *execution* errors; permanent errors stop immediately | Prevents pointless retries on validation errors | Retry everything (wastes tokens/time, hides bugs) |
| `Clock` injected for `Now`/`Sleep`/`Ticker` | Deterministic tests, no wall-clock sleeps, no flakes | `time.Sleep` in production code (untestable) |
| Two stats implementations (mutex vs channel ownership) | Teaches both; the comparison lives in NOTES.md | One implementation only (misses the teaching goal) |
| `Duration` stored as `time.Duration` (ns) in JSON | Exact, no float rounding | Stringified durations (annoying to parse) |
| Errors never logged with task secrets; only task ID + error text | Keeps logs safe | Dumping full task payloads |

### 2.5 CLI surface (planned)

```
taskflow [flags] <tasks.json>

  -workers N          worker goroutines (default 4)
  -attempts N         max attempts per task (default 3)
  -timeout D          per-task timeout, e.g. 500ms (default 2s)
  -rate N             max task starts per second (default 0 = unlimited)
  -backoff D          base retry backoff (default 100ms)
  -report PATH        write JSON report here (default stdout)
  -progress           live progress to stderr (default true)
  -json               print report JSON to stdout

exit codes: 0 all good · 1 some tasks failed · 2 usage/config error
```

---

## 3. Develop — milestone order (each milestone compiles and is reviewed by you)

| # | Milestone | Files | Ends with |
|---|-----------|-------|-----------|
| M1 | Types & parsing | `task/task.go`, `task/parse.go` | `taskflow` loads `tasks.json` and prints the parsed list; parse tests green |
| M2 | Clock abstraction | `runner/clock.go` | real + fake clock, fake-clock unit test green |
| M3 | Core pool | `runner/pool.go` | N workers process tasks; worker-bound invariant test green |
| M4 | Timeout + cancellation | `runner/pool.go` | per-task timeout fires; mid-run cancel drains; cancellation tests green |
| M5 | Retry & backoff | `runner/retry.go` | flaky task succeeds on attempt 2; permanent error not retried; backoff table test green |
| M6 | Rate limiting | `runner/pool.go` | rate limit respected (fake clock proves it without sleeping) |
| M7 | Stats | `stats/stats.go`, `stats/stats_channel.go` | both implementations produce identical snapshots; equality test green |
| M8 | Report & CLI | `report/report.go`, `cmd/taskflow/main.go` | full CLI runs, writes report, handles Ctrl-C |
| M9 | Polish | `NOTES.md`, `README.md`, `testdata/` | `make verify` green, benchmark added, recap delivered |

**Rule for every milestone:** implement → `gofmt` → `go vet` → `go test ./... -race` → **stop and show you the diff + test output** → you say continue.

---

## 4. Test — what exists and what each test proves

| Test | Proves |
|---|---|
| `TestParseValid` | valid JSON → correct tasks, order preserved |
| `TestParseRejectsUnknownField` | typo'd field is an error, not silently ignored |
| `TestParseRejectsBadJSON` / `TestParseRejectsEmptyList` | malformed input fails with a useful message |
| `TestTaskValidate` | empty ID / bad kind / negative duration rejected |
| `TestFakeClockAdvances` | fake clock moves only when told; `Sleep` respects ctx |
| `TestPoolRespectsWorkerBound` | with 50 tasks and 4 workers, observed max in-flight ≤ 4 (counted atomically) |
| `TestPoolCompletesAllTasks` | every task yields exactly one result; channel closes |
| `TestPoolTaskTimeout` | a task exceeding the timeout reports `timed_out`, not `failed` |
| `TestPoolRetriesThenSucceeds` | flaky task: attempt 1 fails, attempt 2 succeeds; `Attempts == 2` |
| `TestPoolDoesNotRetryPermanent` | permanent error → exactly 1 attempt |
| `TestPoolCancellationDrains` | cancel mid-run: in-flight tasks finish, no new ones start, channel closes |
| `TestPoolRejectsAfterShutdown` | `Run` after shutdown returns an error instead of leaking goroutines |
| `TestPoolNoGoroutineLeak` | goroutine count returns to baseline after a run (sampled, tolerant of GC noise) |
| `TestStatsMutexMatchesChannel` | both implementations produce identical snapshots for the same results |
| `TestStatsCountsRetries` | `Retried` = Σ(attempts−1) |
| `TestReportWriteJSON` | report JSON has summary + results, `omitempty` honoured |
| `TestBackoffTable` | exponential growth, cap at max, jitter bounds (deterministic rand) |
| `BenchmarkPool` | throughput at 1/2/4/8 workers |

**No test may sleep on the wall clock** — all timing tests use the fake clock. This is a hard rule, and it is what makes `-race` runs fast and non-flaky.

---

## 5. Deploy — what "shipping" means for a learning project

1. **Build**: `go build -o bin/taskflow ./cmd/taskflow` (single static binary, no CGO, no deps).
2. **Run locally**:
   ```bash
   cd projects/01-taskflow
   go run ./cmd/taskflow -workers 4 -attempts 3 -timeout 500ms -report /tmp/report.json testdata/tasks.json
   ```
3. **Verify report**: `cat /tmp/report.json` → `summary.succeeded`, `summary.wall_ns`, `summary.serial_ns` present; `results` array length = task count.
4. **Docs**: project `README.md` with the exact commands above, sample output, and flag table.
5. **CI**: the lab CI already runs `go vet` + `go test -race` for every project module — P1 joins automatically.
6. **Commit**: milestone-by-mile commits on `p1-taskflow`, pushed. Then a final "feat: complete P1" commit. **No PR opened unless you ask.**
7. **Handoff**: I deliver the recap (concept→file map, tradeoffs, 3 exercises) and **stop** until you approve P2.

---

## 6. Decisions locked in by the maintainer (2026-12-13)

| # | Question | Decision |
|---|---|---|
| 1 | Task kinds | **`compute`, `sleep`, `fetch`** — kept |
| 2 | Default rate limit | **unlimited (0)** — rate limiting is opt-in |
| 3 | Report destination | **JSON to stdout** — pipe into `jq`; `-report PATH` writes a file |
| 4 | Progress output | **plain text lines** to stderr |
| 5 | `might_fail` behaviour | **fails on the first attempt only** — retry then succeeds, teaching the retry path |

---

## 7. Decision log (append here as we go)

| Date | Decision | Reason |
|---|---|---|
| 2026-12-13 | Plan created: 5 milestones for types/parsing, 9 for full delivery | Baseline for review |
| 2026-12-13 | No wall-clock sleeps in any test; fake clock everywhere | Deterministic, fast, non-flaky `-race` runs |
| 2026-12-13 | Two stats implementations (mutex + channel ownership) | Teaches both; comparison documented in NOTES.md |
| 2026-12-13 | Maintainer answered all 5 open questions: task kinds compute/sleep/fetch; rate limit unlimited by default; report JSON to stdout; plain-text progress lines; `might_fail` fails first attempt only | Locked before code — no re-deciding during M1–M9 |
| 2026-12-14 | Toolchain moved to Go 1.27.5 (the only version installed): `go.work`, all five `go.mod` files and CI (`1.27.x`) bumped together | CI must not compile with a different toolchain than the one used locally |
| 2026-12-14 | `task.Parse` also rejects **duplicate IDs** and **trailing data** (beyond the plan's text) | IDs key the report and progress lines, so duplicates make the report ambiguous; a second concatenated list would otherwise be silently dropped |
| 2026-12-14 | `Clock` gained **`WithTimeout`** (not in the plan's signature list) | The pool needs a timeout whose *cause* is `DeadlineExceeded`. Using `context.WithTimeout` directly would tie the pool to the real clock and make timeout tests sleep on the wall clock |
| 2026-12-14 | `Clock.Sleep` returns **`context.Cause(ctx)`**, not `ctx.Err()` | A cancel-cause context always reports `Err() == Canceled`, so `Err()` cannot tell a timeout from a cancellation. `Cause` can, on both the real and the fake clock |
| 2026-12-14 | `FakeClock.Sleep` rewinds virtual time to the deadline that fired mid-sleep | A real timer stops at its deadline. Without the rewind, a task that outlived its timeout would report the full requested duration instead of the time actually spent |
| 2026-12-14 | `FakeClock` fires **at most one tick per advance** | Erring toward a slower rate limiter: it can never exceed the configured rate. A rate limiter that fires too often would silently break the limit it is meant to enforce |
| 2026-12-14 | Repo-wide **size limits** added: AGENTS.md §4b + `loccheck.json` + `tools/loccheck`, wired into `make verify` and CI | A limit written only in prose rots within a milestone or two. The tool makes the rule mechanical, so the limit is enforced rather than remembered |
| 2026-12-14 | Limits set to **300 file / 80 function lines, 50 statements, 120 chars**: `revive`'s defaults for statements and `golangci-lint`'s `lll` default for width; 300 chosen because `revive` ships no file default and its 100-line example is too tight for a file carrying one responsibility plus its explanation | Numbers grounded in the Go tooling ecosystem rather than chosen by taste, so they can be read against any linter's output |
| 2026-12-14 | A **code line** is a line with at least one non-comment token; comments and blanks never count | This repo comments heavily on purpose. A limit that punished comments would push the comments out, the opposite of the teaching goal. Same counting rule as `revive`'s `file-length-limit`/`function-length` |
| 2026-12-14 | `tools/loccheck` is its **own module, outside `go.work`**, run with `GOWORK=off` | The README requires `go.work` to stay identical on every branch. Adding the tool to the workspace would break that invariant on every branch that does not carry it |
| 2026-12-14 | `loccheck` counts a function's statements **only at the top level of its body** | A deeply nested function is caught by the line count; this count watches how much a function does at one level. Counting nested bodies too would double-count the same work |
| 2026-12-14 | The graceful stop uses a **separate `stopSignal`**, not the run's context | A graceful stop must let the in-flight tasks finish. Cancelling the context would abort them. The signal says "start nothing new"; the context says "abort everything" |
| 2026-12-14 | A canceled run reports **every** task: the ones that ran, the ones still queued, and the ones the feeder never pushed | Otherwise the report would not add up. The unstarted ones are reported with `Attempts: 0` |
| 2026-12-14 | `sendResult` tries a **non-blocking send first**, then falls back to the blocking one | A plain `select` between "send" and "ctx.Done()" picks at random, so the same run could deliver different numbers of results depending on scheduling. The non-blocking first attempt makes delivery deterministic |
| 2026-12-14 | The run-scoped state (context, stop signal, queue, results, wait group) is grouped in a **`runState` struct** | The worker and feeder signatures had grown to six parameters and broke the 120-character line limit. Grouping them keeps the signatures short and makes it obvious they belong to one run |
| 2026-12-14 | Test helpers signal a task start through a **buffered channel with a bounded wait** | An unbuffered channel plus a non-blocking send loses the signal when the executor runs before the test reaches its receive. That is a lost wakeup: it hangs the test at random, and only under repetition. Found by running the suite 200 times |
| 2026-12-14 | Retry wraps **execution only**; a permanent error, a timeout and a cancellation all end the attempt chain | Retrying a permanent failure would fail the same way every time. Retrying a timeout or a cancellation would fight a stop that is already in progress |
| 2026-12-14 | The backoff schedule is `base * 2^(attempt-1)`, capped at `max`, plus jitter in `[0, 25%)` | Exponential growth spreads the retries out; the cap stops a long chain from waiting for hours. The jitter stops every task that failed at the same moment from retrying at the same moment and hammering the same struggling server |
| 2026-12-14 | The jitter is drawn from **`Options.Rand`**, not a package-level source | A test can make the jitter deterministic, which is what lets the backoff table test assert exact values |
| 2026-12-14 | The **task duration covers the backoff waits** as well as the attempts | It is the time the task actually took. Reporting only the attempt time would hide the cost of the retry policy |
| 2026-12-14 | The attempt status and message are read **before** the attempt context is canceled | Canceling the context replaces the cause with `Canceled`, which would hide the timeout that actually happened and turn a `timed_out` into a `canceled` |
| 2026-12-14 | `MaxAttempts` is enforced by the **loop condition only** | It was briefly enforced twice, in the loop and again in a `break` inside it. The duplicate made the limit invisible to mutation testing: breaking the loop condition still produced the right answer. One place, one limit |
| 2026-12-14 | The rate limiter **holds its lock across the wait** | Releasing the lock between reserving a slot and waiting for it let another worker take the slot that was just reserved. The rate limit is about pacing the admission, so serializing the admission is the point; the tasks still run concurrently |
| 2026-12-14 | The rate limiter **returns the slot it granted**, and the tests assert on the slots | Reading the clock after the fact to work out when a worker started is unreliable: the clock moves when another waiter's wait moves it. The slot is the decision the limiter made, so it is the thing worth checking |
| 2026-12-14 | The two stats implementations **share one counting function** (`addTo`) | Two copies of the counting rules would drift apart, and the equality test would then be comparing two different things. Sharing the function means the comparison is really about how the state is shared, not how it is counted |
| 2026-12-14 | `Retried` counts **nothing for a task with zero attempts** | A task that never ran consumed no retry. Counting `attempts-1` for it would report retries that never happened |
| 2026-12-14 | The CLI writes the **summary to stdout** and the **per-task progress to stderr** | stdout has to stay clean so it can be piped into jq. The per-task lines are the progress; they belong on stderr |
| 2026-12-14 | Exit codes: **0** all good, **1** some tasks failed, **2** usage error, **130** interrupted | A script has to be able to tell "you used it wrongly" from "it ran and some work failed". 130 is the conventional code for a process stopped by SIGINT |
| 2026-12-14 | `signal.NotifyContext` gives the pool a context that is canceled on Ctrl-C | The pool already knows how to stop gracefully: the context ends the run, the in-flight tasks finish, the report is still written. A signal handler that killed the process outright would lose the report |
| 2026-12-14 | The CLI is tested through `run(args, stdout, stderr)`, with the streams as parameters | The os.Stdout and os.Stderr globals cannot be captured, so the command could not be tested without capturing the process output. The streams as parameters make every path testable |
