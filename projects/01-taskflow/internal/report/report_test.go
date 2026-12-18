package report

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/chanchalvdev/go-lab/taskflow/internal/stats"
	"github.com/chanchalvdev/go-lab/taskflow/internal/task"
)

func TestReportWriteJSON(t *testing.T) {
	rep := Report{
		StartedAt:  time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC),
		FinishedAt: time.Date(2026, 1, 1, 12, 0, 5, 0, time.UTC),
		Summary: stats.Snapshot{
			Total:     2,
			Succeeded: 1,
			Failed:    1,
			Retried:   1,
			Wall:      5 * time.Second,
			Serial:    8 * time.Second,
		},
		Results: []task.Result{
			{TaskID: "a", Status: task.StatusSucceeded, Attempts: 1, Duration: time.Second},
			{TaskID: "b", Status: task.StatusFailed, Attempts: 2, Duration: 2 * time.Second, Err: "boom"},
		},
	}

	var buf bytes.Buffer
	if err := Write(&buf, rep); err != nil {
		t.Fatalf("Write() error = %v", err)
	}

	var got map[string]any
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("the report is not valid JSON: %v", err)
	}

	if _, ok := got["summary"]; !ok {
		t.Error("the report has no summary")
	}
	if _, ok := got["results"]; !ok {
		t.Error("the report has no results")
	}
	if _, ok := got["started_at"]; !ok {
		t.Error("the report has no started_at")
	}
	if _, ok := got["finished_at"]; !ok {
		t.Error("the report has no finished_at")
	}
}

func TestReportOmitsEmptyError(t *testing.T) {
	// A successful task has no error, so the field is left out rather
	// than written as an empty string.
	rep := Report{
		Results: []task.Result{
			{TaskID: "a", Status: task.StatusSucceeded, Attempts: 1},
		},
	}

	var buf bytes.Buffer
	if err := Write(&buf, rep); err != nil {
		t.Fatalf("Write() error = %v", err)
	}

	if strings.Contains(buf.String(), `"error"`) {
		t.Errorf("the report contains an error field for a successful task:\n%s", buf.String())
	}
}

func TestReportIncludesErrorForFailedTask(t *testing.T) {
	rep := Report{
		Results: []task.Result{
			{TaskID: "a", Status: task.StatusFailed, Attempts: 1, Err: "boom"},
		},
	}

	var buf bytes.Buffer
	if err := Write(&buf, rep); err != nil {
		t.Fatalf("Write() error = %v", err)
	}

	if !strings.Contains(buf.String(), "boom") {
		t.Errorf("the report does not contain the error text:\n%s", buf.String())
	}
}

func TestReportIsIndented(t *testing.T) {
	// The report is usually read by a person first, so it is indented.
	var buf bytes.Buffer
	if err := Write(&buf, Report{}); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if !strings.Contains(buf.String(), "\n  ") {
		t.Errorf("the report is not indented:\n%s", buf.String())
	}
}

func TestReportEmptyResults(t *testing.T) {
	// A run with no results still writes a valid report.
	var buf bytes.Buffer
	if err := Write(&buf, Report{}); err != nil {
		t.Fatalf("Write() error = %v", err)
	}

	var got Report
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("the report is not valid JSON: %v", err)
	}
}

func TestSummaryMentionsTheCounts(t *testing.T) {
	rep := Report{
		Summary: stats.Snapshot{
			Total:     5,
			Succeeded: 3,
			Failed:    1,
			TimedOut:  1,
			Retried:   2,
			Wall:      time.Second,
			Serial:    4 * time.Second,
		},
	}

	got := Summary(rep)
	for _, want := range []string{"5 tasks", "3 succeeded", "1 failed", "1 timed out", "2 retries"} {
		if !strings.Contains(got, want) {
			t.Errorf("Summary() = %q, want it to contain %q", got, want)
		}
	}
}
