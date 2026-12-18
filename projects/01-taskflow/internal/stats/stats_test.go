package stats

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/chanchalvdev/go-lab/taskflow/internal/task"
)

// sampleResults builds a set of results that covers every status.
func sampleResults() []task.Result {
	return []task.Result{
		{TaskID: "a", Status: task.StatusSucceeded, Attempts: 1, Duration: 100 * time.Millisecond},
		{TaskID: "b", Status: task.StatusSucceeded, Attempts: 3, Duration: 200 * time.Millisecond},
		{TaskID: "c", Status: task.StatusFailed, Attempts: 2, Duration: 50 * time.Millisecond},
		{TaskID: "d", Status: task.StatusTimedOut, Attempts: 1, Duration: 10 * time.Millisecond},
		{TaskID: "e", Status: task.StatusCanceled, Attempts: 0, Duration: 0},
		{TaskID: "f", Status: task.StatusSucceeded, Attempts: 1, Duration: 25 * time.Millisecond},
	}
}

func TestStatsCountsStatuses(t *testing.T) {
	a := New()
	for _, r := range sampleResults() {
		a.Add(r)
	}

	s := a.Snapshot()
	if s.Total != 6 {
		t.Errorf("Total = %d, want 6", s.Total)
	}
	if s.Succeeded != 3 {
		t.Errorf("Succeeded = %d, want 3", s.Succeeded)
	}
	if s.Failed != 1 {
		t.Errorf("Failed = %d, want 1", s.Failed)
	}
	if s.TimedOut != 1 {
		t.Errorf("TimedOut = %d, want 1", s.TimedOut)
	}
	if s.Canceled != 1 {
		t.Errorf("Canceled = %d, want 1", s.Canceled)
	}
}

func TestStatsCountsRetries(t *testing.T) {
	// Retried is the sum of attempts-1: how many extra attempts the run
	// made beyond the first try of each task.
	a := New()
	for _, r := range sampleResults() {
		a.Add(r)
	}

	s := a.Snapshot()
	// Attempt 3 contributes 2, attempt 2 contributes 1, the rest zero.
	if s.Retried != 3 {
		t.Errorf("Retried = %d, want 3", s.Retried)
	}
}

func TestStatsIgnoresRetriesForUnstartedTasks(t *testing.T) {
	// A task that never ran has no attempt. Counting attempts-1 for it
	// would report a retry that never happened.
	a := New()
	a.Add(task.Result{TaskID: "x", Status: task.StatusCanceled, Attempts: 0})

	if got := a.Snapshot().Retried; got != 0 {
		t.Errorf("Retried = %d, want 0", got)
	}
}

func TestStatsSumsSerialDuration(t *testing.T) {
	// The serial time is what the run would have taken with one worker.
	a := New()
	for _, r := range sampleResults() {
		a.Add(r)
	}

	want := 100*time.Millisecond + 200*time.Millisecond + 50*time.Millisecond +
		10*time.Millisecond + 25*time.Millisecond
	if got := a.Snapshot().Serial; got != want {
		t.Errorf("Serial = %v, want %v", got, want)
	}
}

func TestStatsEmptySnapshot(t *testing.T) {
	a := New()
	s := a.Snapshot()
	if s.Total != 0 || s.Succeeded != 0 || s.Retried != 0 {
		t.Errorf("Snapshot() = %+v, want all zero", s)
	}
}

func TestStatsMutexMatchesChannel(t *testing.T) {
	// The two implementations must agree exactly. They count with the
	// same function, so any difference would be in how the state is
	// shared, not in how it is counted.
	results := sampleResults()

	mutexAgg := New()
	channelAgg := NewChannel()
	defer channelAgg.Close()

	for _, r := range results {
		mutexAgg.Add(r)
		channelAgg.Add(r)
	}

	mutexAgg.SetWall(2 * time.Second)
	channelAgg.SetWall(2 * time.Second)

	got := mutexAgg.Snapshot()
	want := channelAgg.Snapshot()

	if got != want {
		t.Errorf("mutex snapshot = %+v, channel snapshot = %+v", got, want)
	}
}

func TestChannelAggregatorMatchesMutexUnderConcurrency(t *testing.T) {
	// The interesting comparison is under concurrency: many goroutines
	// adding at the same time. Both implementations must still agree.
	const (
		goroutines = 8
		perG       = 50
	)

	results := sampleResults()

	mutexAgg := New()
	channelAgg := NewChannel()
	defer channelAgg.Close()

	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < perG; i++ {
				r := results[i%len(results)]
				mutexAgg.Add(r)
				channelAgg.Add(r)
			}
		}()
	}
	wg.Wait()

	got := mutexAgg.Snapshot()
	want := channelAgg.Snapshot()

	if got != want {
		t.Errorf("mutex snapshot = %+v, channel snapshot = %+v", got, want)
	}
	if got.Total != goroutines*perG {
		t.Errorf("Total = %d, want %d", got.Total, goroutines*perG)
	}
}

func TestChannelAggregatorCloseIsIdempotent(t *testing.T) {
	// Closing twice must not panic: a defensive close is easy to write
	// twice by accident.
	c := NewChannel()
	c.Close()
	c.Close()
}

func TestStatsSnapshotIsACopy(t *testing.T) {
	// A snapshot must not change under the caller's feet when more
	// results arrive.
	a := New()
	a.Add(task.Result{TaskID: "a", Status: task.StatusSucceeded, Attempts: 1})

	s := a.Snapshot()
	a.Add(task.Result{TaskID: "b", Status: task.StatusSucceeded, Attempts: 1})

	if s.Total != 1 {
		t.Errorf("snapshot Total = %d, want 1 (the snapshot must not change)", s.Total)
	}
}

func TestStatsConcurrentAdds(t *testing.T) {
	// The mutex implementation must not lose a count when many
	// goroutines add at once.
	const (
		goroutines = 8
		perG       = 100
	)

	a := New()
	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < perG; i++ {
				a.Add(task.Result{
					TaskID:   fmt.Sprintf("t%d", i),
					Status:   task.StatusSucceeded,
					Attempts: 1,
					Duration: time.Millisecond,
				})
			}
		}()
	}
	wg.Wait()

	s := a.Snapshot()
	if s.Total != goroutines*perG {
		t.Errorf("Total = %d, want %d", s.Total, goroutines*perG)
	}
	if s.Serial != time.Duration(goroutines*perG)*time.Millisecond {
		t.Errorf("Serial = %v, want %v", s.Serial, time.Duration(goroutines*perG)*time.Millisecond)
	}
}
