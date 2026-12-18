# taskflow — API reference

The public API of `github.com/chanchalvdev/go-lab/taskflow`.

Everything here is reachable from outside the module except the `internal`
packages, which Go keeps private to `github.com/chanchalvdev/go-lab/taskflow`.
The CLI is the only supported entry point today; the packages are
documented because the project is a teaching artifact and the API is part
of the lesson.

**Package layout**

| Package | Import path | What it owns |
|---|---|---|
| `task` | `.../internal/task` | what a task is, and how to read one |
| `runner` | `.../internal/runner` | how tasks are scheduled |
| `stats` | `.../internal/stats` | aggregating results into a summary |
| `report` | `.../internal/report` | writing the output |

---

## `task`

### Types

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
    MightFail  bool   `json:"might_fail"`
}

type Result struct {
    TaskID   string        `json:"task_id"`
    Status   Status        `json:"status"`
    Attempts int           `json:"attempts"`
    Duration time.Duration `json:"duration_ns"`
    Err      string        `json:"error,omitempty"`
}
```

**Status values**

| Status | Meaning | Retried? |
|---|---|---|
| `succeeded` | the task finished | — |
| `failed` | the task gave up after its attempts | yes, unless the error is permanent |
| `timed_out` | the task outlived its timeout | no |
| `canceled` | the task never started, or the run was stopped | no |

**`Duration` is nanoseconds.** The field is named `duration_ns` in JSON
because the encoder writes a bare integer. `time.Duration` is an int64
of nanoseconds, so the JSON is exact — no float rounding.

### Functions

```go
func Parse(r io.Reader) ([]Task, error)
func (t Task) Validate() error
```

`Parse` reads a JSON array of tasks. It **rejects**:

| Rejected | Why |
|---|---|
| unknown fields | a typo like `duration_millis` would otherwise turn a 500ms task into a 0ms one, silently |
| an empty list | there is nothing to run |
| an invalid task | one bad task rejects the whole file: running half a configuration hides the mistake |
| a duplicate ID | IDs key the report and the progress lines |
| trailing data | a second concatenated list would be silently dropped |

`Validate` rejects an empty ID, an unknown kind and a negative duration.

---

## `runner`

### The `Clock` seam

```go
type Clock interface {
    Now() time.Time
    Sleep(ctx context.Context, d time.Duration) error
    NewTicker(d time.Duration) Ticker
    WithTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc)
}

type Ticker interface {
    C() <-chan time.Time
    Stop()
}

func RealClock() Clock
func NewFakeClock() *FakeClock
```

**`Sleep` returns `context.Cause(ctx)`, not `ctx.Err()`.** This matters:

- a context created with `WithCancelCause` reports `Err() == Canceled`
  **always**, even when it was canceled with `DeadlineExceeded`;
- so `Err()` cannot tell a timeout from a cancellation;
- `Cause()` can, and the pool uses it to report `timed_out` correctly.

**`WithTimeout` is on the interface** so a timeout can be created on
whichever clock the pool was given. Using `context.WithTimeout` directly
would tie the pool to the real clock and make every timeout test sleep.

#### `FakeClock`

```go
func (c *FakeClock) Now() time.Time
func (c *FakeClock) Elapsed() time.Duration
func (c *FakeClock) Advance(d time.Duration)
func (c *FakeClock) Tick()
func (c *FakeClock) Sleep(ctx context.Context, d time.Duration) error
func (c *FakeClock) Slept() []time.Duration
```

Virtual time moves only when the test says so:

- `Advance` moves it forward, firing every deadline and ticker in the
  span in chronological order;
- `Sleep` moves it forward itself, so a wait costs no real time.

`Slept()` returns the duration of every sleep, so a test can assert a
backoff was the right length without reaching into the implementation.

**One rule worth knowing:** a `Sleep` that is interrupted by a deadline
**rewinds** virtual time to that deadline. A real timer stops at its
deadline, so the duration a task reports must be the time it actually
spent, not the length it asked for.

### Options

```go
type Options struct {
    Workers     int
    MaxAttempts int
    BaseBackoff time.Duration
    MaxBackoff  time.Duration
    TaskTimeout time.Duration
    RatePerSec  int
    Clock       Clock
    Rand        func() float64
    Exec        Executor
}

type Executor func(ctx context.Context, t task.Task, attempt int) error

func New(opts Options) (*Pool, error)
```

| Field | Meaning | Default when zero |
|---|---|---|
| `Workers` | how many tasks run at once | **required**, must be ≥ 1 |
| `MaxAttempts` | attempts per task before it is failed | **required**, must be ≥ 1 |
| `BaseBackoff` | the first delay between attempts | no wait |
| `MaxBackoff` | cap on the delay | no cap |
| `TaskTimeout` | bound on a single attempt | no timeout |
| `RatePerSec` | task starts per second | unlimited |
| `Clock` | the source of time | the real clock |
| `Rand` | the jitter source | `math/rand/v2.Float64` |
| `Exec` | what running a task means | the simulated executor |

`New` **validates** the options and returns an error rather than
failing later at run time. A nil `Clock`, `Rand` or `Exec` is filled in
with the default.

### Running

```go
func (p *Pool) Run(ctx context.Context, tasks []task.Task) (<-chan task.Result, context.CancelFunc, error)
func (p *Pool) Shutdown()
func (p *Pool) Slots() []time.Duration
```

`Run` returns:

1. a channel of results, **closed** once every task has reached a
   terminal state — so `for res := range results` needs no sentinel
   check;
2. a cancel function that triggers the **graceful stop**;
3. an error if the pool is shut down, the context is nil, or there is
   no work.

**The graceful stop is not a context cancellation.** The cancel function
stops the intake and lets the in-flight tasks **finish**. Cancelling the
context is a hard stop that abandons them. The two are separate
mechanisms on purpose.

Every task gets a result, even when the run is stopped: the tasks that
ran have their outcome, and the ones that never started are reported as
`canceled` with `Attempts: 0`.

`Shutdown` closes the pool for good. Later calls to `Run` are rejected
instead of starting work nobody asked for. It is a **hard** stop: it
cancels the run's context.

`Slots()` returns the offsets of the rate-limiter slots the attempts
were given. It is the proof that the rate held, and it is more reliable
than reading the clock afterwards, because the clock moves when a wait
moves it.

### Retries

```go
type PermanentError struct{ Err error }
func (e *PermanentError) Error() string
func (e *PermanentError) Unwrap() error

func Permanent(err error) error
func IsPermanent(err error) bool

func Backoff(base, max time.Duration, attempt int, jitterFactor float64, rand float64) time.Duration

const BackoffJitter = 0.25
```

`Permanent` marks a failure that must not be retried. The error is
wrapped rather than returned, so `errors.Is` and `errors.As` keep
working through it.

`Backoff` computes the delay before `attempt` (1-based):

```
delay = min(base * 2^(attempt-1), max) + jitter
jitter ∈ [0, jitterFactor * delay)
```

`rand` is passed in rather than drawn from a package-level source, so a
test can make the jitter deterministic and assert exact delays.

---

## `stats`

```go
type Snapshot struct {
    Total     int           `json:"total"`
    Succeeded int           `json:"succeeded"`
    Failed    int           `json:"failed"`
    TimedOut  int           `json:"timed_out"`
    Canceled  int           `json:"canceled"`
    Retried   int           `json:"retried"`
    Wall      time.Duration `json:"wall_ns"`
    Serial    time.Duration `json:"serial_ns"`
}

func New() *Aggregator
func (a *Aggregator) Add(r task.Result)
func (a *Aggregator) Snapshot() Snapshot
func (a *Aggregator) SetWall(d time.Duration)

func NewChannel() *ChannelAggregator
func (c *ChannelAggregator) Add(r task.Result)
func (c *ChannelAggregator) Snapshot() Snapshot
func (c *ChannelAggregator) SetWall(d time.Duration)
func (c *ChannelAggregator) Close()
```

**`Retried`** is the sum of `attempts-1` over every result. A task that
never ran has no attempt and consumed no retry, so it contributes
nothing.

**`Wall` vs `Serial`.** `Serial` is the sum of the task durations: what
the run would have cost with a single worker. `Wall` is the real elapsed
time. The ratio is what the concurrency bought.

**Two implementations, one API.** `Aggregator` uses a mutex;
`ChannelAggregator` owns its state in one goroutine and has no lock at
all. They produce identical snapshots — the test suite proves it,
including under concurrency.

`ChannelAggregator` must be closed; `Close` is idempotent.

---

## `report`

```go
type Report struct {
    StartedAt  time.Time      `json:"started_at"`
    FinishedAt time.Time      `json:"finished_at"`
    Summary    stats.Snapshot `json:"summary"`
    Results    []task.Result  `json:"results"`
}

func Write(w io.Writer, rep Report) error
func Summary(rep Report) string
```

`Write` writes indented JSON. `Summary` returns the one-line human
summary that goes to stderr.

---

## The CLI

```
taskflow [flags] <tasks.json>
```

| Flag | Default | Meaning |
|---|---|---|
| `-workers N` | `4` | worker goroutines |
| `-attempts N` | `3` | max attempts per task |
| `-timeout D` | `2s` | per-task timeout |
| `-rate N` | `0` | max task starts per second (0 = unlimited) |
| `-backoff D` | `100ms` | base retry backoff |
| `-max-backoff D` | `2s` | cap on the retry backoff |
| `-report PATH` | — | write the JSON report here instead of stdout |
| `-progress` | `true` | live progress on stderr |
| `-json` | `false` | print the JSON report on stdout |

**Streams.** The summary goes to **stdout**; the per-task progress goes
to **stderr**. Stdout stays clean so it can be piped into `jq`.

**Exit codes.**

| Code | Meaning |
|---|---|
| `0` | every task succeeded |
| `1` | the run worked, but some tasks did not succeed |
| `2` | taskflow was used wrongly: bad flags, missing file, bad JSON |
| `130` | the run was interrupted with Ctrl-C |

**Ctrl-C.** `signal.NotifyContext` gives the pool a context that is
canceled on the interrupt. The pool drains: the in-flight tasks finish,
every task is accounted for, the report is still written, and the exit
code is 130.

---

## Quick reference: the whole flow

```go
tasks, err := task.Parse(file)
if err != nil {
    return err
}

pool, err := runner.New(runner.Options{
    Workers:     4,
    MaxAttempts: 3,
    TaskTimeout: 2 * time.Second,
})
if err != nil {
    return err
}

results, cancel, err := pool.Run(ctx, tasks)
if err != nil {
    return err
}

agg := stats.New()
var all []task.Result
for res := range results {
    agg.Add(res)
    all = append(all, res)
}
agg.SetWall(time.Since(start))

return report.Write(os.Stdout, report.Report{
    StartedAt:  start,
    FinishedAt: time.Now(),
    Summary:    agg.Snapshot(),
    Results:    all,
})
```
