// Command taskflow runs a JSON task list through a bounded, concurrent
// pipeline.
//
// This is the M3 version of the command: it loads a task file, runs it
// through the worker pool and prints one line per task. The flag
// handling, progress output, report writer and signal handling arrive in
// later milestones.
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/chanchalvdev/go-lab/taskflow/internal/runner"
	"github.com/chanchalvdev/go-lab/taskflow/internal/task"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "taskflow:", err)
		os.Exit(2)
	}
}

// run does the actual work and returns an error instead of exiting, so the
// CLI logic stays testable.
func run(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: taskflow <tasks.json>")
	}

	f, err := os.Open(args[0])
	if err != nil {
		return fmt.Errorf("open task file: %w", err)
	}
	defer f.Close()

	tasks, err := task.Parse(f)
	if err != nil {
		return fmt.Errorf("parse task file: %w", err)
	}

	pool, err := runner.New(runner.Options{
		Workers:     4,
		MaxAttempts: 3,
		BaseBackoff: 50 * time.Millisecond,
		MaxBackoff:  500 * time.Millisecond,
	})
	if err != nil {
		return fmt.Errorf("build pool: %w", err)
	}

	results, _, err := pool.Run(context.Background(), tasks)
	if err != nil {
		return fmt.Errorf("run tasks: %w", err)
	}

	fmt.Printf("running %d tasks on 4 workers\n", len(tasks))
	for res := range results {
		fmt.Printf("  %-18s %-10s attempts=%d duration=%v %s\n",
			res.TaskID, res.Status, res.Attempts, res.Duration, res.Err)
	}
	return nil
}
