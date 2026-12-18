package runner

import (
	"context"
	"errors"

	"github.com/chanchalvdev/go-lab/taskflow/internal/task"
)

// attemptContext returns the context for one attempt of a task.
//
// The context is bounded by the per-task timeout, so a task that hangs
// cannot hold a worker forever. A zero timeout means no bound, which is
// only sensible for work that is known to finish.
func (p *Pool) attemptContext(parent context.Context) (context.Context, context.CancelFunc) {
	if p.opts.TaskTimeout <= 0 {
		return context.WithCancel(parent)
	}
	return p.clock.WithTimeout(parent, p.opts.TaskTimeout)
}

// statusFor classifies the outcome of one attempt.
//
// The context is checked before the error, and that order matters. A task
// that timed out usually returns an error too, but the status has to say
// "timed_out" rather than "failed": the two mean different things to
// whoever reads the report.
//
// The cause is used rather than ctx.Err() because a cancel-cause context
// always reports Err() as Canceled, so Err() cannot tell a timeout apart
// from a cancellation. Cause can.
func statusFor(attemptCtx context.Context, err error) task.Status {
	switch cause := context.Cause(attemptCtx); {
	case errors.Is(cause, context.DeadlineExceeded):
		return task.StatusTimedOut
	case cause != nil:
		return task.StatusCanceled
	case err != nil:
		return task.StatusFailed
	default:
		return task.StatusSucceeded
	}
}

// attemptMessage returns the message that belongs in the result.
//
// For a task that was canceled or timed out the cause explains what
// happened better than the error the executor happened to return, so the
// cause wins. A permanent failure is labelled as such, because the reason
// it was permanent is usually the interesting part.
func attemptMessage(attemptCtx context.Context, err error) string {
	if cause := context.Cause(attemptCtx); cause != nil {
		return cause.Error()
	}
	return describeError(err)
}

// shouldRetry reports whether a failed attempt is worth another try.
//
// Only an ordinary failure is retried. A timeout, a cancellation and a
// permanent failure all end the attempt chain: retrying them would either
// repeat a hopeless request or fight a stop that is already in progress.
func shouldRetry(status task.Status, err error) bool {
	if status != task.StatusFailed {
		return false
	}
	return !IsPermanent(err)
}

// canceledResult is the result of a task that never started.
//
// Attempts is zero because the task was never executed. The task still
// gets a result so that a canceled run accounts for every task it was
// given, rather than silently dropping the ones that never got going.
func canceledResult(t task.Task) task.Result {
	return task.Result{
		TaskID:   t.ID,
		Status:   task.StatusCanceled,
		Attempts: 0,
		Err:      "canceled before the task started",
	}
}
