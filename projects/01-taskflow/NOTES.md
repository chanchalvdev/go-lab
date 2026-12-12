# P1 · taskflow — Concurrent Task-Pipeline CLI

**Branch:** `p1-taskflow` · **Level:** mid · **Status:** design brief.
The detailed step-by-step build plan (design → develop → test → deploy) is reviewed with you *before* any code is written.

## What it does

`taskflow` reads a JSON task list and runs it through a bounded, concurrent pipeline:

```json
[
  {"id": "t1", "kind": "sleep",   "duration_ms": 200},
  {"id": "t2", "kind": "compute", "duration_ms": 50, "might_fail": true}
]
```

- Worker pool of N goroutines; per-task timeout via `context`
- Retry with exponential backoff + jitter — only for *transient* errors
- Rate limiting so the pool doesn't hammer targets
- Live progress to stderr; JSON report + summary (succeeded/failed/retried, wall vs serial time) to stdout
- SIGINT/SIGTERM: stop intake, drain in-flight work, bounded wait, exit cleanly

## Concepts taught (concept → file map)

| Concept | Where it lives |
|---|---|
| goroutines + `sync.WaitGroup` | `internal/runner/pool.go` |
| buffered + directional channels (`chan<-`, `<-chan`) | pool / report |
| `select` + `default` backpressure | pool |
| `context.WithTimeout`, `context.Cause` | per-task runner |
| `sync.Mutex` vs channel-ownership (both, compared) | `internal/stats` |
| `atomic.Int64` | progress counter |
| `signal.NotifyContext` graceful drain | `cmd/taskflow/main.go` |
| `%w` wrapping, `errors.Is/As`, transient vs permanent | `internal/runner/retry.go` |
| deterministic tests (injected clock) | `internal/runner/clock.go` |

## Planned layout

```
cmd/taskflow/main.go       CLI wiring, flags, signals
internal/task/task.go      Task / Result types + validation
internal/task/parse.go     JSON loading
internal/runner/pool.go    worker pool
internal/runner/retry.go   backoff + jitter + classification
internal/runner/clock.go   Clock interface (real + fake)
internal/stats/stats.go    counters: mutex impl AND channel impl
internal/report/report.go  JSON report writer
```

## Public interfaces (planned)

```go
type Task struct {
    ID         string
    Kind       string // "compute" | "sleep" | "fetch"
    DurationMS int
    MightFail  bool
}

type Result struct {
    TaskID   string
    Status   Status // succeeded | failed | timedout | canceled
    Attempts int
    Duration time.Duration
    Err      string
}

type Runner interface {
    Run(ctx context.Context, tasks []task.Task) (<-chan Result, error)
}
```

Pool options: `Workers`, `MaxAttempts`, `BaseBackoff`, `TaskTimeout`, `RatePerSec`, `Clock`.

## Milestones

1. Types + JSON parsing + validation
2. Worker pool (worker bound, timeout, cancellation)
3. Retry, rate limiting, stats (two implementations)
4. CLI + progress + report + graceful drain
5. `-race` green, benchmark, README run instructions

## Test plan

- Pool invariant: in-flight never exceeds workers (proven with blocking tasks)
- Timeout fires; retried-then-succeeds; permanent error not retried
- Cancellation mid-run drains; work submitted after shutdown rejected
- Fake clock → zero wall-clock sleeps; goroutine count returns to baseline
- `BenchmarkPool`

## Definition of done

`make verify` green · CLI runnable per README · NOTES.md exercises · recap + your review before P2.
