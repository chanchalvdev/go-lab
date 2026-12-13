// Package task defines the unit of work that taskflow executes and the
// vocabulary used to describe how that work ended.
//
// The package is deliberately free of concurrency: it holds data plus the
// rules for deciding whether that data is valid. Everything that schedules,
// retries or times out lives in internal/runner.
package task

import (
	"errors"
	"fmt"
	"time"
)

// Status is the terminal state of a task.
//
// A task always ends in exactly one of these states. There is no "in
// progress" status because a Result is only ever produced once the task has
// reached a terminal state.
type Status string

const (
	// StatusSucceeded means the task ran to completion without error.
	StatusSucceeded Status = "succeeded"
	// StatusFailed means the task gave up after exhausting its attempts.
	StatusFailed Status = "failed"
	// StatusTimedOut means the task exceeded its per-task timeout.
	StatusTimedOut Status = "timed_out"
	// StatusCanceled means the task was interrupted before it finished.
	StatusCanceled Status = "canceled"
)

// Kind describes the work profile of a task.
//
// The kind does not change how a task is scheduled; it documents what the
// task represents so the progress output and the report stay readable.
type Kind string

const (
	// KindCompute is CPU bound work.
	KindCompute Kind = "compute"
	// KindSleep is a task that simply waits.
	KindSleep Kind = "sleep"
	// KindFetch is an outbound call that carries latency.
	KindFetch Kind = "fetch"
)

// Task is a single unit of work read from the input file.
//
// The JSON tags are the file format and therefore part of the CLI contract:
// renaming one is a breaking change to testdata and to every user's task
// file.
type Task struct {
	// ID identifies the task in the progress output and in the report.
	ID string `json:"id"`
	// Kind selects the work profile.
	Kind Kind `json:"kind"`
	// DurationMS is how long the task should take, in milliseconds.
	DurationMS int `json:"duration_ms"`
	// MightFail makes the task fail on its first attempt and succeed on the
	// retry. It is how the retry path gets exercised from the CLI.
	MightFail bool `json:"might_fail"`
}

// Validate reports whether the task is well formed.
//
// Validation happens before a task is ever scheduled. A malformed task is a
// configuration error rather than a runtime failure, so it must never be
// retried: retrying it would only produce the same error again.
func (t Task) Validate() error {
	if t.ID == "" {
		return errors.New("id must not be empty")
	}
	if !validKind(t.Kind) {
		return fmt.Errorf("unknown kind %q (want %q, %q or %q)", t.Kind, KindCompute, KindSleep, KindFetch)
	}
	if t.DurationMS < 0 {
		return fmt.Errorf("duration_ms must not be negative, got %d", t.DurationMS)
	}
	return nil
}

// validKind reports whether k is one of the kinds taskflow knows how to run.
func validKind(k Kind) bool {
	switch k {
	case KindCompute, KindSleep, KindFetch:
		return true
	default:
		return false
	}
}

// Result describes how a single task execution ended.
//
// Duration covers the whole execution, including every attempt and the
// backoff waits in between. It is stored as a time.Duration, which the JSON
// encoder writes as a plain integer number of nanoseconds; the field name
// duration_ns says so explicitly so nobody reads it as milliseconds.
type Result struct {
	// TaskID is the ID of the task this result belongs to.
	TaskID string `json:"task_id"`
	// Status is the terminal state of the task.
	Status Status `json:"status"`
	// Attempts is how many times the task was executed. A task that
	// succeeded first try has Attempts == 1.
	Attempts int `json:"attempts"`
	// Duration is the total time spent on the task.
	Duration time.Duration `json:"duration_ns"`
	// Err holds the failure text, empty when the task succeeded.
	Err string `json:"error,omitempty"`
}
