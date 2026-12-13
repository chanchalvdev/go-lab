package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Parse reads a JSON array of tasks from r.
//
// Unknown fields are rejected so that typos in a task file fail loudly. A
// misspelled "duration_ms" would otherwise be dropped in silence and turn
// the task into a zero duration one.
//
// The whole file is rejected if any single task is malformed. A partially
// valid file is a configuration error, and running half of it hides the
// mistake that caused it.
//
// The returned tasks keep the order of the file so the report can be read
// against the input.
func Parse(r io.Reader) ([]Task, error) {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()

	var tasks []Task
	if err := dec.Decode(&tasks); err != nil {
		return nil, fmt.Errorf("decode task list: %w", err)
	}
	if err := expectEOF(dec); err != nil {
		return nil, err
	}
	if len(tasks) == 0 {
		return nil, errors.New("task list is empty")
	}

	seen := make(map[string]struct{}, len(tasks))
	for i, t := range tasks {
		if err := t.Validate(); err != nil {
			return nil, fmt.Errorf("task %d (id %q): %w", i, t.ID, err)
		}
		if _, dup := seen[t.ID]; dup {
			return nil, fmt.Errorf("task %d: duplicate id %q", i, t.ID)
		}
		seen[t.ID] = struct{}{}
	}
	return tasks, nil
}

// expectEOF makes sure the input holds exactly one JSON value and nothing
// after it, so a file with two concatenated lists is rejected instead of
// silently losing the second one.
func expectEOF(dec *json.Decoder) error {
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("unexpected data after the task list")
		}
		return fmt.Errorf("decode task list: %w", err)
	}
	return nil
}
