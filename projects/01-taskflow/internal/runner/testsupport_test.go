package runner

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chanchalvdev/go-lab/taskflow/internal/task"
)

// tracker counts how many tasks are in flight at once.
//
// It is the instrument behind the worker-bound invariant: the pool claims
// that no more than Workers tasks run at the same time, and this is what
// checks the claim.
type tracker struct {
	inflight atomic.Int64
	max      atomic.Int64
}

// enter records the start of a task and updates the high-water mark.
func (tr *tracker) enter() {
	cur := tr.inflight.Add(1)
	for {
		old := tr.max.Load()
		if cur <= old || tr.max.CompareAndSwap(old, cur) {
			return
		}
	}
}

// exit records the end of a task.
func (tr *tracker) exit() {
	tr.inflight.Add(-1)
}

// blockingExec returns an executor that blocks until the returned release
// function is called.
//
// The tasks stay in flight until they are released, which makes the
// in-flight count observable and stable instead of a race against timing.
func blockingExec(tr *tracker) (Executor, func()) {
	var mu sync.Mutex
	release := make(chan struct{})

	exec := func(ctx context.Context, t task.Task, attempt int) error {
		tr.enter()
		defer tr.exit()

		mu.Lock()
		mu.Unlock()

		select {
		case <-release:
		case <-ctx.Done():
		}
		return nil
	}

	return exec, func() { close(release) }
}

// makeTasks builds n simple tasks.
func makeTasks(n int) []task.Task {
	tasks := make([]task.Task, n)
	for i := range tasks {
		tasks[i] = task.Task{
			ID:         fmt.Sprintf("t%02d", i),
			Kind:       task.KindCompute,
			DurationMS: 10,
		}
	}
	return tasks
}

// waitForInflight waits until at least n tasks are in flight.
func waitForInflight(t *testing.T, tr *tracker, n int64) {
	t.Helper()

	deadline := time.Now().Add(2 * time.Second)
	for tr.inflight.Load() < n {
		if time.Now().After(deadline) {
			t.Fatalf("in flight = %d, want at least %d", tr.inflight.Load(), n)
		}
		time.Sleep(time.Millisecond)
	}
}

// startSignal reports that a task has started.
//
// The channel is buffered, and that is the whole point. An executor that
// signals before the test has reached its receive must not have the
// signal dropped: an unbuffered channel with a non-blocking send loses
// the signal exactly in that case, and the test then waits forever. The
// buffer makes the signal wait for the reader instead of vanishing.
type startSignal struct {
	ch chan struct{}
}

// newStartSignal returns a signal that can be fired once.
func newStartSignal() *startSignal {
	return &startSignal{ch: make(chan struct{}, 1)}
}

// signal records that a task started.
//
// It never blocks and never loses the signal, so an executor can call it
// without caring whether the test is listening yet.
func (s *startSignal) signal() {
	select {
	case s.ch <- struct{}{}:
	default:
	}
}

// wait blocks until a task has started.
//
// The wait is bounded, so a broken run fails with a message instead of
// hanging until the whole test binary times out.
func (s *startSignal) wait(t *testing.T) {
	t.Helper()

	select {
	case <-s.ch:
	case <-time.After(2 * time.Second):
		t.Fatal("no task started within the timeout")
	}
}
