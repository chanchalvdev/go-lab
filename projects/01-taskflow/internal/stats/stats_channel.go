package stats

import (
	"sync"
	"time"

	"github.com/chanchalvdev/go-lab/taskflow/internal/task"
)

// ChannelAggregator counts results in a goroutine that owns the state.
//
// The state is never touched by anyone else. The caller sends results on
// a channel and a single goroutine receives them, so there is no lock
// and no shared mutable state at all.
//
// The price is that the result is not available the instant it is sent:
// the goroutine has to pick it up first. A caller that needs an exact
// snapshot at a precise moment has to ask for it and wait for the answer.
//
// A mutex protects state, and lets many goroutines work at once. A
// channel hands the work to one goroutine, and needs no lock at all.
// Neither is faster in general; they fail in different ways.
type ChannelAggregator struct {
	add    chan task.Result
	wall   chan time.Duration
	snap   chan chan Snapshot
	stop   chan struct{}
	closed sync.Once
	done   chan struct{}
}

// NewChannel returns a ChannelAggregator and starts its goroutine.
//
// The goroutine runs until Close is called, so the aggregator must be
// closed even if it is never used.
func NewChannel() *ChannelAggregator {
	c := &ChannelAggregator{
		add:  make(chan task.Result),
		wall: make(chan time.Duration),
		snap: make(chan chan Snapshot),
		stop: make(chan struct{}),
		done: make(chan struct{}),
	}
	go c.run()
	return c
}

// run owns the state and processes the requests.
//
// Every field is read and written only here, which is why no lock is
// needed.
func (c *ChannelAggregator) run() {
	defer close(c.done)

	var s Snapshot

	for {
		select {
		case r := <-c.add:
			s = addTo(s, r)
		case d := <-c.wall:
			s.Wall = d
		case reply := <-c.snap:
			// The reply channel is buffered, so this send never blocks
			// and the goroutine cannot get stuck on a caller that went
			// away.
			reply <- s
		case <-c.stop:
			return
		}
	}
}

// Add sends one result to the owner goroutine.
//
// The send is blocking, which is the point: the caller waits until the
// result has actually been counted.
func (c *ChannelAggregator) Add(r task.Result) {
	c.add <- r
}

// SetWall records how long the whole run took.
func (c *ChannelAggregator) SetWall(d time.Duration) {
	c.wall <- d
}

// Snapshot returns the summary of everything added so far.
//
// It asks the owner goroutine for the current state and waits for the
// answer, so the snapshot is exact.
func (c *ChannelAggregator) Snapshot() Snapshot {
	reply := make(chan Snapshot, 1)
	c.snap <- reply
	return <-reply
}

// Close stops the owner goroutine.
//
// It is safe to call more than once.
func (c *ChannelAggregator) Close() {
	c.closed.Do(func() {
		close(c.stop)
	})
	<-c.done
}

// addTo returns the summary with one more result folded in.
//
// The counting rules live here rather than in the mutex implementation,
// so that both implementations count in exactly the same way. The mutex
// version calls this function under its lock.
func addTo(s Snapshot, r task.Result) Snapshot {
	s.Total++
	switch r.Status {
	case task.StatusSucceeded:
		s.Succeeded++
	case task.StatusFailed:
		s.Failed++
	case task.StatusTimedOut:
		s.TimedOut++
	case task.StatusCanceled:
		s.Canceled++
	}

	// A result with no attempt never ran, so it did not consume a
	// retry. Counting it would report retries that never happened.
	if r.Attempts > 1 {
		s.Retried += r.Attempts - 1
	}

	s.Serial += r.Duration
	return s
}
