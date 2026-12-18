// Command taskflow runs a JSON task list through a bounded, concurrent
// pipeline.
//
// It reads a JSON list of tasks, runs them on a pool of workers with
// per-task timeouts, retries with backoff and an optional rate limit,
// and writes a JSON report.
//
// The report goes to stdout so it can be piped into jq, and the progress
// lines go to stderr so they never pollute the output.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/chanchalvdev/go-lab/taskflow/internal/report"
	"github.com/chanchalvdev/go-lab/taskflow/internal/runner"
	"github.com/chanchalvdev/go-lab/taskflow/internal/stats"
	"github.com/chanchalvdev/go-lab/taskflow/internal/task"
)

// Exit codes.
//
// The distinction matters to a script: 2 means taskflow itself was used
// wrongly, 1 means it was used correctly and some tasks did not succeed.
const (
	exitOK      = 0
	exitFailed  = 1
	exitUsage   = 2
	exitStopped = 130
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// config holds everything the command line can set.
type config struct {
	workers    int
	attempts   int
	timeout    time.Duration
	rate       int
	backoff    time.Duration
	maxBackoff time.Duration
	reportPath string
	progress   bool
	jsonOut    bool
}

// run does the work and returns the exit code.
//
// The streams are parameters rather than the os.Stdout and os.Stderr
// globals, so the CLI can be tested without capturing the process
// output.
func run(args []string, stdout, stderr io.Writer) int {
	cfg, path, err := parseFlags(args, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		fmt.Fprintln(stderr, "taskflow:", err)
		return exitUsage
	}

	tasks, err := loadTasks(path)
	if err != nil {
		fmt.Fprintln(stderr, "taskflow:", err)
		return exitUsage
	}

	rep, exitCode, err := execute(cfg, tasks, stdout, stderr)
	if err != nil {
		fmt.Fprintln(stderr, "taskflow:", err)
		return exitUsage
	}

	if err := writeOutput(cfg, rep, stdout); err != nil {
		fmt.Fprintln(stderr, "taskflow:", err)
		return exitUsage
	}
	return exitCode
}

// parseFlags reads the command line.
//
// The flag set writes its usage to stderr, so the help text never lands
// in the report on stdout.
func parseFlags(args []string, stderr io.Writer) (config, string, error) {
	var cfg config

	fs := flag.NewFlagSet("taskflow", flag.ContinueOnError)
	fs.SetOutput(stderr)

	fs.IntVar(&cfg.workers, "workers", 4, "worker goroutines")
	fs.IntVar(&cfg.attempts, "attempts", 3, "max attempts per task")
	fs.DurationVar(&cfg.timeout, "timeout", 2*time.Second, "per-task timeout, e.g. 500ms")
	fs.IntVar(&cfg.rate, "rate", 0, "max task starts per second (0 = unlimited)")
	fs.DurationVar(&cfg.backoff, "backoff", 100*time.Millisecond, "base retry backoff")
	fs.DurationVar(&cfg.maxBackoff, "max-backoff", 2*time.Second, "maximum retry backoff")
	fs.StringVar(&cfg.reportPath, "report", "", "write the JSON report to this file instead of stdout")
	fs.BoolVar(&cfg.progress, "progress", true, "show progress on stderr")
	fs.BoolVar(&cfg.jsonOut, "json", false, "print the JSON report on stdout")

	if err := fs.Parse(args); err != nil {
		return cfg, "", err
	}

	rest := fs.Args()
	if len(rest) != 1 {
		return cfg, "", errors.New("usage: taskflow [flags] <tasks.json>")
	}
	return cfg, rest[0], nil
}

// loadTasks reads and parses the task file.
func loadTasks(path string) ([]task.Task, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open task file: %w", err)
	}
	defer f.Close()

	tasks, err := task.Parse(f)
	if err != nil {
		return nil, fmt.Errorf("parse task file: %w", err)
	}
	return tasks, nil
}

// execute runs the tasks and builds the report.
//
// It returns the exit code as well, because the code depends on the
// outcome of the run and not on whether it succeeded technically.
func execute(cfg config, tasks []task.Task, stdout, stderr io.Writer) (report.Report, int, error) {
	// The signal context is what makes Ctrl-C graceful: the first
	// interrupt asks the pool to stop taking on new work, and the
	// in-flight tasks are allowed to finish.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := runner.New(runner.Options{
		Workers:     cfg.workers,
		MaxAttempts: cfg.attempts,
		BaseBackoff: cfg.backoff,
		MaxBackoff:  cfg.maxBackoff,
		TaskTimeout: cfg.timeout,
		RatePerSec:  cfg.rate,
	})
	if err != nil {
		return report.Report{}, exitUsage, fmt.Errorf("build pool: %w", err)
	}

	started := time.Now()
	results, cancel, err := pool.Run(ctx, tasks)
	if err != nil {
		return report.Report{}, exitUsage, fmt.Errorf("run tasks: %w", err)
	}

	agg := stats.New()
	var collected []task.Result

	for res := range results {
		agg.Add(res)
		collected = append(collected, res)
		if cfg.progress {
			fmt.Fprintf(stderr, "%-18s %-10s attempts=%d %v\n",
				res.TaskID, res.Status, res.Attempts, res.Duration)
		}
	}

	wall := time.Since(started)
	agg.SetWall(wall)

	rep := report.Report{
		StartedAt:  started,
		FinishedAt: started.Add(wall),
		Summary:    agg.Snapshot(),
		Results:    collected,
	}

	// A canceled run is reported as canceled, not as a failure: the user
	// asked for it, so it is not an error.
	if ctx.Err() != nil {
		cancel()
		return rep, exitStopped, nil
	}

	return rep, exitCodeFor(rep.Summary), nil
}

// exitCodeFor turns the summary into an exit code.
//
// Every task succeeded is 0, anything else is 1.
func exitCodeFor(s stats.Snapshot) int {
	if s.Failed == 0 && s.TimedOut == 0 && s.Canceled == 0 {
		return exitOK
	}
	return exitFailed
}

// writeOutput writes the report where the flags asked for it.
//
// With -report the file gets the JSON. Without it the JSON goes to
// stdout, unless -json was not given, in which case only the human
// summary is printed.
func writeOutput(cfg config, rep report.Report, stdout io.Writer) error {
	if cfg.reportPath != "" {
		f, err := os.Create(cfg.reportPath)
		if err != nil {
			return fmt.Errorf("create report file: %w", err)
		}
		defer f.Close()

		if err := report.Write(f, rep); err != nil {
			return err
		}
		return nil
	}

	if cfg.jsonOut {
		return report.Write(stdout, rep)
	}

	fmt.Fprintln(stdout, report.Summary(rep))
	return nil
}
