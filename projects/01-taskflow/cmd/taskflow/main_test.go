package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chanchalvdev/go-lab/taskflow/internal/stats"
)

// writeTaskFile writes a task file into a temporary directory and returns
// its path.
func writeTaskFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tasks.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write task file: %v", err)
	}
	return path
}

// twoTasks is a small task list that always succeeds.
const twoTasks = `[
	{"id": "a", "kind": "compute", "duration_ms": 10},
	{"id": "b", "kind": "sleep", "duration_ms": 20}
]`

func TestRunWritesSummaryToStdout(t *testing.T) {
	path := writeTaskFile(t, twoTasks)

	var stdout, stderr bytes.Buffer
	code := run([]string{path}, &stdout, &stderr)

	if code != exitOK {
		t.Errorf("exit code = %d, want %d", code, exitOK)
	}
	if !strings.Contains(stdout.String(), "2 tasks") {
		t.Errorf("stdout = %q, want the summary", stdout.String())
	}
}

func TestRunWritesProgressToStderr(t *testing.T) {
	// The progress lines must not pollute stdout, because stdout may be
	// piped into jq. The summary on stdout is fine; what must not appear
	// there is the per-task progress.
	path := writeTaskFile(t, twoTasks)

	var stdout, stderr bytes.Buffer
	run([]string{path}, &stdout, &stderr)

	for _, id := range []string{"a", "b"} {
		if strings.Contains(stdout.String(), id+" ") {
			t.Errorf("stdout contains the progress line for %q: %q", id, stdout.String())
		}
	}
	if !strings.Contains(stderr.String(), "succeeded") {
		t.Errorf("stderr = %q, want the progress lines", stderr.String())
	}
}

func TestRunJSONOutput(t *testing.T) {
	path := writeTaskFile(t, twoTasks)

	var stdout, stderr bytes.Buffer
	code := run([]string{"-json", path}, &stdout, &stderr)

	if code != exitOK {
		t.Errorf("exit code = %d, want %d", code, exitOK)
	}

	var got struct {
		Summary struct {
			Total     int `json:"total"`
			Succeeded int `json:"succeeded"`
		} `json:"summary"`
		Results []struct {
			TaskID string `json:"task_id"`
			Status string `json:"status"`
		} `json:"results"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("stdout is not valid JSON: %v\n%s", err, stdout.String())
	}
	if got.Summary.Total != 2 {
		t.Errorf("total = %d, want 2", got.Summary.Total)
	}
	if len(got.Results) != 2 {
		t.Errorf("results = %d, want 2", len(got.Results))
	}
}

func TestRunWritesReportFile(t *testing.T) {
	path := writeTaskFile(t, twoTasks)
	reportPath := filepath.Join(t.TempDir(), "report.json")

	var stdout, stderr bytes.Buffer
	code := run([]string{"-report", reportPath, path}, &stdout, &stderr)

	if code != exitOK {
		t.Errorf("exit code = %d, want %d", code, exitOK)
	}

	data, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}

	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("the report file is not valid JSON: %v", err)
	}
	if _, ok := got["summary"]; !ok {
		t.Error("the report file has no summary")
	}
}

func TestRunFailsOnMissingFile(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"/nonexistent/tasks.json"}, &stdout, &stderr)

	if code != exitUsage {
		t.Errorf("exit code = %d, want %d", code, exitUsage)
	}
	if !strings.Contains(stderr.String(), "open task file") {
		t.Errorf("stderr = %q, want the open error", stderr.String())
	}
}

func TestRunFailsOnBadTaskFile(t *testing.T) {
	path := writeTaskFile(t, `[{"id": "a", "kind": "nope"}]`)

	var stdout, stderr bytes.Buffer
	code := run([]string{path}, &stdout, &stderr)

	if code != exitUsage {
		t.Errorf("exit code = %d, want %d", code, exitUsage)
	}
}

func TestRunFailsWithoutTaskFile(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{}, &stdout, &stderr)

	if code != exitUsage {
		t.Errorf("exit code = %d, want %d", code, exitUsage)
	}
	if !strings.Contains(stderr.String(), "usage") {
		t.Errorf("stderr = %q, want the usage message", stderr.String())
	}
}

func TestRunFailsOnTooManyArguments(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"a.json", "b.json"}, &stdout, &stderr)

	if code != exitUsage {
		t.Errorf("exit code = %d, want %d", code, exitUsage)
	}
}

func TestRunFailsOnUnknownFlag(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"-nope", "tasks.json"}, &stdout, &stderr)

	if code != exitUsage {
		t.Errorf("exit code = %d, want %d", code, exitUsage)
	}
}

func TestRunReportsFailedTasks(t *testing.T) {
	// A task that always fails must give the exit code that says so:
	// the run worked, but the work did not succeed.
	path := writeTaskFile(t, `[
		{"id": "ok", "kind": "compute", "duration_ms": 10},
		{"id": "bad", "kind": "compute", "duration_ms": 10, "might_fail": true}
	]`)

	var stdout, stderr bytes.Buffer
	// One attempt only, so the flaky task stays failed.
	code := run([]string{"-attempts", "1", path}, &stdout, &stderr)

	if code != exitFailed {
		t.Errorf("exit code = %d, want %d", code, exitFailed)
	}
}

func TestRunRetriesFlakyTask(t *testing.T) {
	// With the default number of attempts the flaky task succeeds.
	path := writeTaskFile(t, `[
		{"id": "flaky", "kind": "compute", "duration_ms": 10, "might_fail": true}
	]`)

	var stdout, stderr bytes.Buffer
	code := run([]string{path}, &stdout, &stderr)

	if code != exitOK {
		t.Errorf("exit code = %d, want %d", code, exitOK)
	}
	if !strings.Contains(stdout.String(), "1 succeeded") {
		t.Errorf("stdout = %q, want the task to have succeeded", stdout.String())
	}
}

func TestRunWithoutProgress(t *testing.T) {
	path := writeTaskFile(t, twoTasks)

	var stdout, stderr bytes.Buffer
	run([]string{"-progress=false", path}, &stdout, &stderr)

	if stderr.Len() != 0 {
		t.Errorf("stderr = %q, want it to be empty", stderr.String())
	}
}

func TestExitCodeFor(t *testing.T) {
	tests := []struct {
		name string
		s    stats.Snapshot
		want int
	}{
		{"all good", stats.Snapshot{Total: 3, Succeeded: 3}, exitOK},
		{"one failed", stats.Snapshot{Total: 3, Succeeded: 2, Failed: 1}, exitFailed},
		{"one timed out", stats.Snapshot{Total: 3, Succeeded: 2, TimedOut: 1}, exitFailed},
		{"one canceled", stats.Snapshot{Total: 3, Succeeded: 2, Canceled: 1}, exitFailed},
		{"nothing at all", stats.Snapshot{}, exitOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := exitCodeFor(tt.s)
			if got != tt.want {
				t.Errorf("exitCodeFor() = %d, want %d", got, tt.want)
			}
		})
	}
}
