package runner

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/chanchalvdev/go-lab/taskflow/internal/task"
)

// benchTasks is the size of one batch of tasks in the benchmarks.
//
// The batch size is fixed rather than tied to b.N. A benchmark that grows
// its workload with the iteration count measures the square of that
// count, not the thing it meant to measure: the run gets slower and
// slower and the reported number is meaningless.
const benchTasks = 1000

// BenchmarkPool measures the throughput of the pool at several worker
// counts.
//
// The tasks do no work: the benchmark is about the pool's own overhead,
// the queueing and the goroutine traffic, not about the tasks. The
// executor returns immediately, so the numbers show how many tasks the
// pool can push through per second.
//
// The benchmark is here to show the shape of the cost, not to prove a
// number. The absolute figure depends on the machine.
func BenchmarkPool(b *testing.B) {
	tasks := makeTasks(benchTasks)

	for _, workers := range []int{1, 2, 4, 8} {
		b.Run(fmt.Sprintf("workers=%d", workers), func(b *testing.B) {
			pool, err := New(Options{
				Workers:     workers,
				MaxAttempts: 1,
				Exec:        succeedingExec(),
			})
			if err != nil {
				b.Fatalf("New() error = %v", err)
			}

			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				results, _, err := pool.Run(context.Background(), tasks)
				if err != nil {
					b.Fatalf("Run() error = %v", err)
				}
				for range results {
				}
			}
		})
	}
}

// BenchmarkPoolWithRetries measures a pool where every task fails once
// and succeeds on the retry.
//
// It is the cost of the retry path: the extra attempt and the backoff
// wait, both of which are on the clock rather than on the wall clock
// here, so what is measured is the bookkeeping.
func BenchmarkPoolWithRetries(b *testing.B) {
	tasks := makeTasks(benchTasks)

	pool, err := New(Options{
		Workers:     4,
		MaxAttempts: 2,
		BaseBackoff: time.Millisecond,
		Clock:       NewFakeClock(),
		Exec: func(ctx context.Context, t task.Task, attempt int) error {
			if attempt == 1 {
				return errAlwaysFails
			}
			return nil
		},
	})
	if err != nil {
		b.Fatalf("New() error = %v", err)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		results, _, err := pool.Run(context.Background(), tasks)
		if err != nil {
			b.Fatalf("Run() error = %v", err)
		}
		for range results {
		}
	}
}
