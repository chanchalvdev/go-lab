package runner

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

// The tests in this file cover the retry policy: the backoff schedule, the
// permanent errors that must not be retried, and the errors that must.

func TestBackoffTable(t *testing.T) {
	// The schedule has to be exact, so the jitter is switched off here.
	// A separate test covers the jitter bounds.
	tests := []struct {
		name    string
		base    time.Duration
		max     time.Duration
		attempt int
		want    time.Duration
	}{
		{"first retry is the base delay", 100 * time.Millisecond, time.Second, 1, 100 * time.Millisecond},
		{"second retry doubles", 100 * time.Millisecond, time.Second, 2, 200 * time.Millisecond},
		{"third retry quadruples", 100 * time.Millisecond, time.Second, 3, 400 * time.Millisecond},
		{"fourth retry is eight times the base", 100 * time.Millisecond, time.Second, 4, 800 * time.Millisecond},
		{"the delay is capped", 100 * time.Millisecond, time.Second, 5, time.Second},
		{"the cap holds for later attempts", 100 * time.Millisecond, time.Second, 20, time.Second},
		{"attempt zero is treated as the first", 100 * time.Millisecond, time.Second, 0, 100 * time.Millisecond},
		{"a negative attempt is treated as the first", 100 * time.Millisecond, time.Second, -3, 100 * time.Millisecond},
		{"a zero base means no wait", 0, time.Second, 3, 0},
		{"no cap means the delay keeps growing", 100 * time.Millisecond, 0, 3, 400 * time.Millisecond},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Backoff(tt.base, tt.max, tt.attempt, 0, 0)
			if got != tt.want {
				t.Errorf("Backoff(%v, %v, %d) = %v, want %v",
					tt.base, tt.max, tt.attempt, got, tt.want)
			}
		})
	}
}

func TestBackoffJitterStaysInBounds(t *testing.T) {
	// The jitter may add up to jitterFactor of the delay, and never more.
	const (
		base   = 100 * time.Millisecond
		jitter = 0.25
	)

	for _, rand := range []float64{0, 0.25, 0.5, 0.75, 1} {
		got := Backoff(base, time.Second, 1, jitter, rand)
		low := base
		high := time.Duration(float64(base) * (1 + jitter))

		if got < low || got > high {
			t.Errorf("Backoff with rand=%v = %v, want between %v and %v", rand, got, low, high)
		}
	}
}

func TestBackoffJitterIsZeroWhenRandIsZero(t *testing.T) {
	// A rand of zero means no jitter, which is what makes the table test
	// above deterministic.
	got := Backoff(100*time.Millisecond, time.Second, 1, 0.25, 0)
	if got != 100*time.Millisecond {
		t.Errorf("Backoff() = %v, want 100ms", got)
	}
}

func TestBackoffDoesNotOverflow(t *testing.T) {
	// A huge attempt count must not wrap the duration around into a
	// negative value, which would turn a long wait into no wait.
	got := Backoff(time.Second, 0, 1000, 0, 0)
	if got <= 0 {
		t.Errorf("Backoff() = %v, want a positive duration", got)
	}
}

func TestPermanentErrorIsRecognized(t *testing.T) {
	base := errors.New("bad input")

	if !IsPermanent(Permanent(base)) {
		t.Error("IsPermanent(Permanent(err)) = false, want true")
	}
	if IsPermanent(base) {
		t.Error("IsPermanent(err) = true, want false")
	}
	if IsPermanent(nil) {
		t.Error("IsPermanent(nil) = true, want false")
	}
}

func TestPermanentErrorUnwraps(t *testing.T) {
	// The original error must stay reachable through the wrapper.
	base := errors.New("bad input")
	wrapped := fmt.Errorf("while doing the thing: %w", Permanent(base))

	if !errors.Is(wrapped, base) {
		t.Error("errors.Is() = false, want the original error to be found")
	}
	if got := wrapped.Error(); got == "" {
		t.Error("Error() is empty")
	}
}

func TestPermanentNilStaysNil(t *testing.T) {
	// Marking a nil error must not invent one.
	if got := Permanent(nil); got != nil {
		t.Errorf("Permanent(nil) = %v, want nil", got)
	}
}

func TestDescribeErrorLabelsPermanentFailures(t *testing.T) {
	// A permanent failure should say so: the reason it was permanent is
	// usually the interesting part of the report.
	got := describeError(Permanent(errors.New("bad input")))
	if got == "" {
		t.Fatal("describeError() is empty")
	}
	if !contains(got, "permanent") {
		t.Errorf("describeError() = %q, want it to mention permanent", got)
	}

	plain := describeError(errors.New("transient blip"))
	if contains(plain, "permanent") {
		t.Errorf("describeError() = %q, want it to stay plain", plain)
	}
}

// contains reports whether s contains sub.
func contains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

// indexOf returns the index of sub in s, or -1.
func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
