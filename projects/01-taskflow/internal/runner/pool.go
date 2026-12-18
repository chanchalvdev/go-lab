// Package runner schedules tasks onto a bounded pool of workers.
//
// The package owns three concerns and keeps them separate:
//
//   - the pool (pool.go): how many tasks run at once and how results come
//     back;
//   - the executor (exec.go): what running one attempt of a task means;
//   - the clock (clock.go): the passage of time, so tests never wait on
//     the wall clock.
package runner

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"sort"
	"sync"
	"time"

	"github.com/chanchalvdev/go-lab/taskflow/internal/task"
)

// Executor runs one attempt of a task.
//
// attempt is 1-based: the first attempt is 1. Returning an error means the
// attempt failed. Whether that failure is worth retrying is decided by
// the pool, not by the executor.
type Executor func(ctx context.Context, t task.Task, attempt int) error

// Options configures a Pool.
//
// The zero value is not usable: Workers and MaxAttempts are both required.
type Options struct {
	// Workers is how many tasks may run at the same time.
	Workers int
	// MaxAttempts is how many times a task is attempted before it is
	// reported as failed.
	MaxAttempts int
	// BaseBackoff is the first delay between attempts.
	BaseBackoff time.Duration
	// MaxBackoff caps the delay between attempts. Zero means no cap.
	MaxBackoff time.Duration
	// TaskTimeout bounds a single attempt. Zero means no timeout.
	TaskTimeout time.Duration
	// RatePerSec limits how many attempts may start per second. Zero means
	// unlimited.
	RatePerSec int
	// Clock is the source of time. Nil means the real clock.
	Clock Clock
	// Rand supplies the jitter for the backoff. Nil means math/rand/v2.
	Rand func() float64
	// Exec runs one attempt of a task. Nil means the simulated executor,
	// which sleeps for the task's duration.
	Exec Executor
}

// validate reports whether the options make sense.
//
// Configuration errors are caught here rather than at run time, so a
// mistake is reported before any work starts.
func (o Options) validate() error {
	switch {
	case o.Workers <= 0:
		return fmt.Errorf("workers must be at least 1, got %d", o.Workers)
	case o.MaxAttempts <= 0:
		return fmt.Errorf("max attempts must be at least 1, got %d", o.MaxAttempts)
	case o.BaseBackoff < 0:
		return errors.New("base backoff must not be negative")
	case o.MaxBackoff < 0:
		return errors.New("max backoff must not be negative")
	case o.TaskTimeout < 0:
		return errors.New("task timeout must not be negative")
	case o.RatePerSec < 0:
		return fmt.Errorf("rate per second must not be negative, got %d", o.RatePerSec)
	case o.MaxBackoff > 0 && o.BaseBackoff > o.MaxBackoff:
		return fmt.Errorf("base backoff %v exceeds max backoff %v", o.BaseBackoff, o.MaxBackoff)
	}
	return nil
}

// Pool runs tasks on a fixed set of workers.
//
// The pool owns no per-task state: everything a task needs is in the task
// itself, and everything a run produces is in the result channel.
type Pool struct {
	opts  Options
	clock Clock
	exec  Executor
	// startedAt is the time the pool was created. It is the origin for
	// the slot offsets.
	startedAt time.Time
	// limiter paces the start of the attempts. It is nil when the rate is
	// unlimited, which is the case the limiter checks for itself.
	limiter *rateLimiter

	mu sync.Mutex
	// closed marks the pool as shut down. A shut-down pool starts no more
	// work.
	closed bool
	// activeCancel stops the run currently in flight, if any.
	activeCancel context.CancelFunc
	// slots records the offset of each attempt's slot from the start of
	// the run.
	// The slots are the proof that the rate limit held: they are spaced
	// by the limiter's interval, whatever the scheduling did. Reading
	// them back is more reliable than watching the clock, because the
	// clock may jump when a wait moves it.
	slots []time.Duration
}

// recordSlot notes the offset of the time an attempt was allowed to
// start.
//
// A zero offset means the run was unlimited, so there was no slot at all.
func (p *Pool) recordSlot(slot time.Time) {
	if slot.IsZero() {
		return
	}
	p.mu.Lock()
	p.slots = append(p.slots, slot.Sub(p.startedAt))
	p.mu.Unlock()
}

// Slots returns the offsets of the slots the attempts were given.
//
// The result is sorted, because the attempts start concurrently and the
// order in which they claimed a slot is not the order in which they
// started.
func (p *Pool) Slots() []time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()

	out := make([]time.Duration, len(p.slots))
	copy(out, p.slots)
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// New builds a Pool from the given options.
//
// It fails on options that cannot work, rather than failing later at run
// time. A nil Clock or Rand is filled in with the default; a nil Exec is
// filled in with the simulated executor.
func New(opts Options) (*Pool, error) {
	if err := opts.validate(); err != nil {
		return nil, fmt.Errorf("invalid options: %w", err)
	}
	if opts.Clock == nil {
		opts.Clock = RealClock()
	}
	if opts.Rand == nil {
		opts.Rand = rand.Float64
	}

	p := &Pool{opts: opts, clock: opts.Clock, startedAt: opts.Clock.Now()}
	p.limiter = newRateLimiter(opts.RatePerSec, opts.Clock)
	if opts.Exec != nil {
		p.exec = opts.Exec
	} else {
		p.exec = p.simulatedExec
	}
	return p, nil
}

// Run starts the pool on the given tasks.
//
// It returns a channel of results that is closed once every task has
// reached a terminal state, so the caller can simply range over it. The
// returned cancel function stops the run: no new task is started, and the
// tasks already in flight are allowed to finish.
//
// Run returns an error if the pool has been shut down, if the context is
// nil, or if there is no work to do.
func (p *Pool) Run(ctx context.Context, tasks []task.Task) (<-chan task.Result, context.CancelFunc, error) {
	if ctx == nil {
		return nil, nil, errors.New("context must not be nil")
	}
	if len(tasks) == 0 {
		return nil, nil, errors.New("no tasks to run")
	}

	// The run has its own context so that the pool can stop its workers
	// without touching the caller's context.
	runCtx, cancelRun := context.WithCancel(ctx)

	// The stop signal is separate from the context on purpose. A graceful
	// stop asks the workers to finish what they have and start nothing
	// new; it must not cancel the context, because that would abort the
	// tasks that are still running.
	stop := newStopSignal()

	if err := p.start(runCtx, cancelRun); err != nil {
		cancelRun()
		return nil, nil, err
	}

	// The queue is the single backpressure point of the whole pipeline. It
	// is buffered by one worker per slot, so a fast producer cannot grow
	// memory without bound: once the buffer is full the feeder waits.
	workers := p.opts.Workers
	if len(tasks) < workers {
		// Never start a worker that has no task to take.
		workers = len(tasks)
	}
	queue := make(chan task.Task, workers)

	// The results channel is buffered by one slot per worker for the same
	// reason: the consumer sets the pace, not the producer.
	results := make(chan task.Result, workers)

	// One wait group covers the workers and the feeder, because both of
	// them can send to the results channel. The channel may only be closed
	// once neither of them is running.
	var wg sync.WaitGroup
	wg.Add(workers + 1)

	r := &runState{
		ctx:     runCtx,
		stop:    stop,
		queue:   queue,
		results: results,
		wg:      &wg,
	}

	for i := 0; i < workers; i++ {
		go p.worker(r)
	}

	go p.feed(r, tasks)
	go p.closeResults(r, cancelRun)

	// The cancel function is the graceful stop. It stops the intake and
	// lets the in-flight work drain.
	cancel := func() { stop.stop() }

	return results, cancel, nil
}

// start registers the run with the pool and rejects a shut-down pool.
//
// The check happens before any goroutine is started, so a rejected run
// leaks nothing.
func (p *Pool) start(ctx context.Context, cancel context.CancelFunc) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return errors.New("pool is shut down")
	}
	p.activeCancel = cancel
	return nil
}

// feed pushes the tasks into the queue and then closes it.
//
// Closing the queue is what tells the workers there is no more work: they
// drain what is left and exit. The feeder stops as soon as the run is
// asked to stop, so a canceled run does not keep filling the queue.
//
// The tasks the feeder was holding when it stopped are reported as
// canceled. Without that they would vanish without a result and the
// report would not add up.
func (p *Pool) feed(r *runState, tasks []task.Task) {
	defer r.wg.Done()
	defer close(r.queue)

	for i, t := range tasks {
		if shouldStop(r.ctx, r.stop) {
			p.reportUnstarted(r.ctx, r.results, tasks[i:])
			return
		}
		select {
		case r.queue <- t:
		case <-r.ctx.Done():
			p.reportUnstarted(r.ctx, r.results, tasks[i:])
			return
		case <-r.stop.done():
			p.reportUnstarted(r.ctx, r.results, tasks[i:])
			return
		}
	}
}

// runState is the state that belongs to one run of the pool.
//
// It exists because the worker and feeder functions were growing a
// parameter list: every one of them needed the context, the stop signal,
// the queue, the results channel and the wait group. Grouping them keeps
// the signatures short and makes it obvious that they are all part of the
// same run.
type runState struct {
	// ctx is the run's context. It is canceled when the caller's context
	// is canceled or when the pool shuts down.
	ctx context.Context
	// stop is the graceful stop signal.
	stop *stopSignal
	// queue holds the tasks waiting to be run.
	queue chan task.Task
	// results carries the outcome of every task.
	results chan task.Result
	// wg tracks the workers and the feeder.
	wg *sync.WaitGroup
}

// worker takes tasks from the queue until the queue is closed.
//
// A worker stops taking on new tasks as soon as the run is asked to stop,
// but it always finishes the task it has already started. That is what
// makes the stop graceful.
func (p *Pool) worker(r *runState) {
	defer r.wg.Done()

	for t := range r.queue {
		res := p.runTask(r.ctx, t)
		p.sendResult(r.ctx, r.results, res)

		if shouldStop(r.ctx, r.stop) {
			return
		}
	}
}

// closeResults closes the results channel once every worker has finished.
//
// The channel is closed rather than sent a sentinel value, so the caller
// can range over it without checking for a magic result. The tasks left
// in the queue are reported as canceled first, so that every task the run
// was given is accounted for.
func (p *Pool) closeResults(r *runState, cancel context.CancelFunc) {
	r.wg.Wait()

	// The workers have all stopped and the feeder has closed the queue, so
	// it can be drained without blocking. The tasks left in it are the ones
	// that were queued but never started.
	p.reportPending(r.ctx, r.queue, r.results)

	close(r.results)

	p.mu.Lock()
	p.activeCancel = nil
	p.mu.Unlock()

	cancel()
}

// runTask executes one task, retrying it when the failure is worth
// retrying, and reports the outcome.
//
// The duration covers the whole execution: every attempt plus the backoff
// waits in between. That is the time the task actually took, not a sum
// of the attempts alone.
//
// A task that fails and is worth retrying goes around the loop again
// after a backoff. A permanent failure, a timeout and a cancellation all
// end the loop immediately: none of them would be improved by trying
// again.
func (p *Pool) runTask(ctx context.Context, t task.Task) task.Result {
	start := p.clock.Now()

	var (
		attempts int
		lastMsg  string
		status   task.Status
	)

	for attempt := 1; attempt <= p.opts.MaxAttempts; attempt++ {
		attempts = attempt

		// The rate limit applies to the start of every attempt, not just
		// the first one: a retry is another call to the target.
		slot, err := p.limiter.wait(ctx)
		if err != nil {
			status = task.StatusCanceled
			lastMsg = "canceled while waiting for the rate limit"
			break
		}
		p.recordSlot(slot)

		attemptCtx, cancel := p.attemptContext(ctx)
		err = p.exec(attemptCtx, t, attempt)

		// The status and the message are read before the attempt
		// context is canceled. Canceling it would replace the cause
		// with Canceled and hide the timeout that actually happened.
		status = statusFor(attemptCtx, err)
		lastMsg = attemptMessage(attemptCtx, err)

		cancel()

		if status == task.StatusSucceeded {
			break
		}
		if !shouldRetry(status, err) {
			break
		}

		// Wait before the next attempt. The wait is interruptible, so a
		// canceled run does not sit through the whole backoff.
		delay := p.backoffFor(attempt)
		if err := p.clock.Sleep(ctx, delay); err != nil {
			// The run was stopped while waiting. The task did not get
			// another attempt.
			status = task.StatusCanceled
			lastMsg = "canceled while waiting to retry"
			break
		}
	}

	res := task.Result{
		TaskID:   t.ID,
		Status:   status,
		Attempts: attempts,
		Duration: p.clock.Now().Sub(start),
	}
	if res.Status != task.StatusSucceeded {
		res.Err = lastMsg
	}
	return res
}

// Shutdown closes the pool for good.
//
// A run that is in flight is stopped, and any later call to Run is
// rejected instead of starting work that nobody asked for any more.
//
// Shutdown is a hard stop: it cancels the run's context, so the tasks
// that are still running are abandoned rather than drained. The graceful
// stop is the cancel function returned by Run.
func (p *Pool) Shutdown() {
	p.mu.Lock()
	p.closed = true
	cancel := p.activeCancel
	p.activeCancel = nil
	p.mu.Unlock()

	if cancel != nil {
		cancel()
	}
}
