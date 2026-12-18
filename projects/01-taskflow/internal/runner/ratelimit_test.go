package runner

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chanchalvdev/go-lab/taskflow/internal/task"
)

// The tests in this file cover the rate limit. Every one of them runs on
// the fake clock, so the rate is proved without spending real time
// waiting for it.
//
// The assertions are made on the slots the limiter handed out, not on the
// clock read after the fact. The clock may jump when one wait moves it,
// so a reading taken afterwards is not a reliable measure of when a
// worker started. The slot is the decision the limiter made, and that is
// what has to be checked.

func TestRateLimiterNilMeansUnlimited(t *testing.T) {
	// A rate of zero means unlimited, which is represented by a nil
	// limiter. Calling wait on it must not block.
	var l *rateLimiter
	slot, err := l.wait(context.Background())
	if err != nil {
		t.Fatalf("wait() error = %v, want nil", err)
	}
	if !slot.IsZero() {
		t.Errorf("slot = %v, want the zero time", slot)
	}
}

func TestRateLimiterAllowsTheFirstStartImmediately(t *testing.T) {
	// Making the caller wait before the very first task would add a
	// delay to every run, even one with a single task.
	clock := NewFakeClock()
	l := newRateLimiter(2, clock)

	slot, err := l.wait(context.Background())
	if err != nil {
		t.Fatalf("wait() error = %v", err)
	}
	if got := slot.Sub(clock.Now()); got != 0 {
		t.Errorf("first slot = %v from now, want 0", got)
	}
}

func TestRateLimiterSpacesTheSlots(t *testing.T) {
	// At two per second the slots must be half a second apart.
	clock := NewFakeClock()
	l := newRateLimiter(2, clock)

	var slots []time.Duration
	for i := 0; i < 4; i++ {
		slot, err := l.wait(context.Background())
		if err != nil {
			t.Fatalf("wait() error = %v", err)
		}
		slots = append(slots, slot.Sub(clock.Now().Add(-clock.Elapsed())))
	}

	// The offsets must be 0, 500ms, 1s and 1.5s from the start.
	for i, want := range []time.Duration{
		0,
		500 * time.Millisecond,
		1000 * time.Millisecond,
		1500 * time.Millisecond,
	} {
		if slots[i] != want {
			t.Errorf("slot %d = %v, want %v", i, slots[i], want)
		}
	}
}

func TestRateLimiterIsSharedAcrossWorkers(t *testing.T) {
	// The rate belongs to the whole pool, not to one worker. Two workers
	// must not be able to start two attempts at the same moment.
	clock := NewFakeClock()
	l := newRateLimiter(2, clock)
	start := clock.Now()

	var mu sync.Mutex
	var slots []time.Duration

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slot, err := l.wait(context.Background())
			if err != nil {
				return
			}
			mu.Lock()
			slots = append(slots, slot.Sub(start))
			mu.Unlock()
		}()
	}
	wg.Wait()

	if len(slots) != 4 {
		t.Fatalf("slots = %d, want 4", len(slots))
	}

	// The four slots must be spread over three intervals of half a
	// second: 0, 500ms, 1000ms and 1500ms. The order in which the
	// workers claimed them does not matter.
	seen := map[time.Duration]bool{}
	for _, s := range slots {
		seen[s] = true
	}
	for _, want := range []time.Duration{
		0,
		500 * time.Millisecond,
		1000 * time.Millisecond,
		1500 * time.Millisecond,
	} {
		if !seen[want] {
			t.Errorf("no slot at %v; slots were %v", want, slots)
		}
	}
}

func TestRateLimiterWaitIsCancelable(t *testing.T) {
	// A canceled run must not sit through the whole rate-limit wait.
	clock := NewFakeClock()
	l := newRateLimiter(1, clock)

	// Take the first slot, so the next wait has to block.
	if _, err := l.wait(context.Background()); err != nil {
		t.Fatalf("wait() error = %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := l.wait(ctx); err == nil {
		t.Fatal("wait() = nil error, want the cancellation")
	}
}

func TestPoolRespectsRateLimit(t *testing.T) {
	// The pool must not start more attempts than the rate allows.
	clock := NewFakeClock()
	var starts atomic.Int64

	p, err := New(Options{
		Workers:     4,
		MaxAttempts: 1,
		RatePerSec:  2,
		Clock:       clock,
		Exec: func(ctx context.Context, t task.Task, attempt int) error {
			starts.Add(1)
			return nil
		},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	results, _, err := p.Run(context.Background(), makeTasks(8))
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	for range results {
	}

	if got := starts.Load(); got != 8 {
		t.Errorf("executions = %d, want 8", got)
	}

	// Eight tasks at two per second need eight slots, the last one three
	// and a half seconds after the first.
	slots := p.Slots()
	if len(slots) != 8 {
		t.Fatalf("slots = %d, want 8", len(slots))
	}
	if got := slots[len(slots)-1]; got != 3500*time.Millisecond {
		t.Errorf("last slot = %v, want 3.5s", got)
	}

	// Every slot must be exactly half a second after the previous one.
	for i := 1; i < len(slots); i++ {
		if got := slots[i] - slots[i-1]; got != 500*time.Millisecond {
			t.Errorf("gap between slot %d and %d = %v, want 500ms", i-1, i, got)
		}
	}
}

func TestPoolRateLimitAppliesToRetries(t *testing.T) {
	// A retry is another call to the target, so it is rate limited too.
	clock := NewFakeClock()
	var starts atomic.Int64

	p, err := New(Options{
		Workers:     1,
		MaxAttempts: 3,
		RatePerSec:  1,
		BaseBackoff: 0,
		Clock:       clock,
		Exec: func(ctx context.Context, t task.Task, attempt int) error {
			starts.Add(1)
			return errAlwaysFails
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

	if got := starts.Load(); got != 3 {
		t.Errorf("executions = %d, want 3", got)
	}

	// Three attempts at one per second: the slots are a second apart.
	slots := p.Slots()
	if len(slots) != 3 {
		t.Fatalf("slots = %d, want 3", len(slots))
	}
	if got := slots[len(slots)-1]; got != 2*time.Second {
		t.Errorf("last slot = %v, want 2s", got)
	}
}

func TestPoolWithoutRateLimitDoesNotWait(t *testing.T) {
	// The default is unlimited: the limiter must not slow the pool down.
	clock := NewFakeClock()
	p, err := New(Options{
		Workers:     4,
		MaxAttempts: 1,
		Clock:       clock,
		Exec:        succeedingExec(),
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	results, _, err := p.Run(context.Background(), makeTasks(8))
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	for range results {
	}

	if slots := p.Slots(); len(slots) != 0 {
		t.Errorf("slots = %v, want none", slots)
	}
}

func TestPoolCanceledDuringRateLimitWait(t *testing.T) {
	// A run that is canceled while a worker waits for the rate limit must
	// report the task as canceled rather than running it.
	clock := NewFakeClock()
	p, err := New(Options{
		Workers:     1,
		MaxAttempts: 1,
		RatePerSec:  1,
		Clock:       clock,
		Exec:        succeedingExec(),
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	ctx, cancelCtx := context.WithCancel(context.Background())
	results, _, err := p.Run(ctx, makeTasks(3))
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	cancelCtx()

	canceled := 0
	for res := range results {
		if res.Status == task.StatusCanceled {
			canceled++
		}
	}
	if canceled == 0 {
		t.Error("no task was reported as canceled, want the ones that waited")
	}
}
