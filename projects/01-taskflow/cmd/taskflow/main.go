// Command taskflow runs a JSON task list through a bounded, concurrent
// pipeline.
//
// This is the M1 version of the command: it loads a task file and prints
// what it parsed. The flag handling, progress output, report writer and
// signal handling arrive in later milestones.
package main

import (
	"fmt"
	"os"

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

	fmt.Printf("loaded %d tasks\n", len(tasks))
	for _, t := range tasks {
		fmt.Printf("  %-18s kind=%-8s duration=%dms might_fail=%t\n",
			t.ID, t.Kind, t.DurationMS, t.MightFail)
	}
	return nil
}
