package runner

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/chanchalvdev/go-lab/taskflow/internal/task"
)

// The tests in this file cover the timing of the retry path: the backoff
// wait between the attempts, and what the reported duration covers.

func TestPoolWaitsBetweenAttempts(t *testing.T) {
	// The backoff wait must happen, and it must happen on the injected
	// clock so the test does not spend real time waiting.
	clock := NewFakeClock()
	p, err := New(Options{
		Workers:     1,
		MaxAttempts: 3,
		BaseBackoff: 100 * time.Millisecond,
		MaxBackoff:  time.Second,
		Clock:       clock,
		Rand:        func() float64 { return 0 },
		Exec: func(ctx context.Context, t task.Task, attempt int) error {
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

	// Two failures means two waits: 100ms before the second attempt and
	// 200ms before the third.
	slept := clock.Slept()
	if len(slept) != 2 {
		t.Fatalf("sleeps = %v, want 2", slept)
	}
	if slept[0] != 100*time.Millisecond {
		t.Errorf("first sleep = %v, want 100ms", slept[0])
	}
	if slept[1] != 200*time.Millisecond {
		t.Errorf("second sleep = %v, want 200ms", slept[1])
	}
}

func TestPoolDurationIncludesBackoff(t *testing.T) {
	// The reported duration must cover the backoff waits too: that is
	// the time the task actually took.
	clock := NewFakeClock()
	p, err := New(Options{
		Workers:     1,
		MaxAttempts: 3,
		BaseBackoff: 100 * time.Millisecond,
		MaxBackoff:  time.Second,
		Clock:       clock,
		Rand:        func() float64 { return 0 },
		Exec: func(ctx context.Context, t task.Task, attempt int) error {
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

	for res := range results {
		// 100ms + 200ms of backoff.
		if res.Duration != 300*time.Millisecond {
			t.Errorf("Duration = %v, want 300ms", res.Duration)
		}
	}
}

func TestPoolDoesNotBackoffAfterSuccess(t *testing.T) {
	// A task that works first time must not wait at all.
	clock := NewFakeClock()
	p, err := New(Options{
		Workers:     1,
		MaxAttempts: 3,
		BaseBackoff: 100 * time.Millisecond,
		Clock:       clock,
		Exec:        succeedingExec(),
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

	if slept := clock.Slept(); len(slept) != 0 {
		t.Errorf("sleeps = %v, want none", slept)
	}
}
