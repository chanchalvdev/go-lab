# taskflow

A CLI that runs a JSON list of tasks through a bounded, concurrent
pipeline, with per-task timeouts, retry with exponential backoff, an
optional rate limit, live progress, a graceful Ctrl-C and a JSON report.

Part of the [go-lab](../../README.md) curriculum: P1, the concurrency
project.

---

## Quick start

```bash
cd projects/01-taskflow

# Run the bundled task list
go run ./cmd/taskflow testdata/tasks.json

# Write the report to a file instead of stdout
go run ./cmd/taskflow -report /tmp/report.json testdata/tasks.json

# Machine-readable output, piped into jq
go run ./cmd/taskflow -json testdata/tasks.json | jq '.summary'
```

---

## Demo

Real terminal output, copied from a run of the bundled task file. The
progress lines go to **stderr** and the summary to **stdout**, so stdout
stays clean for piping.

```console
$ go run ./cmd/taskflow testdata/tasks.json
quick-compute      succeeded  attempts=1 41.115459ms
another-compute    succeeded  attempts=1 120.676708ms
flaky-fetch        succeeded  attempts=2 196.419917ms
instant-compute    succeeded  attempts=1 5.682834ms
third-fetch        succeeded  attempts=2 152.151041ms
another-sleep      succeeded  attempts=1 251.087167ms
slow-sleep         succeeded  attempts=1 601.089583ms
long-fetch         succeeded  attempts=1 901.07125ms
8 tasks: 8 succeeded, 0 failed, 0 timed out, 0 canceled, 2 retries | wall 1.10332325s, serial 2.269293959s
```

Read that output carefully:

- **`flaky-fetch` and `third-fetch` took two attempts.** They are marked
  `might_fail` in `testdata/tasks.json`, so they fail once and succeed on
  the retry. That is the retry path, visible in the output.
- **`wall` is about half of `serial`.** `serial` is the sum of every
  task's duration — what the run would have cost with a single worker.
  `wall` is the real elapsed time. The gap is the speedup the pool
  bought: 2.27s of work done in 1.10s.
- **The eight tasks did not finish in the order they were listed.** They
  run concurrently, so a fast task finishes before a slow one that
  started earlier.

### The rate limit, visible

Same tasks, but only two workers and a limit of four starts per second:

```console
$ go run ./cmd/taskflow -workers 2 -rate 4 testdata/tasks.json
...
third-fetch        succeeded  attempts=2 949.965916ms
long-fetch         succeeded  attempts=1 1.395348792s
8 tasks: 8 succeeded, 0 failed, 0 timed out, 0 canceled, 2 retries | wall 3.152164458s, serial 5.184036418s
```

The wall time went from 1.10s to 3.15s: eight tasks at four per second
cannot finish in less than two seconds, and the retries count against
the limit too.

### The report

```console
$ go run ./cmd/taskflow -json testdata/tasks.json | jq '.summary'
{
  "total": 8,
  "succeeded": 8,
  "failed": 0,
  "timed_out": 0,
  "canceled": 0,
  "retried": 2,
  "wall_ns": 1098985333,
  "serial_ns": 2258414458
}
```

### Ctrl-C

Press Ctrl-C during a run and the in-flight tasks finish, the report is
still written, and the exit code is 130:

```console
$ go run ./cmd/taskflow /tmp/slow.json
s1                 canceled   attempts=1 506.155458ms
s3                 canceled   attempts=1 506.2345ms
s2                 canceled   attempts=1 506.29975ms
$ echo $?
130
```

---

## Flags

| Flag | Default | Meaning |
|---|---|---|
| `-workers N` | `4` | Worker goroutines. The most tasks that run at once. |
| `-attempts N` | `3` | Max attempts per task. `1` switches the retry off. |
| `-timeout D` | `2s` | Per-task timeout, e.g. `500ms`. `0` means no timeout. |
| `-rate N` | `0` | Max task starts per second. `0` means unlimited. |
| `-backoff D` | `100ms` | Base retry backoff. Doubles with every attempt. |
| `-max-backoff D` | `2s` | Cap on the retry backoff. |
| `-report PATH` | — | Write the JSON report to this file instead of stdout. |
| `-progress` | `true` | Live progress on stderr. `-progress=false` to silence it. |
| `-json` | `false` | Print the JSON report on stdout. |

### Exit codes

| Code | Meaning |
|---|---|
| `0` | Every task succeeded. |
| `1` | The run worked, but some tasks did not succeed. |
| `2` | taskflow was used wrongly: bad flags, missing file, bad JSON. |
| `130` | The run was interrupted with Ctrl-C. |

---

## The task file

A JSON array of task objects:

```json
[
  {"id": "t1", "kind": "sleep",   "duration_ms": 200},
  {"id": "t2", "kind": "compute", "duration_ms": 50, "might_fail": true}
]
```

| Field | Type | Meaning |
|---|---|---|
| `id` | string | Identifies the task in the progress output and the report. Must be unique. |
| `kind` | string | `compute`, `sleep` or `fetch`. |
| `duration_ms` | int | How long the task takes, in milliseconds. |
| `might_fail` | bool | The task fails on its first attempt and succeeds on the retry. |

Unknown fields are **rejected**, not ignored: a misspelled
`duration_millis` would otherwise turn a 500ms task into a 0ms one and
fail silently.

---

## Layout

```
projects/01-taskflow/
├── go.mod
├── README.md                    this file
├── NOTES.md                     concept → file map, tradeoffs, exercises
├── testdata/
│   ├── tasks.json               8 tasks: quick, slow and flaky
│   └── tasks_invalid.json       a typo'd field, for the failure path
├── cmd/taskflow/
│   ├── main.go                  flags, wiring, signals, exit codes
│   └── main_test.go
└── internal/
    ├── task/                    what a task is
    │   ├── task.go              Task, Result, Status, Kind, validation
    │   ├── parse.go             strict JSON loading
    │   └── *_test.go
    ├── runner/                  how tasks are scheduled
    │   ├── pool.go              the worker pool
    │   ├── clock.go             the Clock seam: real + fake
    │   ├── retry.go             backoff, jitter, permanent errors
    │   ├── ratelimit.go         pacing the start of attempts
    │   ├── timeout.go           per-task timeouts and cancellation
    │   ├── cancel.go            the graceful stop
    │   ├── exec.go              the default executor
    │   └── *_test.go
    ├── stats/                   aggregating the results
    │   ├── stats.go             Aggregator (mutex)
    │   ├── stats_channel.go     ChannelAggregator (channel ownership)
    │   └── stats_test.go
    └── report/                  writing the output
        ├── report.go            the JSON report
        └── report_test.go
```

---

## Testing

```bash
cd projects/01-taskflow

go test ./... -race        # the full suite
go test ./... -race -v     # with the test names
go test ./... -bench=. -benchmem -run='^$'
```

**No test sleeps on the wall clock.** Every timing test uses the
injected fake clock, so the suite finishes in about a second and never
flakes. The only real-clock tests are the three that check the real
clock itself, and they use durations that are long enough to be
unambiguous and short enough to keep the suite fast.

The suite has been run 300 consecutive times under `-race` to shake out
the lost wakeups that a single green run hides.

### Benchmarks

```console
$ go test ./internal/runner/ -bench=. -benchmem -run='^$' -benchtime=20x
BenchmarkPool/workers=1-10       20    493865 ns/op    97767 B/op    2020 allocs/op
BenchmarkPool/workers=2-10       20    517598 ns/op    97842 B/op    2021 allocs/op
BenchmarkPool/workers=4-10       20    605210 ns/op    98049 B/op    2023 allocs/op
BenchmarkPool/workers=8-10       20    763915 ns/op    99852 B/op    2032 allocs/op
BenchmarkPoolWithRetries-10      20    844292 ns/op   243815 B/op    6024 allocs/op
```

Read those numbers like this: the tasks do no work at all, so the time
is the pool's own overhead. **More workers make it slower**, because the
tasks are already free and the extra workers only add scheduling and
contention. The pool's value shows up when the tasks take real time —
compare the demo above, where eight tasks took 2.27s of work and 1.10s
of wall time.

The retry benchmark costs roughly twice the allocations, because every
task runs twice and each attempt is a fresh context.

---

## Where to go next

`NOTES.md` has the concept → file map, the design tradeoffs with the
alternatives that were rejected, and three exercises that extend the
code rather than repeat it.
