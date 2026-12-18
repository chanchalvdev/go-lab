package runner

import (
	"context"
	"sync"

	"github.com/chanchalvdev/go-lab/taskflow/internal/task"
)

// stopSignal asks a run to stop taking on new work.
//
// It is closed rather than sent on, because the signal is broadcast: every
// worker has to see it, and a send would only wake one of them.
//
// The signal means "stop starting tasks", not "abort what is running".
// A graceful stop lets the tasks already in flight finish, which is what
// makes Ctrl-C safe: work that is nearly done still gets to finish.
type stopSignal struct {
	once sync.Once
	ch   chan struct{}
}

// newStopSignal returns a stop signal that has not been triggered.
func newStopSignal() *stopSignal {
	return &stopSignal{ch: make(chan struct{})}
}

// stop triggers the signal. It is safe to call more than once.
func (s *stopSignal) stop() {
	s.once.Do(func() { close(s.ch) })
}

// stopped reports whether the signal has been triggered.
func (s *stopSignal) stopped() bool {
	select {
	case <-s.ch:
		return true
	default:
		return false
	}
}

// done returns a channel that is closed when the signal is triggered.
func (s *stopSignal) done() <-chan struct{} {
	return s.ch
}

// shouldStop reports whether a worker must not start another task.
//
// Two different things stop the work: a graceful stop, which the caller
// asks for, and the cancellation of the caller's context, which means the
// caller is gone. Both mean the same thing to the worker: do not start
// anything new.
func shouldStop(ctx context.Context, stop *stopSignal) bool {
	if stop.stopped() {
		return true
	}
	return ctx.Err() != nil
}

// sendResult delivers a result, giving up if the caller's context is
// done.
//
// A hard cancellation means the consumer is gone, so blocking on the send
// would pin a worker forever. A graceful stop does not interrupt the
// send: the results still have to be delivered so that every task is
// accounted for.
//
// The send is tried without blocking first. That makes delivery
// deterministic: when the consumer is still reading and the channel has
// room, the result is delivered even if the context is already done. A
// plain select between the two would pick at random, and the same run
// would deliver different numbers of results depending on scheduling.
func (p *Pool) sendResult(ctx context.Context, results chan<- task.Result, res task.Result) {
	select {
	case results <- res:
		return
	default:
	}

	select {
	case results <- res:
	case <-ctx.Done():
	}
}

// reportPending reports every task still sitting in the queue.
//
// It runs after all the workers have finished, so the queue is closed and
// every task in it is one that never started. Reporting them means a
// canceled run accounts for every task it was given instead of silently
// dropping the ones that never got going.
func (p *Pool) reportPending(ctx context.Context, queue <-chan task.Task, results chan<- task.Result) {
	for t := range queue {
		p.sendResult(ctx, results, canceledResult(t))
	}
}

// reportUnstarted reports the tasks the feeder never handed to the queue.
//
// When a run is stopped the feeder stops pushing. The tasks it was
// holding would otherwise vanish without a result, so the report would
// not add up: they have to be reported as canceled here.
func (p *Pool) reportUnstarted(ctx context.Context, results chan<- task.Result, tasks []task.Task) {
	for _, t := range tasks {
		p.sendResult(ctx, results, canceledResult(t))
	}
}
