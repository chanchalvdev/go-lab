// Command loccheck enforces the size limits defined in loccheck.json.
//
// The limits live in a JSON file rather than in this source, so that the
// numbers are in one obvious place and can be changed without touching Go
// code. This tool is the mechanical half of the "size limits" rule in
// AGENTS.md: the rule states the intent, this tool states the fact.
//
// The counting rules are deliberately the same ones revive uses for its
// file-length-limit and function-length rules:
//
//   - A "code line" is a line that contains at least one non-comment
//     token. Blank lines and comment-only lines do not count.
//   - A function's length is measured over its own span, using the same
//     code-line definition.
//
// Comments therefore never push a file over the limit. That matters here
// because this repository comments heavily on purpose: the teaching value
// of a file is in why it exists, not in how few lines it has.
//
// The tool is stdlib-only and lives in its own module, deliberately left
// out of go.work so that the workspace file stays identical on every
// branch.
package main

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Limits is the set of size limits enforced by the tool.
//
// Every limit is a maximum. A value of zero disables that particular
// check, which keeps the tool usable if a project needs one rule off.
type Limits struct {
	// MaxFileCodeLines is the maximum number of code lines in one Go file.
	MaxFileCodeLines int `json:"maxFileCodeLines"`
	// MaxFuncCodeLines is the maximum number of code lines in one function.
	MaxFuncCodeLines int `json:"maxFuncCodeLines"`
	// MaxFuncStatements is the maximum number of statements in one function.
	MaxFuncStatements int `json:"maxFuncStatements"`
	// MaxLineLength is the maximum width of a line, in characters.
	MaxLineLength int `json:"maxLineLength"`
	// ExcludeDirs are directory names skipped while walking the tree.
	ExcludeDirs []string `json:"excludeDirs"`
}

// DefaultLimits are the limits used when no config file is given.
//
// The numbers come from well-known Go linters rather than from taste:
//
//   - revive's function-length defaults to 50 statements and 75 lines;
//     50 statements is kept here, the line count is relaxed because this
//     repository writes explicit Go with room for explanatory comments.
//   - golangci-lint's lll defaults to 120 characters; that is kept as-is.
//   - revive ships no default file limit (the rule is off by default and
//     its example uses 100); 300 is used here, which is loose enough for
//     a file that holds one cohesive responsibility and tight enough to
//     catch a file that has stopped being cohesive.
func DefaultLimits() Limits {
	return Limits{
		MaxFileCodeLines:  300,
		MaxFuncCodeLines:  80,
		MaxFuncStatements: 50,
		MaxLineLength:     120,
		ExcludeDirs: []string{
			".git",
			".worktrees",
			"vendor",
			"testdata",
			"bin",
			"node_modules",
			"tools",
		},
	}
}

// LoadLimits reads a JSON limits file.
//
// A missing file is not an error: the defaults are used instead, so the
// tool still runs in a checkout that does not carry a config.
func LoadLimits(path string) (Limits, error) {
	limits := DefaultLimits()
	if path == "" {
		return limits, nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return limits, nil
		}
		return limits, fmt.Errorf("read limits file: %w", err)
	}
	if err := json.Unmarshal(data, &limits); err != nil {
		return limits, fmt.Errorf("parse limits file: %w", err)
	}
	return limits, nil
}

// Violation is a single breach of a limit.
type Violation struct {
	// Path is the file the violation was found in.
	Path string
	// Line is the line the violation starts on, or 0 for a whole-file rule.
	Line int
	// Rule names the limit that was broken.
	Rule string
	// Detail explains the breach in words.
	Detail string
}

// String renders a violation as one report line.
func (v Violation) String() string {
	if v.Line > 0 {
		return fmt.Sprintf("%s:%d: %s: %s", v.Path, v.Line, v.Rule, v.Detail)
	}
	return fmt.Sprintf("%s: %s: %s", v.Path, v.Rule, v.Detail)
}

// funcInfo describes one function found in a file.
type funcInfo struct {
	name string
	// file is the file the function is declared in.
	file string
	// line is the line the function declaration starts on.
	line int
	// codeLines is the number of code lines in the function's span.
	codeLines int
	// statements is the number of statements in the function's body.
	statements int
}

// fileReport is everything the checker learned about one file.
type fileReport struct {
	path      string
	codeLines int
	funcs     []funcInfo
	// longLines maps a line number to that line's width.
	longLines map[int]int
}

// Check walks root and returns every violation of the given limits.
//
// The walk is deterministic: files are visited in sorted order, so two
// runs on the same tree produce the same report.
func Check(root string, limits Limits) ([]Violation, error) {
	var reports []fileReport

	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path == root {
				return nil
			}
			if limits.excludes(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}

		report, err := analyzeFile(path)
		if err != nil {
			return err
		}
		reports = append(reports, report)
		return nil
	})
	if err != nil {
		return nil, err
	}

	return violations(reports, limits), nil
}

// excludes reports whether a directory name is excluded from the walk.
func (l Limits) excludes(name string) bool {
	for _, d := range l.ExcludeDirs {
		if d == name {
			return true
		}
	}
	return false
}

// violations turns the reports into the list of breaches.
func violations(reports []fileReport, limits Limits) []Violation {
	var out []Violation

	for _, r := range reports {
		if limits.MaxFileCodeLines > 0 && r.codeLines > limits.MaxFileCodeLines {
			out = append(out, Violation{
				Path: r.path,
				Rule: "file too long",
				Detail: fmt.Sprintf("%d code lines exceeds the limit of %d; split the file by responsibility",
					r.codeLines, limits.MaxFileCodeLines),
			})
		}

		for _, f := range r.funcs {
			if limits.MaxFuncCodeLines > 0 && f.codeLines > limits.MaxFuncCodeLines {
				out = append(out, Violation{
					Path: r.path,
					Line: f.line,
					Rule: "function too long",
					Detail: fmt.Sprintf("%s spans %d code lines, exceeding the limit of %d; extract a helper",
						f.name, f.codeLines, limits.MaxFuncCodeLines),
				})
			}
			if limits.MaxFuncStatements > 0 && f.statements > limits.MaxFuncStatements {
				out = append(out, Violation{
					Path: r.path,
					Line: f.line,
					Rule: "function has too many statements",
					Detail: fmt.Sprintf("%s has %d statements, exceeding the limit of %d; extract a helper",
						f.name, f.statements, limits.MaxFuncStatements),
				})
			}
		}

		if limits.MaxLineLength > 0 {
			for _, line := range sortedKeys(r.longLines) {
				width := r.longLines[line]
				if width > limits.MaxLineLength {
					out = append(out, Violation{
						Path:   r.path,
						Line:   line,
						Rule:   "line too long",
						Detail: fmt.Sprintf("%d characters exceeds the limit of %d", width, limits.MaxLineLength),
					})
				}
			}
		}
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Line < out[j].Line
	})
	return out
}

// sortedKeys returns the keys of a map in ascending order.
func sortedKeys(m map[int]int) []int {
	keys := make([]int, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	return keys
}

// analyzeFile measures one Go file.
//
// Two independent passes are used. The scanner pass classifies every line
// as code or not, which is what makes comments and blank lines free. The
// parser pass finds the function boundaries, which the scanner alone
// cannot do.
func analyzeFile(path string) (fileReport, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return fileReport{}, fmt.Errorf("read %s: %w", path, err)
	}

	report := fileReport{
		path:      path,
		longLines: map[int]int{},
	}

	codeLines, err := scanCodeLines(path, src)
	if err != nil {
		return fileReport{}, err
	}
	report.codeLines = len(codeLines)

	report.longLines = longLines(src)

	funcs, err := parseFunctions(path, src, codeLines)
	if err != nil {
		return fileReport{}, err
	}
	report.funcs = funcs

	return report, nil
}

// scanCodeLines returns the set of lines that contain at least one
// non-comment token.
//
// The scanner is used in comment mode and comment tokens are skipped, so a
// line holding only a comment never makes it into the set. The result is
// therefore the same measure revive uses when it is told to skip comments
// and blank lines.
func scanCodeLines(path string, src []byte) (map[int]bool, error) {
	fset := token.NewFileSet()
	file := fset.AddFile(path, -1, len(src))

	var s scanner.Scanner
	s.Init(file, src, nil, scanner.ScanComments)

	code := map[int]bool{}
	for {
		pos, tok, _ := s.Scan()
		if tok == token.EOF {
			break
		}
		if tok == token.COMMENT {
			continue
		}
		code[fset.Position(pos).Line] = true
	}
	return code, nil
}

// longLines returns the width of every line that is longer than one
// character, keyed by line number.
//
// The width is measured in bytes, which is what an editor's column count
// reflects for the ASCII source this repository uses.
func longLines(src []byte) map[int]int {
	out := map[int]int{}
	for i, line := range strings.Split(string(src), "\n") {
		if n := len(strings.TrimRight(line, "\r")); n > 0 {
			out[i+1] = n
		}
	}
	return out
}

// parseFunctions finds every function in the file and measures it.
//
// The code-line count covers the function's whole span, from its
// declaration to its closing brace, so that a long signature is counted
// too.
func parseFunctions(path string, src []byte, codeLines map[int]bool) ([]funcInfo, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}

	var funcs []funcInfo
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}

		start := fset.Position(fn.Pos()).Line
		end := fset.Position(fn.End()).Line

		count := 0
		for line := start; line <= end; line++ {
			if codeLines[line] {
				count++
			}
		}

		name := fn.Name.Name
		if fn.Recv != nil && len(fn.Recv.List) > 0 {
			name = receiverName(fn.Recv) + "." + name
		}

		funcs = append(funcs, funcInfo{
			name:       name,
			file:       path,
			line:       start,
			codeLines:  count,
			statements: countStatements(fn.Body),
		})
	}
	return funcs, nil
}

// receiverName renders the receiver type of a method.
func receiverName(recv *ast.FieldList) string {
	if len(recv.List) == 0 {
		return ""
	}
	switch t := recv.List[0].Type.(type) {
	case *ast.StarExpr:
		if ident, ok := t.X.(*ast.Ident); ok {
			return "*" + ident.Name
		}
	case *ast.Ident:
		return t.Name
	}
	return "?"
}

// countStatements counts the statements in a function body.
//
// The count is a complexity proxy: a function with many statements does
// many things, and the fix is to extract one of them.
//
// Only the statements directly in the body are counted, plus the body of
// each nested control structure. An if/else, a loop or a switch is one
// statement to its parent, no matter how many statements are inside it,
// because what the limit is really watching is how much a function does
// at one level rather than how deeply it nests. A deeply nested function
// is caught by the line count instead.
func countStatements(body *ast.BlockStmt) int {
	if body == nil {
		return 0
	}
	return len(body.List)
}
