package runner

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chanchalvdev/go-lab/taskflow/internal/task"
)

// The tests in this file cover the retry policy of the pool: which
// failures are retried, how many attempts are made, and what the
// executor is told about the attempt it is running.

func TestPoolRetriesThenSucceeds(t *testing.T) {
	// The classic case: the first attempt fails, the second works, and
	// the task reports success with two attempts.
	var attempts atomic.Int64
	p, err := New(Options{
		Workers:     1,
		MaxAttempts: 3,
		Exec: func(ctx context.Context, t task.Task, attempt int) error {
			attempts.Add(1)
			if attempt == 1 {
				return errors.New("transient failure")
			}
			return nil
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
		if res.Attempts != 2 {
			t.Errorf("Attempts = %d, want 2", res.Attempts)
		}
		if res.Err != "" {
			t.Errorf("Err = %q, want empty", res.Err)
		}
	}
	if got := attempts.Load(); got != 2 {
		t.Errorf("executions = %d, want 2", got)
	}
}

func TestPoolRetriesUpToMaxAttempts(t *testing.T) {
	// A task that always fails is attempted exactly MaxAttempts times,
	// no more.
	var attempts atomic.Int64
	p, err := New(Options{
		Workers:     1,
		MaxAttempts: 3,
		Exec: func(ctx context.Context, t task.Task, attempt int) error {
			attempts.Add(1)
			return errors.New("always fails")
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
		if res.Status != task.StatusFailed {
			t.Errorf("Status = %q, want %q", res.Status, task.StatusFailed)
		}
		if res.Attempts != 3 {
			t.Errorf("Attempts = %d, want 3", res.Attempts)
		}
	}
	if got := attempts.Load(); got != 3 {
		t.Errorf("executions = %d, want 3", got)
	}
}

func TestPoolDoesNotRetryPermanent(t *testing.T) {
	// A permanent failure must not be retried: it would fail the same
	// way every time, so the attempts would be wasted.
	var attempts atomic.Int64
	p, err := New(Options{
		Workers:     1,
		MaxAttempts: 5,
		Exec: func(ctx context.Context, t task.Task, attempt int) error {
			attempts.Add(1)
			return Permanent(errors.New("bad input"))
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
		if res.Status != task.StatusFailed {
			t.Errorf("Status = %q, want %q", res.Status, task.StatusFailed)
		}
		if res.Attempts != 1 {
			t.Errorf("Attempts = %d, want 1", res.Attempts)
		}
		if res.Err == "" {
			t.Error("Err is empty, want the failure text")
		}
	}
	if got := attempts.Load(); got != 1 {
		t.Errorf("executions = %d, want 1", got)
	}
}

func TestPoolDoesNotRetryTimeout(t *testing.T) {
	// A task that keeps timing out must not be retried forever: the
	// timeout is the answer, not a transient hiccup.
	clock := NewFakeClock()
	var attempts atomic.Int64
	p, err := New(Options{
		Workers:     1,
		MaxAttempts: 4,
		TaskTimeout: 50 * time.Millisecond,
		Clock:       clock,
		Exec: func(ctx context.Context, t task.Task, attempt int) error {
			attempts.Add(1)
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
		if res.Status != task.StatusTimedOut {
			t.Errorf("Status = %q, want %q", res.Status, task.StatusTimedOut)
		}
		if res.Attempts != 1 {
			t.Errorf("Attempts = %d, want 1", res.Attempts)
		}
	}
	if got := attempts.Load(); got != 1 {
		t.Errorf("executions = %d, want 1", got)
	}
}

func TestPoolPassesAttemptNumberToExecutor(t *testing.T) {
	// The executor has to know which attempt it is on, otherwise it
	// cannot tell a first failure from a later one.
	var seen []int
	p, err := New(Options{
		Workers:     1,
		MaxAttempts: 3,
		Exec: func(ctx context.Context, t task.Task, attempt int) error {
			seen = append(seen, attempt)
			if attempt < 3 {
				return errors.New("transient failure")
			}
			return nil
		},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	results, _, err := p.Run(context.Background(), makeTasks(1))
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	for range results {
	}

	if len(seen) != 3 {
		t.Fatalf("attempts = %v, want 3", seen)
	}
	for i, attempt := range seen {
		if attempt != i+1 {
			t.Errorf("attempt %d = %d, want %d", i, attempt, i+1)
		}
	}
}

func TestPoolMaxAttemptsOneMeansNoRetry(t *testing.T) {
	// MaxAttempts of one is the way to switch the retry off.
	var attempts atomic.Int64
	p, err := New(Options{
		Workers:     1,
		MaxAttempts: 1,
		Exec: func(ctx context.Context, t task.Task, attempt int) error {
			attempts.Add(1)
			return errors.New("always fails")
		},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	results, _, err := p.Run(context.Background(), makeTasks(1))
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	for range results {
	}

	if got := attempts.Load(); got != 1 {
		t.Errorf("executions = %d, want 1", got)
	}
}
