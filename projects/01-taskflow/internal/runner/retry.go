package runner

import (
	"errors"
	"fmt"
	"math"
	"time"
)

// PermanentError marks a failure that must not be retried.
//
// It is the counterpart of the default behaviour, which is to retry. A
// failure that will never succeed on its own — a malformed request, a
// missing file, a rejected argument — should fail immediately instead of
// being attempted several times and failing the same way each time.
//
// The error is wrapped rather than returned so that the original message
// is not lost: errors.Is and errors.As both keep working through it.
type PermanentError struct {
	// Err is the underlying failure.
	Err error
}

// Error returns the message of the underlying error.
func (e *PermanentError) Error() string {
	return e.Err.Error()
}

// Unwrap returns the underlying error, so errors.Is and errors.As see
// through the wrapper.
func (e *PermanentError) Unwrap() error {
	return e.Err
}

// Permanent marks an error as not worth retrying.
//
// It is the convenient form: Permanent(fmt.Errorf("bad input")) reads
// better at the call site than constructing the struct by hand.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return &PermanentError{Err: err}
}

// IsPermanent reports whether an error must not be retried.
//
// It looks through the wrapper chain, so an error that was wrapped twice
// on its way up is still recognized.
func IsPermanent(err error) bool {
	var perm *PermanentError
	return errors.As(err, &perm)
}

// Backoff computes the delay to wait before the given attempt.
//
// attempt is 1-based: the delay before the second attempt is
// Backoff(base, max, 1, ...).
//
// The delay grows exponentially — base, 2*base, 4*base — and is capped at
// max. The cap matters: without it a long chain of attempts would wait
// for hours, which is worse than giving up.
//
// Jitter is added on top, drawn uniformly from [0, jitterFactor*delay).
// Without jitter, every task that failed at the same moment would retry
// at the same moment, and the retry would hit the same struggling server
// all at once. Jitter spreads the retries out.
//
// rand is passed in rather than drawn from a package-level source, so a
// test can make the jitter deterministic.
func Backoff(base, max time.Duration, attempt int, jitterFactor float64, rand float64) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if base <= 0 {
		return 0
	}

	// The delay doubles with every attempt. The exponent is capped first
	// so that a large attempt count cannot overflow the duration.
	delay := base
	if attempt > 1 {
		shift := attempt - 1
		if shift > 30 {
			shift = 30
		}
		for i := 0; i < shift; i++ {
			if delay > math.MaxInt64/2 {
				// The doubling would overflow. Without a cap the delay
				// is clamped to the largest duration there is, which is
				// still an enormous wait rather than a wrapped-around
				// value of zero.
				delay = math.MaxInt64
				break
			}
			delay *= 2
		}
	}

	if max > 0 && delay > max {
		delay = max
	}
	if delay <= 0 {
		return 0
	}

	if jitterFactor > 0 && rand > 0 {
		jitter := time.Duration(float64(delay) * jitterFactor * rand)
		delay += jitter
	}
	return delay
}

// BackoffJitter is the fraction of the delay that the jitter may add.
//
// A quarter of the delay is enough to spread the retries out without
// making the wait unpredictable in a way that hurts the total runtime.
const BackoffJitter = 0.25

// backoffFor computes the delay before the next attempt of a task.
//
// The pool's configuration decides the base, the cap and the jitter; this
// is the one place where those three are combined.
func (p *Pool) backoffFor(attempt int) time.Duration {
	return Backoff(p.opts.BaseBackoff, p.opts.MaxBackoff, attempt, BackoffJitter, p.opts.Rand())
}

// describeError builds the message that goes into the result.
//
// A permanent failure keeps its own message, because the reason it was
// permanent is usually the interesting part.
func describeError(err error) string {
	if err == nil {
		return ""
	}
	if IsPermanent(err) {
		return fmt.Sprintf("permanent failure: %v", err)
	}
	return err.Error()
}
