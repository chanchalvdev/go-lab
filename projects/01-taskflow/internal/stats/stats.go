// Package stats aggregates the results of a run into a summary.
//
// The package ships two implementations behind one API:
//
//   - Aggregator (stats.go) guards its counters with a mutex. Every
//     result is added under the lock, and a snapshot is taken under the
//     same lock.
//   - ChannelAggregator (stats_channel.go) owns its state in a single
//     goroutine that receives the results on a channel.
//
// Both produce identical snapshots for the same results, and the test
// suite proves it. The comparison is the point: it shows two ways to
// share state between goroutines, and what each one costs.
//
// The mutex version is simpler and easier to reason about. The channel
// version has no lock at all, because the goroutine that owns the state
// is the only one that touches it.
package stats

import (
	"sync"
	"time"

	"github.com/chanchalvdev/go-lab/taskflow/internal/task"
)

// Snapshot is the summary of a run.
//
// It is a value, not a pointer: a snapshot is a moment in time, and
// copying it must not race with anything.
type Snapshot struct {
	// Total is the number of results that were added.
	Total int `json:"total"`
	// Succeeded is how many tasks succeeded.
	Succeeded int `json:"succeeded"`
	// Failed is how many tasks failed.
	Failed int `json:"failed"`
	// TimedOut is how many tasks hit their timeout.
	TimedOut int `json:"timed_out"`
	// Canceled is how many tasks were canceled.
	Canceled int `json:"canceled"`
	// Retried is the total number of extra attempts, that is the sum of
	// attempts-1 over every result.
	Retried int `json:"retried"`
	// Wall is how long the whole run took.
	Wall time.Duration `json:"wall_ns"`
	// Serial is the sum of the durations of every task. It is what the
	// run would have taken with a single worker, so the ratio of Wall to
	// Serial shows how much the concurrency bought.
	Serial time.Duration `json:"serial_ns"`
}

// Aggregator counts results under a mutex.
//
// It is the straightforward implementation: the mutex protects the
// counters, so any number of goroutines can add results at the same time.
type Aggregator struct {
	mu sync.Mutex
	s  Snapshot
}

// New returns an empty Aggregator.
func New() *Aggregator {
	return &Aggregator{}
}

// Add records one result.
//
// The lock is held for the whole update, so a snapshot taken at the same
// time never sees half of an update.
func (a *Aggregator) Add(r task.Result) {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.s = addTo(a.s, r)
}

// Snapshot returns the summary of everything added so far.
//
// The copy is taken under the lock, so the caller gets a consistent view
// even while results are still arriving.
func (a *Aggregator) Snapshot() Snapshot {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.s
}

// SetWall records how long the whole run took.
//
// The wall time is not a sum of the task durations: it is the time from
// the start of the run to the end, which is what the caller measures.
func (a *Aggregator) SetWall(d time.Duration) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.s.Wall = d
}
