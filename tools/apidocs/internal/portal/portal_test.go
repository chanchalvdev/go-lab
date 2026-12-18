package portal

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// makeLab builds a small lab with two projects: one with code and one
// without.
func makeLab(t *testing.T) string {
	t.Helper()
	root := t.TempDir()

	// A project with code.
	withCode := filepath.Join(root, "projects", "01-example")
	if err := os.MkdirAll(filepath.Join(withCode, "internal", "widget"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFile(t, filepath.Join(withCode, "go.mod"), "module example.com/example\n\ngo 1.27\n")
	writeFile(t, filepath.Join(withCode, "NOTES.md"), `# Example

**Branch:** `+"`p1-example`"+` · **Level:** mid · **Status:** design brief.

## Concepts taught

| Concept | Where it lives |
|---|---|
| goroutines | `+"`pool.go`"+` |
| channels | `+"`pool.go`"+` |
`)
	writeFile(t, filepath.Join(withCode, "internal", "widget", "widget.go"), `// Package widget does something.
//
// The second paragraph.
package widget

// Widget is a thing.
type Widget struct {
	ID   int64  `+"`json:\"id\"`"+`
	Name string `+"`json:\"name\"`"+`
}

// Do does the thing.
func Do() error { return nil }
`)

	// A project with no code yet.
	planned := filepath.Join(root, "projects", "02-planned")
	if err := os.MkdirAll(planned, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFile(t, filepath.Join(planned, "go.mod"), "module example.com/planned\n\ngo 1.27\n")
	writeFile(t, filepath.Join(planned, "NOTES.md"), "# Planned\n\n**Level:** advanced\n")

	return root
}

// writeFile writes a file, creating the directory.
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// newTestServer builds a portal over a test lab.
func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()

	reg, err := Load(makeLab(t))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	server, err := NewServer(reg)
	if err != nil {
		t.Fatalf("NewServer() error = %v", err)
	}

	ts := httptest.NewServer(server.Handler())
	t.Cleanup(ts.Close)
	return ts
}

// get fetches a path and returns the status and the body.
func get(t *testing.T, ts *httptest.Server, path string) (int, string) {
	t.Helper()

	resp, err := ts.Client().Get(ts.URL + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()

	var b bytes.Buffer
	if _, err := b.ReadFrom(resp.Body); err != nil {
		t.Fatalf("read body: %v", err)
	}
	return resp.StatusCode, b.String()
}

func TestIndexListsEveryProject(t *testing.T) {
	ts := newTestServer(t)

	status, body := get(t, ts, "/")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}

	for _, want := range []string{"example", "planned"} {
		if !strings.Contains(body, want) {
			t.Errorf("the index does not mention %q", want)
		}
	}
}

func TestProjectPageShowsTheNotes(t *testing.T) {
	ts := newTestServer(t)

	status, body := get(t, ts, "/projects/example/")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if !strings.Contains(body, "Concepts taught") {
		t.Error("the project page does not show the notes")
	}
}

func TestProjectPageListsThePackages(t *testing.T) {
	ts := newTestServer(t)

	_, body := get(t, ts, "/projects/example/")
	if !strings.Contains(body, "widget") {
		t.Error("the project page does not list the package")
	}
}

func TestProjectAPIPageShowsTheDeclarations(t *testing.T) {
	ts := newTestServer(t)

	status, body := get(t, ts, "/projects/example/api")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	for _, want := range []string{"package widget", "Widget", "Do does the thing"} {
		if !strings.Contains(body, want) {
			t.Errorf("the API page does not contain %q", want)
		}
	}
}

func TestPlannedProjectStillHasAPage(t *testing.T) {
	// A project that has not been started yet still appears, with its
	// notes. It must not be a broken link.
	ts := newTestServer(t)

	status, body := get(t, ts, "/projects/planned/")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if !strings.Contains(body, "planned") {
		t.Error("the project page does not mention the project")
	}
}

func TestUnknownProjectIsNotFound(t *testing.T) {
	ts := newTestServer(t)

	status, _ := get(t, ts, "/projects/nope/")
	if status != http.StatusNotFound {
		t.Errorf("status = %d, want 404", status)
	}
}

func TestOpenAPIDocumentIsValid(t *testing.T) {
	ts := newTestServer(t)

	status, body := get(t, ts, "/api/docs/openapi.json")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}

	var doc map[string]any
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatalf("the document is not valid JSON: %v", err)
	}
	if doc["openapi"] != "3.1.0" {
		t.Errorf("openapi = %v, want 3.1.0", doc["openapi"])
	}
}

func TestOpenAPIHasTheSchemasOfTheCode(t *testing.T) {
	ts := newTestServer(t)

	_, body := get(t, ts, "/api/docs/openapi.json")

	var doc struct {
		Components struct {
			Schemas map[string]any `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatalf("the document is not valid JSON: %v", err)
	}

	if _, ok := doc.Components.Schemas["widget.Widget"]; !ok {
		t.Errorf("the document has no Widget schema: %v", doc.Components.Schemas)
	}
}

func TestDocsPageLoadsTheVendoredBundle(t *testing.T) {
	// The bundle is vendored, so the page must point at the local copy
	// and not at a CDN.
	ts := newTestServer(t)

	_, body := get(t, ts, "/api/docs")
	if !strings.Contains(body, "/api/docs/scalar.js") {
		t.Error("the docs page does not load the vendored bundle")
	}
	if strings.Contains(body, "cdn.") {
		t.Error("the docs page loads something from a CDN, want the vendored bundle")
	}
}

func TestScalarBundleIsServed(t *testing.T) {
	ts := newTestServer(t)

	status, body := get(t, ts, "/api/docs/scalar.js")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if !strings.Contains(body, "createApiReference") {
		t.Error("the served file is not the Scalar bundle")
	}
}

func TestStylesheetIsServed(t *testing.T) {
	ts := newTestServer(t)

	status, body := get(t, ts, "/static/style.css")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if !strings.Contains(body, ".topbar") {
		t.Error("the served file is not the stylesheet")
	}
}

func TestProjectsJSON(t *testing.T) {
	ts := newTestServer(t)

	status, body := get(t, ts, "/api/projects.json")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}

	var projects []Project
	if err := json.Unmarshal([]byte(body), &projects); err != nil {
		t.Fatalf("the response is not valid JSON: %v", err)
	}
	if len(projects) != 2 {
		t.Errorf("projects = %d, want 2", len(projects))
	}
}

func TestRegistryFindsTheProjectsInOrder(t *testing.T) {
	reg, err := Load(makeLab(t))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if len(reg.Projects) != 2 {
		t.Fatalf("projects = %d, want 2", len(reg.Projects))
	}
	if reg.Projects[0].ID != "example" {
		t.Errorf("the first project is %q, want example", reg.Projects[0].ID)
	}
	if reg.Projects[0].Number != 1 {
		t.Errorf("the first project has number %d, want 1", reg.Projects[0].Number)
	}
	if !reg.Projects[0].HasCode {
		t.Error("the first project has no code, want HasCode")
	}
	if reg.Projects[1].HasCode {
		t.Error("the second project has code, want HasCode false")
	}
}

func TestRegistryReadsTheConcepts(t *testing.T) {
	reg, err := Load(makeLab(t))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	concepts := reg.Projects[0].Concepts
	if len(concepts) != 2 {
		t.Fatalf("concepts = %v, want 2", concepts)
	}
	if concepts[0] != "goroutines" {
		t.Errorf("the first concept is %q, want goroutines", concepts[0])
	}
}

func TestRegistryReadsTheModulePath(t *testing.T) {
	reg, err := Load(makeLab(t))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if got := reg.Projects[0].Module; got != "example.com/example" {
		t.Errorf("module = %q, want example.com/example", got)
	}
}
