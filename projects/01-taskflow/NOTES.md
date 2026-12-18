# P1 · taskflow — Concurrent Task-Pipeline CLI

**Branch:** `p1-taskflow` · **Level:** mid · **Status:** complete.

A CLI that runs a JSON list of tasks through a bounded, concurrent
pipeline: a fixed pool of workers, per-task timeouts, retry with
exponential backoff, an optional rate limit, live progress, a graceful
Ctrl-C and a JSON report.

The study artifact is this file. Read it before the code.

---

## 1. The data flow

```
tasks.json
    │
    ▼
task.Parse ──────────────► []task.Task
    │                        (strict: unknown fields rejected)
    ▼
runner.Pool.Run(ctx, tasks)
    │
    ├──► queue (buffered)  ◄── feeder goroutine
    │         │
    │         ▼
    │    N worker goroutines
    │         │
    │         ├── attempt 1 ──► executor
    │         │      on transient failure:
    │         │      sleep(backoff) ──► attempt 2 ──► ...
    │         │
    │         ├── rate limiter gate (before every attempt)
    │         └── per-attempt timeout context
    │
    ▼
results channel (buffered, closed when the last worker finishes)
    │
    ▼
stats.Aggregator ──► report.Report ──► stdout / -report file
```

Four goroutine kinds, and it is worth knowing each one:

| Goroutine | Lives for | Job |
|---|---|---|
| feeder | the run | pushes tasks into the queue, then closes it |
| worker × N | the run | takes tasks, runs them, sends the results |
| closer | the run | waits for the workers, closes the results channel |

The `closer` exists so that the results channel is closed by exactly one
goroutine, after every sender is done. That is what makes
`for res := range results` safe.

---

## 2. Concepts → where they live

| Concept | Where | Why it is interesting |
|---|---|---|
| worker pool, bounded by a channel | `runner/pool.go` | One queue is one backpressure point |
| buffered + directional channels | `runner/pool.go` | `chan<-` and `<-chan` make ownership visible |
| closing a channel to signal "done" | `runner/pool.go` | No sentinel values, no flags |
| `sync.WaitGroup` for "all senders are done" | `runner/pool.go` | The closer waits before it closes |
| `context` for cancellation | `runner/timeout.go` | One cancellation path for everything |
| `context.Cause` vs `ctx.Err()` | `runner/timeout.go` | See §3, this is the subtle one |
| graceful stop vs hard cancel | `runner/cancel.go` | Two different meanings, two mechanisms |
| injecting `Clock` | `runner/clock.go` | Deterministic tests, no wall-clock sleeps |
| fake time, virtual deadlines | `runner/clock.go` | A timeout you can prove without waiting |
| exponential backoff with jitter | `runner/retry.go` | Why jitter is not optional |
| permanent errors, `errors.Is`/`As` | `runner/retry.go` | Not every failure is worth retrying |
| a shared rate limiter | `runner/ratelimit.go` | The rate is a property of the pool |
| `sync.Mutex` vs channel ownership | `internal/stats/` | Two ways to share state, compared |
| `encoding/json`, strict decoding | `internal/task/parse.go` | `DisallowUnknownFields` |
| `signal.NotifyContext` | `cmd/taskflow/main.go` | Ctrl-C without losing the report |
| exit codes as an API | `cmd/taskflow/main.go` | 0 / 1 / 2 / 130, and why they differ |

---

## 3. The tradeoffs, and what was rejected

### 3.1 One buffered queue, not one goroutine per task

**Chosen:** a single buffered queue feeding N fixed workers.

**Rejected:** a goroutine per task. It is the obvious way to write this
and it is a trap: the number of goroutines grows with the number of
tasks, so a million-task file costs a million goroutines and a lot of
memory. The bounded pool costs a fixed amount no matter how big the
input is.

**Rejected:** an unbounded queue. It removes the backpressure and
replaces it with a memory blow-up.

**The buffer size:** one slot per worker. It has to be at least one, or
the feeder and the workers would take turns through a rendezvous; there
is no reason for it to be larger, because the queue is a hand-off point,
not a work store.

### 3.2 The results channel is closed, not terminated with a sentinel

**Chosen:** the closer goroutine closes the channel after the workers
finish.

**Rejected:** sending a zero-valued "end" result. Then every consumer
needs a check for the magic value, and forgetting the check is a silent
bug. `for res := range results` needs no check at all.

**Rejected:** returning a slice after waiting for everything. That loses
the streaming: the caller cannot show progress while the work is running.

### 3.3 A graceful stop is not a cancelled context

This is the single most important distinction in the project.

| | Mechanism | Meaning |
|---|---|---|
| Graceful stop | a `stopSignal` (a closed channel) | "start nothing new" |
| Hard cancel | the context | "abort everything" |

`Run` returns a cancel function that triggers the **graceful stop**: no
new task starts, the tasks already in flight are **allowed to finish**,
and every task still gets a result. That is what makes Ctrl-C safe — a
task that is 90% done gets to finish.

Using the context for this would abort exactly the work you wanted to
protect. So the two are kept apart.

**Rejected:** killing the process on Ctrl-C. Simple, but the report is
lost, and the whole point of a report is to describe what happened.

### 3.4 `context.Cause`, not `ctx.Err()`

This one bites everyone once.

A context created with `WithCancelCause` reports `ctx.Err() ==
context.Canceled` **always**, even when it was canceled with
`context.DeadlineExceeded` as its cause. The standard library has no way
to express "expired" as an `Err()` value.

So `ctx.Err()` **cannot** tell a timeout apart from a cancellation. If
you use it, every `timed_out` task is reported as `canceled`, forever,
and nothing fails loudly — the report is just wrong.

`context.Cause(ctx)` can. That is why the pool reads the cause.

### 3.5 Retry wraps execution only

**Chosen:** retry only when the attempt failed with an ordinary error.

Not retried: a **permanent** failure (`runner.Permanent`), a **timeout**,
a **cancellation**.

- A permanent failure would fail the same way every time. Retrying it
  wastes time and hides the real problem.
- A timeout is the answer, not a hiccup. The task did not finish in the
  time it was given; doing it again is usually the same story.
- A cancellation means the run is stopping. Retrying fights that.

**Rejected:** retry everything. It burns time on hopeless work and
makes the real failure invisible in the logs.

### 3.6 The backoff has jitter, and it is not optional

The delay is `base × 2^(attempt-1)`, capped, plus a jitter of up to 25%.

Without the jitter, every task that failed at the same moment retries at
the same moment, and the retry hits the same struggling server all at
once — the thundering herd that a backoff is supposed to prevent. The
jitter spreads the retries out.

The jitter is drawn from `Options.Rand`, not from a package-level source,
so a test can make it deterministic and assert **exact** delays. That is
what makes the backoff table test possible.

**Rejected:** a fixed delay. Every retry then lines up perfectly.
**Rejected:** a full jitter (random between 0 and the delay). It makes
the total wait unpredictable, which is hard to reason about and hard to
test.

### 3.7 The rate limit is shared by the whole pool

**Chosen:** one limiter, shared by every worker.

**Rejected:** a limiter per worker. Then the pool would start
`Workers × Rate` attempts per second, which is not what `RatePerSec`
says. The rate is a property of the pool, not of a worker.

The limiter holds its lock **across** the wait. That looks heavy-handed,
but it is what makes the spacing exact: the slot is reserved and the wait
for it happen as one step. Releasing the lock in between would let
another worker take the slot that was just reserved.

Serializing the admission is the point of a rate limiter. The *tasks*
still run concurrently; only the moment at which they may start is paced.

### 3.8 Two stats implementations, on purpose

`internal/stats` ships the same API twice:

- **`Aggregator`** guards its counters with a mutex.
- **`ChannelAggregator`** owns its state in one goroutine and receives
  the results on a channel.

They produce identical snapshots — the test suite proves it, including
under concurrency — and the comparison is the teaching point:

| | Mutex | Channel ownership |
|---|---|---|
| Shared state | protected by a lock | nobody else touches it |
| Many writers | yes, at once | yes, but one at a time |
| Read | take the lock | ask the owner and wait |
| Cost of a read | cheap | a round trip |
| Fails by | a forgotten unlock | a blocked owner |

A mutex protects state and lets many goroutines work at once. A channel
hands the work to one goroutine and needs no lock. Neither is faster in
general; they fail in different ways.

Both count with the same `addTo` function on purpose: two copies of the
counting rules would drift apart, and the equality test would then be
comparing two different things instead of two ways of sharing state.

### 3.9 The clock is a seam, and it was worth the trouble

Every wait in the runner goes through the `Clock` interface: the backoff
sleep, the rate-limit wait, the per-task timeout.

The alternative is `time.Sleep` in production code, which forces every
timing test to sleep on the wall clock. Such a test is slow **and**
flaky: on a loaded machine the sleep overshoots and the test passes for
the wrong reason.

With the fake clock, the whole suite runs in about a second and never
flakes. The trick that makes it work: the fake clock has a **timeline**,
not just a counter. Deadlines and tickers fire in chronological order,
so a timeout that expires in the middle of a long sleep is observed by
that sleep — and the sleep rewinds virtual time to the deadline, because
a real timer stops at its deadline.

---

## 4. Three bugs worth remembering

These were all found by the tests, and each one is a classic.

### 4.1 The lost wakeup

```go
firstStarted := make(chan struct{})          // unbuffered
// in the executor:
select {
case firstStarted <- struct{}{}:
default:                                      // never blocks
}
```

If the executor ran before the test reached its `<-firstStarted`, the
signal was **dropped** and the test waited forever. A single green run
hides it; it only showed up when the suite was run 200 times.

The fix: a **buffered** channel, so the signal waits for the reader
instead of vanishing. And a **bounded** wait, so a broken run fails with
a message instead of hanging the whole binary.

### 4.2 The double enforcement

```go
for attempt := 1; attempt <= p.opts.MaxAttempts; attempt++ {
    ...
    if attempt == p.opts.MaxAttempts {   // redundant!
        break
    }
}
```

The limit was enforced twice. The loop condition already stopped it, so
the extra `break` did nothing — but it made the limit **invisible to
mutation testing**: breaking the loop condition still produced the right
answer, so the mutation passed and the test looked fine.

One place, one limit.

### 4.3 The overflow to zero

```go
delay = time.Duration(math.MinInt64)   // "a very negative number"
for i := 0; i < shift; i++ {
    delay *= 2
}
```

Doubling `MinInt64` overflows to **zero**. Every delay after the first
attempt was 0, so the backoff did not back off at all.

The rule this taught: when you do arithmetic on a duration, check what
the overflow produces, not just that it does not panic. A wrap to zero
is the worst outcome, because it looks like a valid small number.

---

## 5. Exercises

Each one extends the code. None of them repeats what is already there.

### Exercise 1 — a token bucket, and a comparison

The rate limiter in `runner/ratelimit.go` is a *spacer*: it hands out
slots at fixed intervals. A **token bucket** is different: tokens
accumulate up to a burst limit, and each attempt spends one.

Write `internal/runner/tokenbucket.go` with the same `wait(ctx) error`
shape, and add a `-burst N` flag to the CLI.

Then answer, in a comment in the file: at what rate does the token
bucket start to behave differently from the spacer, and which one would
you want for hitting a rate-limited API?

*Hint: the bucket allows a burst of up to `burst` attempts at once; the
spacer never does.*

### Exercise 2 — the priority queue

Right now the queue is first-in, first-out. Give each task a
`priority` field and make the pool always run the highest priority
task that is ready.

The interesting part is not the ordering, it is the **data structure**.
A plain channel cannot do it. What does the pool need instead, and what
does that do to the "one queue is one backpressure point" argument from
§3.1?

*Hint: think about who closes the queue, and what happens to a task that
is still in the structure when the run is stopped.*

### Exercise 3 — make the fake clock support concurrent waiters

The fake clock today moves time forward when `Sleep` is called, and a
`Sleep` that runs while another `Sleep` is in flight can land on the
wrong virtual time. The rate limiter works around it by holding its lock
across the wait, and the tests assert on the *slots* rather than on
clock readings.

Fix the fake clock instead: several `Sleep` calls should be able to
overlap and still each see the correct virtual time.

The hard part is the rule for what "now" means when two goroutines sleep
at once. Whatever rule you pick, you will need to write down why it is
the right one — and add a test that fails with the old behaviour.

*Hint: the rate limiter's `Slots()` method exists because of this
problem. A proper fix should make that workaround unnecessary.*

---

## 6. Where to look when something breaks

| Symptom | Look at |
|---|---|
| A task is reported as `canceled` but should be `timed_out` | `runner/timeout.go`, `statusFor` |
| The rate is not respected | `runner/ratelimit.go`, the lock across the wait |
| The report does not add up | `runner/cancel.go`, `reportUnstarted` and `reportPending` |
| A test hangs only sometimes | the lost wakeup in §4.1 |
| The suite is slow | a test is sleeping on the wall clock instead of the fake one |
