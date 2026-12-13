package runner

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestFakeClockAdvancesOnlyWhenTold(t *testing.T) {
	c := NewFakeClock()

	if got := c.Elapsed(); got != 0 {
		t.Fatalf("Elapsed() at start = %v, want 0", got)
	}

	// Time must not drift on its own: a fake clock that moved by itself
	// would make every timing assertion meaningless.
	time.Sleep(5 * time.Millisecond)
	if got := c.Elapsed(); got != 0 {
		t.Fatalf("Elapsed() after real sleep = %v, want 0", got)
	}

	c.Advance(250 * time.Millisecond)
	if got := c.Elapsed(); got != 250*time.Millisecond {
		t.Fatalf("Elapsed() = %v, want 250ms", got)
	}

	c.Advance(250 * time.Millisecond)
	if got := c.Elapsed(); got != 500*time.Millisecond {
		t.Fatalf("Elapsed() = %v, want 500ms", got)
	}
}

func TestFakeClockNowIsDeterministic(t *testing.T) {
	c := NewFakeClock()
	if got := c.Now(); !got.Equal(FakeClockStart) {
		t.Fatalf("Now() = %v, want %v", got, FakeClockStart)
	}

	c.Advance(time.Minute)
	if got := c.Now(); !got.Equal(FakeClockStart.Add(time.Minute)) {
		t.Fatalf("Now() = %v, want %v", got, FakeClockStart.Add(time.Minute))
	}
}

func TestFakeClockSleepMovesVirtualTime(t *testing.T) {
	c := NewFakeClock()
	ctx := context.Background()

	if err := c.Sleep(ctx, 100*time.Millisecond); err != nil {
		t.Fatalf("Sleep() error = %v, want nil", err)
	}
	if got := c.Elapsed(); got != 100*time.Millisecond {
		t.Fatalf("Elapsed() = %v, want 100ms", got)
	}

	slept := c.Slept()
	if len(slept) != 1 || slept[0] != 100*time.Millisecond {
		t.Fatalf("Slept() = %v, want [100ms]", slept)
	}
}

func TestFakeClockSleepRespectsCanceledContext(t *testing.T) {
	c := NewFakeClock()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := c.Sleep(ctx, 100*time.Millisecond)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Sleep() error = %v, want context.Canceled", err)
	}
	// The clock must not move for a refused wait.
	if got := c.Elapsed(); got != 0 {
		t.Fatalf("Elapsed() = %v, want 0", got)
	}
}

func TestFakeClockTimeoutFiresOnAdvance(t *testing.T) {
	c := NewFakeClock()
	ctx, cancel := c.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	if ctx.Err() != nil {
		t.Fatal("context already done before the deadline")
	}

	c.Advance(49 * time.Millisecond)
	if ctx.Err() != nil {
		t.Fatal("context expired before the deadline")
	}

	c.Advance(1 * time.Millisecond)
	if ctx.Err() == nil {
		t.Fatal("context did not expire at the deadline")
	}

	// The cause must say "timeout" so the pool can report timed_out rather
	// than canceled.
	if cause := context.Cause(ctx); !errors.Is(cause, context.DeadlineExceeded) {
		t.Fatalf("Cause() = %v, want context.DeadlineExceeded", cause)
	}
}

func TestFakeClockTimeoutStopsASleep(t *testing.T) {
	// This is the case that matters for the pool: a task sleeps past its
	// timeout. The sleep must end at the deadline, not at the end of the
	// requested duration, and the caller must learn it timed out.
	c := NewFakeClock()
	ctx, cancel := c.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	err := c.Sleep(ctx, 500*time.Millisecond)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Sleep() error = %v, want context.DeadlineExceeded", err)
	}

	// Virtual time stopped at the deadline, not at 500ms.
	if got := c.Elapsed(); got != 50*time.Millisecond {
		t.Fatalf("Elapsed() = %v, want 50ms", got)
	}
}

func TestFakeClockTimeoutCauseSurvivesParentCancel(t *testing.T) {
	// A parent cancellation must not overwrite the cause of a timeout that
	// already fired, otherwise a timeout would be misreported as canceled.
	c := NewFakeClock()
	parent, cancelParent := context.WithCancel(context.Background())
	ctx, cancel := c.WithTimeout(parent, 50*time.Millisecond)
	defer cancel()

	c.Advance(50 * time.Millisecond)
	if cause := context.Cause(ctx); !errors.Is(cause, context.DeadlineExceeded) {
		t.Fatalf("Cause() after timeout = %v, want context.DeadlineExceeded", cause)
	}

	cancelParent()
	if cause := context.Cause(ctx); !errors.Is(cause, context.DeadlineExceeded) {
		t.Fatalf("Cause() after parent cancel = %v, want context.DeadlineExceeded", cause)
	}
}

func TestFakeClockTickerFiresOnAdvance(t *testing.T) {
	c := NewFakeClock()
	ticker := c.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	select {
	case <-ticker.C():
		t.Fatal("ticker fired before any time passed")
	default:
	}

	c.Advance(100 * time.Millisecond)

	select {
	case <-ticker.C():
	default:
		t.Fatal("ticker did not fire after one interval")
	}
}

func TestFakeClockTickFiresImmediately(t *testing.T) {
	c := NewFakeClock()
	ticker := c.NewTicker(time.Hour)
	defer ticker.Stop()

	c.Tick()

	select {
	case <-ticker.C():
	default:
		t.Fatal("Tick() did not deliver a tick")
	}
}

func TestFakeClockStoppedTickerDoesNotFire(t *testing.T) {
	c := NewFakeClock()
	ticker := c.NewTicker(10 * time.Millisecond)
	ticker.Stop()

	c.Advance(100 * time.Millisecond)

	select {
	case <-ticker.C():
		t.Fatal("stopped ticker fired")
	default:
	}
}

func TestRealClockSleepReturnsAfterDuration(t *testing.T) {
	// The only test that touches the wall clock, and it only checks that
	// the real clock honours a duration that is long enough to be
	// unambiguous but short enough to keep the suite fast.
	c := RealClock()
	start := c.Now()

	if err := c.Sleep(context.Background(), 20*time.Millisecond); err != nil {
		t.Fatalf("Sleep() error = %v, want nil", err)
	}

	if elapsed := c.Now().Sub(start); elapsed < 20*time.Millisecond {
		t.Fatalf("Sleep() returned after %v, want at least 20ms", elapsed)
	}
}

func TestRealClockSleepIsCancelable(t *testing.T) {
	c := RealClock()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := c.Sleep(ctx, time.Hour)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Sleep() error = %v, want context.Canceled", err)
	}
}

func TestRealClockTimeoutFires(t *testing.T) {
	c := RealClock()
	ctx, cancel := c.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()

	<-ctx.Done()

	if cause := context.Cause(ctx); !errors.Is(cause, context.DeadlineExceeded) {
		t.Fatalf("Cause() = %v, want context.DeadlineExceeded", cause)
	}
}

// Both clocks must satisfy the same interface, so the pool can be handed
// either one.
var (
	_ Clock = realClock{}
	_ Clock = (*FakeClock)(nil)
)
