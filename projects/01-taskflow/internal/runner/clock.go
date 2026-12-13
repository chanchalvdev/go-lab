package runner

import (
	"context"
	"sync"
	"time"
)

// Clock is the seam between taskflow and the passage of time.
//
// Every wait in the runner goes through this interface: the backoff sleep
// between retries, the rate-limit tick and the per-task timeout. Production
// code uses realClock; tests use FakeClock, which turns those waits into
// deterministic virtual-time operations so that no test ever sleeps on the
// wall clock.
//
// The interface exists because time is the single hardest thing to test
// concurrently. A test that sleeps 100ms to "see if it timed out" is slow
// and flaky: on a loaded machine the sleep overshoots, and the test passes
// for the wrong reason. A fake clock removes the wall clock from the
// picture entirely.
type Clock interface {
	// Now returns the current time.
	Now() time.Time

	// Sleep waits for d to elapse, or until ctx is done.
	//
	// It returns context.Cause(ctx) when the context finished first, and
	// nil when the wait completed. The cause is used rather than ctx.Err()
	// so that a timeout looks the same on a real clock (where Err is
	// DeadlineExceeded) and on a fake one (where the context is canceled
	// with a DeadlineExceeded cause, and Err is Canceled).
	Sleep(ctx context.Context, d time.Duration) error

	// NewTicker returns a ticker that fires every d.
	NewTicker(d time.Duration) Ticker

	// WithTimeout returns a context that is canceled once d has elapsed on
	// this clock. The cause of the cancellation is
	// context.DeadlineExceeded, so callers can tell a timeout apart from a
	// cancellation with context.Cause.
	WithTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc)
}

// Ticker delivers periodic ticks.
//
// It exists as its own interface so that a test can drive ticks by hand
// instead of waiting for a real one.
type Ticker interface {
	// C returns the channel that ticks are delivered on.
	C() <-chan time.Time
	// Stop releases the ticker. It is safe to call more than once.
	Stop()
}

// realClock is the Clock used in production. It is a stateless value, so
// copying it is free.
type realClock struct{}

// RealClock returns the Clock backed by the real passage of time.
func RealClock() Clock { return realClock{} }

// Now returns time.Now.
func (realClock) Now() time.Time { return time.Now() }

// Sleep waits for d to elapse, or until ctx is done.
//
// A timer is used rather than time.Sleep so that the wait can be
// interrupted by a context: time.Sleep cannot be canceled, and a worker
// stuck in it would ignore Ctrl-C until the sleep finished.
func (realClock) Sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		// Still honour an already-canceled context.
		if err := context.Cause(ctx); err != nil {
			return err
		}
		return nil
	}

	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-timer.C:
		return nil
	}
}

// NewTicker returns a ticker backed by time.Ticker.
func (realClock) NewTicker(d time.Duration) Ticker {
	return &realTicker{t: time.NewTicker(d)}
}

// WithTimeout returns a context that expires after d, using the standard
// library so the deadline is enforced by the runtime timer.
func (realClock) WithTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, d)
}

// realTicker adapts time.Ticker to the Ticker interface.
type realTicker struct {
	t *time.Ticker
}

// C returns the tick channel.
func (t *realTicker) C() <-chan time.Time { return t.t.C }

// Stop stops the underlying ticker.
func (t *realTicker) Stop() { t.t.Stop() }

// FakeClockStart is the virtual instant every FakeClock begins at.
//
// A fixed start makes virtual timestamps comparable between tests and keeps
// them out of the zone of wall-clock time.
var FakeClockStart = time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)

// FakeClock is a Clock whose time only moves when the test says so.
//
// Virtual time moves in two ways:
//
//   - Advance moves it forward explicitly.
//   - Sleep moves it forward itself, so a wait costs no real time.
//
// Both are required. Advance lets a test simulate the passage of time
// (a timeout expiring, a rate-limit tick arriving); Sleep lets ordinary
// code that waits simply proceed without the test having to drive a
// background goroutine.
//
// Every deadline registered on the clock (a timeout context, a ticker)
// fires when virtual time reaches it. Deadlines that fall inside the span
// being advanced fire in chronological order, so a timeout that expires
// before a long sleep finishes is observed by that sleep.
type FakeClock struct {
	mu        sync.Mutex
	now       time.Time
	deadlines []*fakeDeadline
	tickers   []*fakeTicker
	slept     []time.Duration

	// lastFire is the virtual time at which the most recent deadline
	// fired. It lets Sleep stop virtual time at a deadline instead of
	// overshooting it.
	lastFire time.Time
}

// fakeDeadline is a pending event on the fake clock's timeline.
type fakeDeadline struct {
	at    time.Time
	fire  func()
	fired bool
}

// NewFakeClock returns a FakeClock starting at FakeClockStart.
func NewFakeClock() *FakeClock {
	return &FakeClock{now: FakeClockStart}
}

// Now returns the current virtual time.
func (c *FakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Elapsed returns how much virtual time has passed since the clock started.
func (c *FakeClock) Elapsed() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now.Sub(FakeClockStart)
}

// Slept returns the durations of every sleep performed on this clock, in
// order. Tests use it to assert that a backoff was the right length
// without inspecting the implementation.
func (c *FakeClock) Slept() []time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]time.Duration, len(c.slept))
	copy(out, c.slept)
	return out
}

// Advance moves virtual time forward by d, firing every deadline and
// ticker that falls in the span, in chronological order.
func (c *FakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lastFire = time.Time{}
	c.advanceTo(c.now.Add(d))
}

// Tick fires every live ticker immediately.
//
// It is a shortcut for tests that need one tick now rather than after the
// next interval.
func (c *FakeClock) Tick() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, t := range c.tickers {
		if t.stopped {
			continue
		}
		t.fire(c.now)
	}
}

// Sleep advances virtual time by d and returns.
//
// The wait is virtual: it completes immediately. If a deadline (typically a
// task timeout) falls inside the span, it fires first, virtual time stops
// at that deadline rather than running to the end of the span, and the
// sleep returns the cause of the cancellation. That is how a task that
// outlives its timeout reports a timeout instead of a success.
//
// If ctx is already done the clock does not move at all: the sleep is
// refused rather than performed.
func (c *FakeClock) Sleep(ctx context.Context, d time.Duration) error {
	if err := context.Cause(ctx); err != nil {
		return err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	c.slept = append(c.slept, d)
	target := c.now.Add(d)

	c.lastFire = time.Time{}
	c.advanceTo(target)

	// If a deadline fired during the advance, the wait ended there. Rewind
	// virtual time to that instant so the reported duration matches what a
	// real clock would have measured.
	if cause := context.Cause(ctx); cause != nil && !c.lastFire.IsZero() && c.lastFire.Before(target) {
		c.now = c.lastFire
	}
	return context.Cause(ctx)
}

// NewTicker returns a ticker driven by virtual time.
//
// It fires once per interval that elapses while virtual time moves, and
// can also be fired by hand with Tick.
func (c *FakeClock) NewTicker(d time.Duration) Ticker {
	c.mu.Lock()
	defer c.mu.Unlock()

	t := &fakeTicker{
		clock:    c,
		interval: d,
		ch:       make(chan time.Time, 1),
		last:     c.now,
	}
	c.tickers = append(c.tickers, t)
	return t
}

// WithTimeout returns a context that expires when virtual time reaches
// now+d.
//
// The context is canceled with context.DeadlineExceeded as its cause, so
// context.Cause reports a timeout. Note that ctx.Err() reports
// context.Canceled, because a cancel-cause context always reports
// Canceled as its error; callers must use context.Cause to tell a timeout
// apart from a cancellation.
func (c *FakeClock) WithTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	child, cancel := context.WithCancelCause(ctx)

	c.mu.Lock()
	c.deadlines = append(c.deadlines, &fakeDeadline{
		at:   c.now.Add(d),
		fire: func() { cancel(context.DeadlineExceeded) },
	})
	c.mu.Unlock()

	return child, func() { cancel(context.Canceled) }
}

// advanceTo moves virtual time to target, firing the deadlines that fall
// on the way.
//
// The caller must hold c.mu.
func (c *FakeClock) advanceTo(target time.Time) {
	for {
		var next *fakeDeadline
		for _, d := range c.deadlines {
			if d.fired || d.at.After(target) {
				continue
			}
			if next == nil || d.at.Before(next.at) {
				next = d
			}
		}
		if next == nil {
			break
		}

		next.fired = true
		if next.at.After(c.now) {
			c.now = next.at
		}
		c.lastFire = c.now
		next.fire()
	}

	if target.After(c.now) {
		c.now = target
	}

	c.pruneFired()
	c.fireTickers()
}

// pruneFired drops deadlines that already fired, so a long test does not
// accumulate them. The caller must hold c.mu.
func (c *FakeClock) pruneFired() {
	live := c.deadlines[:0]
	for _, d := range c.deadlines {
		if !d.fired {
			live = append(live, d)
		}
	}
	c.deadlines = live
}

// fireTickers delivers a tick to every ticker whose interval elapsed.
//
// At most one tick is delivered per advance, even if several intervals
// elapsed. That errs on the side of the ticker firing less often than the
// real time.Ticker would, which keeps a rate limiter slower rather than
// faster: it can never exceed the configured rate.
//
// The caller must hold c.mu.
func (c *FakeClock) fireTickers() {
	for _, t := range c.tickers {
		if t.stopped {
			continue
		}
		elapsed := c.now.Sub(t.last)
		if elapsed < t.interval {
			continue
		}
		t.fire(c.now)
	}
}

// fakeTicker is a ticker driven by a FakeClock.
type fakeTicker struct {
	clock    *FakeClock
	interval time.Duration
	ch       chan time.Time
	last     time.Time
	stopped  bool
}

// C returns the tick channel.
func (t *fakeTicker) C() <-chan time.Time { return t.ch }

// Stop stops the ticker.
func (t *fakeTicker) Stop() {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	t.stopped = true
}

// fire delivers one tick. The channel is buffered and the send is
// non-blocking, so a tick that nobody is waiting for is dropped rather
// than blocking the clock, which matches time.Ticker behaviour.
//
// The caller must hold t.clock.mu.
func (t *fakeTicker) fire(now time.Time) {
	t.last = now
	select {
	case t.ch <- now:
	default:
	}
}
