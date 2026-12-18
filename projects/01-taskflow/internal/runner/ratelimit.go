package runner

import (
	"context"
	"sync"
	"time"
)

// rateLimiter paces the start of attempts so that no more than a given
// number of them begin per second.
//
// The limiter is shared by every worker, because the rate is a property of
// the whole pool, not of one worker. A per-worker limiter would let the
// pool start Workers*Rate attempts per second, which is not what
// "RatePerSec" means.
type rateLimiter struct {
	mu sync.Mutex
	// interval is the minimum time between two starts.
	interval time.Duration
	// next is the time of the slot that the following caller gets.
	next time.Time
	// clock is the source of time.
	clock Clock
}

// newRateLimiter returns a limiter that allows one start per interval.
//
// A rate of zero means unlimited, which is represented by a nil limiter:
// there is nothing to check.
func newRateLimiter(ratePerSec int, clock Clock) *rateLimiter {
	if ratePerSec <= 0 {
		return nil
	}
	return &rateLimiter{
		interval: time.Second / time.Duration(ratePerSec),
		next:     clock.Now(),
		clock:    clock,
	}
}

// wait blocks until the next start is allowed, and returns the time of
// the slot it was given.
//
// The first slot is the current time, so the first start is immediate: a
// limiter that made the caller wait before the very first task would add
// a delay to every run, even one with a single task.
//
// The slots are handed out at exact multiples of the interval. The clock
// may jump ahead of a slot — another worker's wait can move it — and the
// caller then starts immediately instead of waiting for a moment that has
// already passed.
//
// The lock is held across the wait. That looks heavy-handed, but it is
// what makes the spacing exact: the slot is reserved and the wait for it
// happen as one step. If the lock were released in between, another
// worker could take the slot that was just reserved and the two would
// wait for the same moment.
//
// Serializing the admission is the whole point of a rate limiter. The
// tasks themselves still run concurrently; only the moment at which they
// are allowed to start is paced.
//
// The wait goes through the clock, so a test can prove the rate without
// spending real time.
func (l *rateLimiter) wait(ctx context.Context) (time.Time, error) {
	if l == nil {
		return time.Time{}, nil
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.clock.Now()
	slot := l.next
	l.next = slot.Add(l.interval)

	delay := slot.Sub(now)
	if delay <= 0 {
		return slot, nil
	}
	return slot, l.clock.Sleep(ctx, delay)
}
