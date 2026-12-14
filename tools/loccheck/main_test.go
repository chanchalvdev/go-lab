package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeFile creates a file with the given content inside dir.
func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

func TestCountCodeLinesExcludesCommentsAndBlanks(t *testing.T) {
	// The whole point of the counting rule: this repository comments
	// heavily on purpose, and comments must never push a file over a limit.
	src := `package p

// A doc comment.

func F() {
	// An inner comment.
	a := 1

	/* A block
	   comment. */
	b := 2
	_ = a
	_ = b
}
`
	dir := t.TempDir()
	path := writeFile(t, dir, "p.go", src)

	code, err := scanCodeLines(path, []byte(src))
	if err != nil {
		t.Fatalf("scanCodeLines() error = %v", err)
	}

	// package, func, two assignments, two uses, closing brace.
	if len(code) != 7 {
		t.Fatalf("code lines = %d, want 7", len(code))
	}
	// The comment-only lines are 3 (doc comment), 6 (inner comment) and
	// 9-10 (the block comment). Lines 11 and 12 are real code.
	for _, line := range []int{3, 6, 9, 10} {
		if code[line] {
			t.Errorf("line %d counted as code, want it skipped", line)
		}
	}
	for _, line := range []int{1, 5, 7, 11, 12, 13, 14} {
		if !code[line] {
			t.Errorf("line %d not counted as code, want it counted", line)
		}
	}
}

func TestCountStatementsCountsOnlyTopLevel(t *testing.T) {
	// A deeply nested function is caught by the line count; this count
	// watches how much a function does at one level.
	src := `package p

func F() {
	a := 1
	b := 2
	if a > 0 {
		c := 3
		d := 4
		e := 5
	}
	_ = b
}
`
	dir := t.TempDir()
	path := writeFile(t, dir, "p.go", src)

	funcs, err := parseFunctions(path, []byte(src), map[int]bool{})
	if err != nil {
		t.Fatalf("parseFunctions() error = %v", err)
	}
	if len(funcs) != 1 {
		t.Fatalf("functions = %d, want 1", len(funcs))
	}
	// a, b, the if statement, and the use of b.
	if funcs[0].statements != 4 {
		t.Fatalf("statements = %d, want 4", funcs[0].statements)
	}
}

func TestCheckReportsFileTooLong(t *testing.T) {
	dir := t.TempDir()
	var b strings.Builder
	b.WriteString("package p\n")
	for i := 0; i < 40; i++ {
		b.WriteString("func F")
		b.WriteString(strings.Repeat("x", 1))
		b.WriteString("() {}\n")
	}
	writeFile(t, dir, "p.go", b.String())

	limits := Limits{MaxFileCodeLines: 10, MaxFuncCodeLines: 80, MaxFuncStatements: 50, MaxLineLength: 120}
	violations, err := Check(dir, limits)
	if err != nil {
		t.Fatalf("Check() error = %v", err)
	}

	found := false
	for _, v := range violations {
		if v.Rule == "file too long" {
			found = true
		}
	}
	if !found {
		t.Fatalf("violations = %v, want a file-too-long violation", violations)
	}
}

func TestCheckReportsLongLine(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "p.go", "package p\n\nvar X = \""+strings.Repeat("a", 200)+"\"\n")

	limits := Limits{MaxFileCodeLines: 300, MaxFuncCodeLines: 80, MaxFuncStatements: 50, MaxLineLength: 120}
	violations, err := Check(dir, limits)
	if err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	if len(violations) != 1 {
		t.Fatalf("violations = %d, want 1", len(violations))
	}
	if violations[0].Rule != "line too long" {
		t.Fatalf("rule = %q, want %q", violations[0].Rule, "line too long")
	}
}

func TestCheckSkipsExcludedDirectories(t *testing.T) {
	dir := t.TempDir()
	vendor := filepath.Join(dir, "vendor")
	if err := os.MkdirAll(vendor, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFile(t, vendor, "p.go", "package p\n\nvar X = \""+strings.Repeat("a", 200)+"\"\n")

	limits := DefaultLimits()
	violations, err := Check(dir, limits)
	if err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("violations = %v, want none (vendor is excluded)", violations)
	}
}

func TestCheckPassesCleanDirectory(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "p.go", "package p\n\nfunc F() int {\n\treturn 1\n}\n")

	violations, err := Check(dir, DefaultLimits())
	if err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("violations = %v, want none", violations)
	}
}

func TestDefaultLimitsAreSane(t *testing.T) {
	l := DefaultLimits()
	if l.MaxFileCodeLines <= 0 || l.MaxFuncCodeLines <= 0 || l.MaxFuncStatements <= 0 || l.MaxLineLength <= 0 {
		t.Fatalf("DefaultLimits() = %+v, want all limits positive", l)
	}
	if !l.excludes("vendor") || !l.excludes(".git") {
		t.Error("DefaultLimits() must exclude vendor and .git")
	}
	if l.excludes("projects") {
		t.Error("DefaultLimits() must not exclude projects")
	}
}
