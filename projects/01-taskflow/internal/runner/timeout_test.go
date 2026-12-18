package runner

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chanchalvdev/go-lab/taskflow/internal/task"
)

// The tests in this file cover what happens when a run is interrupted:
// a task that outlives its timeout, and a run that is stopped while it is
// still working.

func TestPoolTaskTimeout(t *testing.T) {
	// A task that outlives its timeout must be reported as timed_out, not
	// as failed: the two mean different things to whoever reads the
	// report.
	clock := NewFakeClock()
	p, err := New(Options{
		Workers:     1,
		MaxAttempts: 1,
		TaskTimeout: 50 * time.Millisecond,
		Clock:       clock,
		Exec: func(ctx context.Context, t task.Task, attempt int) error {
			// The task outlives its timeout: the sleep ends at the
			// deadline, not at the end of the requested span.
			return clock.Sleep(ctx, 500*time.Millisecond)
		},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	results, _, err := p.Run(context.Background(), makeTasks(1))
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	for res := range results {
		if res.Status != task.StatusTimedOut {
			t.Errorf("Status = %q, want %q", res.Status, task.StatusTimedOut)
		}
		if res.Err == "" {
			t.Error("Err is empty, want the timeout cause")
		}
		// The duration must be the time actually spent, which is the
		// timeout, not the length the task asked for.
		if res.Duration != 50*time.Millisecond {
			t.Errorf("Duration = %v, want 50ms", res.Duration)
		}
	}
}

func TestPoolTaskUnderTimeoutSucceeds(t *testing.T) {
	// A task that finishes inside its timeout must not be touched by it.
	clock := NewFakeClock()
	p, err := New(Options{
		Workers:     1,
		MaxAttempts: 1,
		TaskTimeout: time.Second,
		Clock:       clock,
		Exec: func(ctx context.Context, t task.Task, attempt int) error {
			return clock.Sleep(ctx, 100*time.Millisecond)
		},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	results, _, err := p.Run(context.Background(), makeTasks(1))
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	for res := range results {
		if res.Status != task.StatusSucceeded {
			t.Errorf("Status = %q, want %q", res.Status, task.StatusSucceeded)
		}
		if res.Err != "" {
			t.Errorf("Err = %q, want empty", res.Err)
		}
	}
}

func TestPoolTimeoutReportsDeadlineExceeded(t *testing.T) {
	// The cause must be DeadlineExceeded so that the status can be
	// distinguished from an ordinary cancellation.
	clock := NewFakeClock()
	p, err := New(Options{
		Workers:     1,
		MaxAttempts: 1,
		TaskTimeout: 50 * time.Millisecond,
		Clock:       clock,
		Exec: func(ctx context.Context, t task.Task, attempt int) error {
			return clock.Sleep(ctx, time.Second)
		},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	results, _, err := p.Run(context.Background(), makeTasks(1))
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	for res := range results {
		if res.Err == "" {
			t.Fatal("Err is empty, want a message")
		}
		if !errors.Is(errors.New(res.Err), context.DeadlineExceeded) &&
			res.Err != context.DeadlineExceeded.Error() {
			t.Errorf("Err = %q, want it to mention the deadline", res.Err)
		}
	}
}

func TestPoolCancellationDrains(t *testing.T) {
	// The heart of the graceful stop: when the run is canceled, the tasks
	// already in flight finish, no new task starts, and every task is
	// still accounted for.
	var started atomic.Int64
	release := make(chan struct{})
	firstStarted := newStartSignal()

	p, err := New(Options{
		Workers:     2,
		MaxAttempts: 1,
		Exec: func(ctx context.Context, t task.Task, attempt int) error {
			started.Add(1)
			firstStarted.signal()
			select {
			case <-release:
			case <-ctx.Done():
			}
			return nil
		},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	tasks := makeTasks(10)
	results, cancel, err := p.Run(context.Background(), tasks)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	// Wait until the pool is busy, then ask it to stop.
	firstStarted.wait(t)
	cancel()
	close(release)

	got := map[string]task.Result{}
	for res := range results {
		got[res.TaskID] = res
	}

	// Every task must have a result: the ones that ran and the ones that
	// never started.
	if len(got) != len(tasks) {
		t.Errorf("results = %d, want %d (every task accounted for)", len(got), len(tasks))
	}

	// No task may have started after the stop.
	if n := started.Load(); n > 2 {
		t.Errorf("executions = %d, want at most 2 (the workers in flight)", n)
	}
}

func TestPoolCancellationStopsIntake(t *testing.T) {
	// After a stop, no new task is started, no matter how many were
	// queued.
	var started atomic.Int64
	release := make(chan struct{})
	firstStarted := newStartSignal()

	p, err := New(Options{
		Workers:     1,
		MaxAttempts: 1,
		Exec: func(ctx context.Context, t task.Task, attempt int) error {
			started.Add(1)
			firstStarted.signal()
			select {
			case <-release:
			case <-ctx.Done():
			}
			return nil
		},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	results, cancel, err := p.Run(context.Background(), makeTasks(20))
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	firstStarted.wait(t)
	cancel()
	close(release)

	for range results {
	}

	// One worker, one task in flight: nothing else may have started.
	if n := started.Load(); n != 1 {
		t.Errorf("executions = %d, want 1", n)
	}
}

func TestPoolCancellationMarksUnstartedTasksCanceled(t *testing.T) {
	// The tasks that never started are reported as canceled, with zero
	// attempts, so the report accounts for the whole task list.
	release := make(chan struct{})
	firstStarted := newStartSignal()

	p, err := New(Options{
		Workers:     1,
		MaxAttempts: 1,
		Exec: func(ctx context.Context, t task.Task, attempt int) error {
			firstStarted.signal()
			select {
			case <-release:
			case <-ctx.Done():
			}
			return nil
		},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	results, cancel, err := p.Run(context.Background(), makeTasks(5))
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	firstStarted.wait(t)
	cancel()
	close(release)

	canceled := 0
	for res := range results {
		if res.Status == task.StatusCanceled {
			canceled++
			if res.Attempts != 0 {
				t.Errorf("task %s: Attempts = %d, want 0 for a task that never ran",
					res.TaskID, res.Attempts)
			}
		}
	}
	if canceled == 0 {
		t.Error("no task was reported as canceled, want the unstarted ones")
	}
}

func TestPoolCanceledContextStopsWork(t *testing.T) {
	// When the caller's context is canceled the work stops too: the
	// caller is gone, so there is nothing to finish for.
	ctx, cancelCtx := context.WithCancel(context.Background())
	var started atomic.Int64

	p, err := New(Options{
		Workers:     1,
		MaxAttempts: 1,
		Exec: func(ctx context.Context, t task.Task, attempt int) error {
			started.Add(1)
			<-ctx.Done()
			return ctx.Err()
		},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	results, _, err := p.Run(ctx, makeTasks(3))
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	cancelCtx()

	count := 0
	for range results {
		count++
	}
	if count == 0 {
		t.Error("no results at all, want at least the in-flight task")
	}
}

func TestPoolCancelIsIdempotent(t *testing.T) {
	// The CLI may call cancel from a signal handler and then again on the
	// way out. A double cancel must not panic.
	p, err := New(Options{Workers: 2, MaxAttempts: 1, Exec: succeedingExec()})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	results, cancel, err := p.Run(context.Background(), makeTasks(4))
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	cancel()
	cancel()

	for range results {
	}
}
