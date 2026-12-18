// Package portal serves the documentation for the whole lab.
//
// One port, one place to look. The portal indexes every project in the
// lab and, for each one, serves:
//
//   - the project's own notes and readme;
//   - its Go API documentation, rendered from the doc comments in the
//     source;
//   - an OpenAPI document, generated from the Go types, for the projects
//     that have an HTTP surface.
//
// The OpenAPI document is generated rather than written, so it cannot
// drift from the code it describes.
package portal

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Project describes one project in the lab.
type Project struct {
	// ID is the short name used in the URLs, for example "taskflow".
	ID string `json:"id"`
	// Title is the display name.
	Title string `json:"title"`
	// Number is the project's position in the learning order.
	Number int `json:"number"`
	// Level is how hard it is: "mid" or "advanced".
	Level string `json:"level"`
	// Summary is the one-line description.
	Summary string `json:"summary"`
	// Concepts lists the main things the project teaches.
	Concepts []string `json:"concepts"`
	// Dir is the project's directory, relative to the lab root.
	Dir string `json:"dir"`
	// Module is the module path from the go.mod file.
	Module string `json:"module"`
	// HasCode is false for a project that has not been started yet.
	HasCode bool `json:"has_code"`
	// Packages are the importable packages of the project, with their
	// paths relative to the project directory.
	Packages []Package `json:"packages"`
}

// Package is one Go package inside a project.
type Package struct {
	// Name is the package name.
	Name string `json:"name"`
	// Path is the path relative to the project directory.
	Path string `json:"path"`
	// Doc is the package documentation.
	Doc string `json:"doc"`
}

// Registry is the set of projects the portal serves.
type Registry struct {
	// Root is the lab root directory.
	Root string
	// Projects are all the projects, in learning order.
	Projects []Project
}

// Load reads the lab layout and builds the registry.
//
// The projects are discovered from the projects directory, so a new
// project shows up in the portal without any code change here.
func Load(root string) (*Registry, error) {
	entries, err := os.ReadDir(filepath.Join(root, "projects"))
	if err != nil {
		return nil, fmt.Errorf("read projects directory: %w", err)
	}

	reg := &Registry{Root: root}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		dir := filepath.Join(root, "projects", entry.Name())
		project, err := loadProject(dir, entry.Name())
		if err != nil {
			return nil, err
		}
		reg.Projects = append(reg.Projects, project)
	}

	sort.Slice(reg.Projects, func(i, j int) bool {
		return reg.Projects[i].Number < reg.Projects[j].Number
	})

	return reg, nil
}

// loadProject reads one project directory.
func loadProject(dir, entryName string) (Project, error) {
	number, id := splitEntryName(entryName)

	p := Project{
		ID:      id,
		Number:  number,
		Dir:     filepath.Join("projects", entryName),
		Title:   id,
		Summary: "",
		Level:   "mid",
	}

	// The module path comes from the go.mod file.
	if data, err := os.ReadFile(filepath.Join(dir, "go.mod")); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if after, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
				p.Module = strings.TrimSpace(after)
				break
			}
		}
	}

	// The notes hold the summary, the level and the concepts. They are
	// written by hand, so they are the right source for the parts that
	// cannot be derived from the code.
	notes := readMarkdown(filepath.Join(dir, "NOTES.md"))
	p.Summary, p.Level, p.Concepts = parseNotes(notes)

	p.HasCode = hasGoFiles(dir)
	if p.HasCode {
		p.Packages = findPackages(dir)
	}

	return p, nil
}

// splitEntryName splits "01-taskflow" into its number and its name.
func splitEntryName(entry string) (int, string) {
	prefix, name, found := strings.Cut(entry, "-")
	if !found {
		return 0, entry
	}

	n := 0
	for _, r := range prefix {
		if r < '0' || r > '9' {
			return 0, entry
		}
		n = n*10 + int(r-'0')
	}
	return n, name
}

// readMarkdown reads a markdown file and returns its text.
//
// A missing file is not an error: a project that has no notes yet still
// appears in the portal.
func readMarkdown(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

// parseNotes pulls the summary, the level and the concepts out of the
// notes.
//
// The notes have a stable shape — a "Status:" line, a "Level:" line and
// a "Concepts taught" table — so they can be read without a markdown
// parser.
func parseNotes(notes string) (summary, level string, concepts []string) {
	level = "mid"
	inTable := false

	for _, line := range strings.Split(notes, "\n") {
		trimmed := strings.TrimSpace(line)

		// The level is written as "**Level:** mid" or "Level: mid".
		if after, ok := cutMarker(trimmed, "Level:"); ok {
			level = strings.Trim(strings.TrimSpace(after), "*")
			continue
		}

		// The concepts are the rows of the "Concepts taught" table. The
		// first column is the concept, the second is where it lives.
		if strings.Contains(trimmed, "|") && strings.Contains(trimmed, "Concept") {
			inTable = true
			continue
		}
		if inTable {
			if !strings.Contains(trimmed, "|") {
				break
			}
			if concept := tableFirstCell(trimmed); concept != "" {
				concepts = append(concepts, concept)
			}
		}
	}

	return summary, level, concepts
}

// cutMarker cuts a line at a marker, ignoring a leading bold marker.
func cutMarker(line, marker string) (string, bool) {
	trimmed := strings.TrimLeft(line, "*")
	if after, ok := strings.CutPrefix(trimmed, marker); ok {
		return after, true
	}
	return "", false
}

// tableFirstCell returns the first cell of a markdown table row.
func tableFirstCell(row string) string {
	parts := strings.Split(row, "|")
	if len(parts) < 2 {
		return ""
	}
	cell := strings.TrimSpace(parts[1])
	if cell == "" || cell == "---" || strings.HasPrefix(cell, "---") {
		return ""
	}
	return cell
}

// hasGoFiles reports whether a directory holds any Go source.
func hasGoFiles(dir string) bool {
	found := false
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), ".go") {
			found = true
		}
		return nil
	})
	return found
}

// findPackages lists the packages of a project.
//
// The packages are the directories that hold Go files. The main
// packages are included, because the command line interface of a
// project is part of its API.
func findPackages(dir string) []Package {
	var packages []Package

	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			return nil
		}

		// The testdata directory holds fixtures, not code.
		if d.Name() == "testdata" {
			return filepath.SkipDir
		}

		hasGo := false
		entries, _ := os.ReadDir(path)
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".go") {
				hasGo = true
				break
			}
		}
		if !hasGo {
			return nil
		}

		rel, _ := filepath.Rel(dir, path)
		name := filepath.Base(path)
		if rel == "." {
			name = filepath.Base(dir)
		}

		packages = append(packages, Package{
			Name: name,
			Path: filepath.ToSlash(rel),
			Doc:  packageDoc(path),
		})
		return nil
	})

	sort.Slice(packages, func(i, j int) bool {
		return packages[i].Path < packages[j].Path
	})
	return packages
}

// packageDoc reads the package documentation of a directory.
//
// The doc comment is the one immediately before the package clause.
func packageDoc(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		if strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}

		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}

		text := string(data)
		idx := strings.Index(text, "\npackage ")
		if idx < 0 {
			continue
		}
		head := text[:idx]

		// The doc comment is the last block of // lines before the
		// package clause.
		var lines []string
		for _, line := range strings.Split(head, "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				continue
			}
			if strings.HasPrefix(trimmed, "//") {
				lines = append(lines, strings.TrimSpace(strings.TrimPrefix(trimmed, "//")))
				continue
			}
			// A non-comment line ends the doc block.
			lines = nil
		}
		if len(lines) > 0 {
			return strings.Join(lines, "\n")
		}
	}
	return ""
}

// WriteJSON writes a value as indented JSON.
func WriteJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
