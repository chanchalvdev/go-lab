package task

import (
	"strings"
	"testing"
)

func TestParseValid(t *testing.T) {
	input := `[
		{"id": "t1", "kind": "compute", "duration_ms": 50},
		{"id": "t2", "kind": "sleep", "duration_ms": 200, "might_fail": true},
		{"id": "t3", "kind": "fetch", "duration_ms": 0}
	]`

	tasks, err := Parse(strings.NewReader(input))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if len(tasks) != 3 {
		t.Fatalf("len(tasks) = %d, want 3", len(tasks))
	}

	// Order must match the file: the report is read against the input.
	if tasks[0].ID != "t1" || tasks[1].ID != "t2" || tasks[2].ID != "t3" {
		t.Errorf("task ids = %q, %q, %q; want t1, t2, t3", tasks[0].ID, tasks[1].ID, tasks[2].ID)
	}
	if tasks[0].Kind != KindCompute {
		t.Errorf("tasks[0].Kind = %q, want %q", tasks[0].Kind, KindCompute)
	}
	if tasks[0].DurationMS != 50 {
		t.Errorf("tasks[0].DurationMS = %d, want 50", tasks[0].DurationMS)
	}
	if !tasks[1].MightFail {
		t.Error("tasks[1].MightFail = false, want true")
	}
	if tasks[2].MightFail {
		t.Error("tasks[2].MightFail = true, want false")
	}
	if tasks[2].DurationMS != 0 {
		t.Errorf("tasks[2].DurationMS = %d, want 0", tasks[2].DurationMS)
	}
}

func TestParseRejectsUnknownField(t *testing.T) {
	// A typo must fail loudly instead of being silently dropped, which
	// would turn a 500ms task into a 0ms one.
	input := `[{"id": "t1", "kind": "sleep", "duration_millis": 500}]`

	_, err := Parse(strings.NewReader(input))
	if err == nil {
		t.Fatal("Parse() = nil error, want unknown field error")
	}
	if !strings.Contains(err.Error(), "duration_millis") {
		t.Errorf("Parse() error = %q, want it to mention duration_millis", err)
	}
}

func TestParseRejectsBadJSON(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{"truncated array", `[{"id": "t1"`},
		{"not an array", `{"id": "t1"}`},
		{"empty input", ``},
		{"garbage", `not json at all`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Parse(strings.NewReader(tt.input)); err == nil {
				t.Fatal("Parse() = nil error, want a decode error")
			}
		})
	}
}

func TestParseRejectsEmptyList(t *testing.T) {
	_, err := Parse(strings.NewReader(`[]`))
	if err == nil {
		t.Fatal("Parse() = nil error, want empty list error")
	}
	if !strings.Contains(err.Error(), "empty") {
		t.Errorf("Parse() error = %q, want it to mention the list being empty", err)
	}
}

func TestParseRejectsInvalidTask(t *testing.T) {
	// One bad task rejects the whole file: running half a configuration
	// hides the mistake that caused it.
	input := `[
		{"id": "t1", "kind": "compute", "duration_ms": 50},
		{"id": "", "kind": "compute", "duration_ms": 50}
	]`

	_, err := Parse(strings.NewReader(input))
	if err == nil {
		t.Fatal("Parse() = nil error, want validation error")
	}
	if !strings.Contains(err.Error(), "id must not be empty") {
		t.Errorf("Parse() error = %q, want it to mention the empty id", err)
	}
}

func TestParseRejectsDuplicateIDs(t *testing.T) {
	input := `[
		{"id": "t1", "kind": "compute", "duration_ms": 50},
		{"id": "t1", "kind": "sleep", "duration_ms": 50}
	]`

	_, err := Parse(strings.NewReader(input))
	if err == nil {
		t.Fatal("Parse() = nil error, want duplicate id error")
	}
	if !strings.Contains(err.Error(), "duplicate id") {
		t.Errorf("Parse() error = %q, want it to mention the duplicate id", err)
	}
}

func TestParseRejectsTrailingData(t *testing.T) {
	// Two concatenated lists would silently lose the second one.
	input := `[{"id": "t1", "kind": "compute", "duration_ms": 50}][{"id": "t2", "kind": "sleep"}]`

	if _, err := Parse(strings.NewReader(input)); err == nil {
		t.Fatal("Parse() = nil error, want trailing data error")
	}
}
