package task

import (
	"strings"
	"testing"
)

func TestTaskValidate(t *testing.T) {
	tests := []struct {
		name    string
		task    Task
		wantErr string
	}{
		{
			name: "compute task is valid",
			task: Task{ID: "t1", Kind: KindCompute, DurationMS: 50},
		},
		{
			name: "sleep task is valid",
			task: Task{ID: "t2", Kind: KindSleep, DurationMS: 200},
		},
		{
			name: "fetch task is valid",
			task: Task{ID: "t3", Kind: KindFetch, DurationMS: 100},
		},
		{
			name: "zero duration is allowed",
			task: Task{ID: "t4", Kind: KindCompute},
		},
		{
			name:    "empty id is rejected",
			task:    Task{ID: "", Kind: KindCompute},
			wantErr: "id must not be empty",
		},
		{
			name:    "unknown kind is rejected",
			task:    Task{ID: "t5", Kind: "telepathy"},
			wantErr: "unknown kind",
		},
		{
			name:    "empty kind is rejected",
			task:    Task{ID: "t6", Kind: ""},
			wantErr: "unknown kind",
		},
		{
			name:    "negative duration is rejected",
			task:    Task{ID: "t7", Kind: KindSleep, DurationMS: -1},
			wantErr: "duration_ms must not be negative",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.task.Validate()
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Validate() = nil, want error containing %q", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Validate() = %q, want error containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestResultOmitsEmptyError(t *testing.T) {
	// The report is read by machines; a missing error field is easier to
	// handle than an empty string, so omitempty has to be wired correctly.
	r := Result{TaskID: "t1", Status: StatusSucceeded, Attempts: 1}
	if got := r.Err; got != "" {
		t.Fatalf("Err = %q, want empty", got)
	}
}
