package runner

import (
	"context"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chanchalvdev/go-lab/taskflow/internal/task"
)

// The tests in this file cover how the pool behaves while it is running:
// the worker bound, the results it produces and the goroutines it leaves
// behind.

func TestPoolRespectsWorkerBound(t *testing.T) {
	// The central invariant: with 50 tasks and 4 workers, no more than 4
	// tasks are ever in flight at the same time.
	const (
		workers = 4
		tasks   = 50
	)

	tr := &tracker{}
	exec, release := blockingExec(tr)

	p, err := New(Options{
		Workers:     workers,
		MaxAttempts: 1,
		Exec:        exec,
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	results, _, err := p.Run(context.Background(), makeTasks(tasks))
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	// Wait until every worker is busy, then release them all.
	waitForInflight(t, tr, workers)
	release()

	got := 0
	for range results {
		got++
	}

	if got != tasks {
		t.Errorf("results = %d, want %d", got, tasks)
	}
	if max := tr.max.Load(); max > workers {
		t.Errorf("max in flight = %d, want at most %d", max, workers)
	}
}

func TestPoolCompletesAllTasks(t *testing.T) {
	// Every task yields exactly one result, and the channel is closed when
	// the last one is delivered.
	p, err := New(Options{
		Workers:     4,
		MaxAttempts: 1,
		Exec:        succeedingExec(),
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	tasks := makeTasks(20)
	results, _, err := p.Run(context.Background(), tasks)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	seen := map[string]int{}
	for res := range results {
		seen[res.TaskID]++
	}

	if len(seen) != len(tasks) {
		t.Errorf("distinct task ids = %d, want %d", len(seen), len(tasks))
	}
	for id, count := range seen {
		if count != 1 {
			t.Errorf("task %s produced %d results, want exactly 1", id, count)
		}
	}
}

func TestPoolReportsFailure(t *testing.T) {
	p, err := New(Options{
		Workers:     2,
		MaxAttempts: 1,
		Exec:        failingExec(),
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	results, _, err := p.Run(context.Background(), makeTasks(3))
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	count := 0
	for res := range results {
		count++
		if res.Status != task.StatusFailed {
			t.Errorf("status = %q, want %q", res.Status, task.StatusFailed)
		}
		if res.Err == "" {
			t.Error("Err is empty, want the failure text")
		}
		if res.Attempts != 1 {
			t.Errorf("Attempts = %d, want 1", res.Attempts)
		}
	}
	if count != 3 {
		t.Errorf("results = %d, want 3", count)
	}
}

func TestPoolNeverStartsMoreWorkersThanTasks(t *testing.T) {
	// Starting four workers for two tasks would leave two of them idle
	// for the whole run.
	var started atomic.Int64
	exec := func(ctx context.Context, t task.Task, attempt int) error {
		started.Add(1)
		return nil
	}

	p, err := New(Options{Workers: 4, MaxAttempts: 1, Exec: exec})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	results, _, err := p.Run(context.Background(), makeTasks(2))
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	for range results {
	}

	if got := started.Load(); got != 2 {
		t.Errorf("executions = %d, want 2", got)
	}
}

func TestPoolNoGoroutineLeak(t *testing.T) {
	// The pool starts goroutines; they must all be gone when the results
	// channel closes.
	before := runtime.NumGoroutine()

	for i := 0; i < 20; i++ {
		p, err := New(Options{Workers: 4, MaxAttempts: 1, Exec: succeedingExec()})
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		results, _, err := p.Run(context.Background(), makeTasks(10))
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		for range results {
		}
	}

	// The goroutine count is sampled, so a small drift is tolerated: the
	// scheduler may not have reaped everything yet.
	deadline := time.Now().Add(2 * time.Second)
	for {
		after := runtime.NumGoroutine()
		if after <= before+2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("goroutines before = %d, after = %d; leak", before, after)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestPoolDurationIsMeasured(t *testing.T) {
	// The reported duration must reflect the work that was done.
	clock := NewFakeClock()
	p, err := New(Options{
		Workers:     1,
		MaxAttempts: 1,
		Clock:       clock,
		Exec: func(ctx context.Context, t task.Task, attempt int) error {
			return clock.Sleep(ctx, 250*time.Millisecond)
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
		if res.Duration != 250*time.Millisecond {
			t.Errorf("Duration = %v, want 250ms", res.Duration)
		}
	}
}

func TestPoolResultCarriesTaskID(t *testing.T) {
	p, err := New(Options{Workers: 1, MaxAttempts: 1, Exec: succeedingExec()})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	tasks := []task.Task{{ID: "only-one", Kind: task.KindCompute}}
	results, _, err := p.Run(context.Background(), tasks)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	for res := range results {
		if res.TaskID != "only-one" {
			t.Errorf("TaskID = %q, want %q", res.TaskID, "only-one")
		}
		if res.Status != task.StatusSucceeded {
			t.Errorf("Status = %q, want %q", res.Status, task.StatusSucceeded)
		}
	}
}
