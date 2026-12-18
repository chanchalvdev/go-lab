// Package report writes the result of a run as JSON.
//
// The report is the machine-readable output of taskflow: a summary of the
// run and the result of every task. It is written as JSON so that it can
// piped into jq, read by a script, or stored and compared later.
package report

import (
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/chanchalvdev/go-lab/taskflow/internal/stats"
	"github.com/chanchalvdev/go-lab/taskflow/internal/task"
)

// Report is the whole output of one run.
type Report struct {
	// StartedAt is when the run began.
	StartedAt time.Time `json:"started_at"`
	// FinishedAt is when the run ended.
	FinishedAt time.Time `json:"finished_at"`
	// Summary is the aggregated view of the run.
	Summary stats.Snapshot `json:"summary"`
	// Results holds the outcome of every task, in the order the results
	// arrived.
	Results []task.Result `json:"results"`
}

// Write writes the report as JSON.
//
// The output is indented, because a report is usually read by a person
// first and by a machine second.
func Write(w io.Writer, rep Report) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")

	if err := enc.Encode(rep); err != nil {
		return fmt.Errorf("write report: %w", err)
	}
	return nil
}

// Summary is a short human-readable summary of a run.
//
// It is written to stderr, where the progress lines go, so that the
// report on stdout stays pure JSON and can be piped.
func Summary(rep Report) string {
	s := rep.Summary

	return fmt.Sprintf(
		"%d tasks: %d succeeded, %d failed, %d timed out, %d canceled, %d retries | wall %v, serial %v",
		s.Total, s.Succeeded, s.Failed, s.TimedOut, s.Canceled, s.Retried,
		s.Wall, s.Serial,
	)
}
