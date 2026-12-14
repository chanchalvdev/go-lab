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

	mu sync.Mutex
	// closed marks the pool as shut down. A shut-down pool starts no more
	// work.
	closed bool
	// activeCancel stops the run currently in flight, if any.
	activeCancel context.CancelFunc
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

	p := &Pool{opts: opts, clock: opts.Clock}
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

	runCtx, cancel := context.WithCancel(ctx)
	if err := p.start(runCtx, cancel); err != nil {
		cancel()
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

	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go p.worker(runCtx, queue, results, &wg)
	}

	go p.feed(runCtx, queue, tasks)
	go p.closeResults(&wg, results, cancel)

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
// drain what is left and exit.
func (p *Pool) feed(ctx context.Context, queue chan<- task.Task, tasks []task.Task) {
	defer close(queue)

	for _, t := range tasks {
		select {
		case queue <- t:
		case <-ctx.Done():
			return
		}
	}
}

// worker takes tasks from the queue until the queue is closed.
func (p *Pool) worker(ctx context.Context, queue <-chan task.Task, results chan<- task.Result, wg *sync.WaitGroup) {
	defer wg.Done()

	for t := range queue {
		res := p.runTask(ctx, t)

		// The send carries the context so that a consumer which stops
		// reading cannot pin this worker forever.
		select {
		case results <- res:
		case <-ctx.Done():
			return
		}
	}
}

// closeResults closes the results channel once every worker has finished.
//
// The channel is closed rather than sent a sentinel value, so the caller
// can range over it without checking for a magic result.
func (p *Pool) closeResults(wg *sync.WaitGroup, results chan task.Result, cancel context.CancelFunc) {
	wg.Wait()
	close(results)

	p.mu.Lock()
	p.activeCancel = nil
	p.mu.Unlock()

	cancel()
}

// runTask executes one task and reports the outcome.
//
// The duration covers the whole execution, so it is the time the task
// actually took rather than a sum of parts.
func (p *Pool) runTask(ctx context.Context, t task.Task) task.Result {
	start := p.clock.Now()
	err := p.exec(ctx, t, 1)
	duration := p.clock.Now().Sub(start)

	res := task.Result{
		TaskID:   t.ID,
		Status:   classify(err),
		Attempts: 1,
		Duration: duration,
	}
	if err != nil {
		res.Err = err.Error()
	}
	return res
}

// classify turns the outcome of an attempt into a task status.
//
// It is a function of its own so that the later milestones can extend it
// in one place: a timeout and a cancellation have to be told apart from
// an ordinary failure.
func classify(err error) task.Status {
	if err != nil {
		return task.StatusFailed
	}
	return task.StatusSucceeded
}

// Shutdown closes the pool for good.
//
// A run that is in flight is stopped, and any later call to Run is
// rejected instead of starting work that nobody asked for any more.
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
