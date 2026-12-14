package runner

import (
	"context"
	"strings"
	"testing"
	"time"
)

// The tests in this file cover the pool's configuration and its guards:
// the options it accepts, the ones it rejects, and the situations in which
// it refuses to start work.

func TestPoolRejectsInvalidOptions(t *testing.T) {
	tests := []struct {
		name string
		opts Options
	}{
		{"zero workers", Options{Workers: 0, MaxAttempts: 1}},
		{"negative workers", Options{Workers: -1, MaxAttempts: 1}},
		{"zero attempts", Options{Workers: 1, MaxAttempts: 0}},
		{"negative backoff", Options{Workers: 1, MaxAttempts: 1, BaseBackoff: -time.Second}},
		{"negative timeout", Options{Workers: 1, MaxAttempts: 1, TaskTimeout: -time.Second}},
		{"negative rate", Options{Workers: 1, MaxAttempts: 1, RatePerSec: -1}},
		{
			"base above max backoff",
			Options{Workers: 1, MaxAttempts: 1, BaseBackoff: time.Second, MaxBackoff: time.Millisecond},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := New(tt.opts); err == nil {
				t.Fatal("New() = nil error, want a validation error")
			}
		})
	}
}

func TestPoolAcceptsValidOptions(t *testing.T) {
	// The zero values for the optional settings must be accepted, so that
	// a caller who only cares about worker count is not forced to spell
	// out every knob.
	if _, err := New(Options{Workers: 1, MaxAttempts: 1}); err != nil {
		t.Fatalf("New() error = %v, want nil", err)
	}
}

func TestPoolErrorNamesTheBadOption(t *testing.T) {
	// The error must say which option was wrong, not just that something
	// was.
	_, err := New(Options{Workers: 0, MaxAttempts: 1})
	if err == nil {
		t.Fatal("New() = nil error, want an error")
	}
	if got := err.Error(); !strings.Contains(got, "workers") {
		t.Errorf("error = %q, want it to mention workers", got)
	}
}

func TestPoolRejectsEmptyTaskList(t *testing.T) {
	p, err := New(Options{Workers: 2, MaxAttempts: 1, Exec: succeedingExec()})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	if _, _, err := p.Run(context.Background(), nil); err == nil {
		t.Fatal("Run() = nil error, want an error for an empty task list")
	}
}

func TestPoolRejectsNilContext(t *testing.T) {
	p, err := New(Options{Workers: 2, MaxAttempts: 1, Exec: succeedingExec()})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	//nolint:staticcheck // deliberately passing a nil context to check the guard
	if _, _, err := p.Run(nil, makeTasks(1)); err == nil {
		t.Fatal("Run() = nil error, want an error for a nil context")
	}
}

func TestPoolRejectsAfterShutdown(t *testing.T) {
	// A shut-down pool must refuse new work rather than starting it and
	// leaving the caller to wonder why nothing happened.
	p, err := New(Options{Workers: 2, MaxAttempts: 1, Exec: succeedingExec()})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	p.Shutdown()

	_, _, err = p.Run(context.Background(), makeTasks(3))
	if err == nil {
		t.Fatal("Run() = nil error, want an error after Shutdown")
	}
}

func TestPoolShutdownIsIdempotent(t *testing.T) {
	// Shutting down twice must not panic: a double shutdown would take
	// the process down over a defensive call.
	p, err := New(Options{Workers: 2, MaxAttempts: 1, Exec: succeedingExec()})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	p.Shutdown()
	p.Shutdown()
}
