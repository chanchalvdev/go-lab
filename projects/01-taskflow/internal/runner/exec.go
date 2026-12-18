package runner

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/chanchalvdev/go-lab/taskflow/internal/task"
)

// simulatedExec is the default executor.
//
// It stands in for real work: a task sleeps for its duration, and a task
// marked MightFail fails on its first attempt and succeeds afterwards.
//
// The MightFail behaviour is what makes the retry path reachable from the
// CLI, so it lives with the executor rather than in the pool.
func (p *Pool) simulatedExec(ctx context.Context, t task.Task, attempt int) error {
	if t.MightFail && attempt == 1 {
		return fmt.Errorf("task %s failed on attempt %d", t.ID, attempt)
	}

	d := time.Duration(t.DurationMS) * time.Millisecond
	if d <= 0 {
		return nil
	}
	return p.clock.Sleep(ctx, d)
}

// ErrTaskFailed is returned by an executor that always fails.
//
// It exists so that tests can build an executor with a known outcome
// without inventing an error message of their own.
var ErrTaskFailed = errors.New("task failed")

// errAlwaysFails is the error used by the failing executors.
var errAlwaysFails = ErrTaskFailed

// failingExec returns an executor that always fails with ErrTaskFailed.
func failingExec() Executor {
	return func(context.Context, task.Task, int) error {
		return ErrTaskFailed
	}
}

// succeedingExec returns an executor that always succeeds.
func succeedingExec() Executor {
	return func(context.Context, task.Task, int) error {
		return nil
	}
}
