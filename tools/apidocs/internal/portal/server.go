package portal

import (
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"example.com/apidocs/internal/openapi"
)

// The templates, the stylesheet and the vendored Scalar bundle are
// compiled into the binary, so the portal works with no internet
// connection and no files on disk.
//
//go:embed templates/*.html ui/style.css ui/scalar/standalone.js
var templateFS embed.FS

// Server serves the documentation portal.
type Server struct {
	reg  *Registry
	tmpl *template.Template
	// scalar holds the vendored Scalar bundle.
	scalar []byte
}

// NewServer builds the portal server.
//
// The templates are parsed once, at startup, so a broken template is a
// startup failure rather than a 500 in the middle of a page.
func NewServer(reg *Registry) (*Server, error) {
	tmpl, err := template.ParseFS(templateFS, "templates/*.html")
	if err != nil {
		return nil, fmt.Errorf("parse templates: %w", err)
	}

	scalar, err := fs.ReadFile(templateFS, "ui/scalar/standalone.js")
	if err != nil {
		return nil, fmt.Errorf("read the Scalar bundle: %w", err)
	}

	return &Server{reg: reg, tmpl: tmpl, scalar: scalar}, nil
}

// Handler returns the HTTP handler for the portal.
//
// The routes are:
//
//	GET /                      the index of every project
//	GET /api/docs             the API reference (Scalar)
//	GET /api/docs/openapi.json the OpenAPI document
//	GET /api/docs/scalar.js   the vendored Scalar bundle
//	GET /projects/{id}/        one project: notes, readme and API
//	GET /projects/{id}/api     the Go API of one project
//	GET /api/projects.json     the registry as JSON
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.HandleFunc("GET /api/docs", s.handleDocs)
	mux.HandleFunc("GET /api/docs/", s.handleDocsAsset)
	mux.HandleFunc("GET /api/projects.json", s.handleProjectsJSON)
	mux.HandleFunc("GET /projects/{id}/", s.handleProject)
	mux.HandleFunc("GET /projects/{id}", s.handleProject)
	mux.Handle("GET /static/", http.StripPrefix("/static/", s.staticHandler()))

	return logRequests(mux)
}

// staticHandler serves the stylesheet.
//
// Only the stylesheet is exposed here. The Scalar bundle has its own
// route, because it is served with a long cache lifetime and it is not
// a static asset of the portal.
func (s *Server) staticHandler() http.Handler {
	css, err := templateFS.ReadFile("ui/style.css")
	if err != nil {
		return http.NotFoundHandler()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		_, _ = w.Write(css)
	})
}

// handleIndex serves the list of every project.
func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	data := struct {
		pageData
		Root     string
		Projects []Project
	}{
		pageData: pageData{Title: "go-lab"},
		Root:     s.reg.Root,
		Projects: s.reg.Projects,
	}

	s.render(w, "index.html", data)
}

// handleProjectsJSON serves the registry as JSON.
func (s *Server) handleProjectsJSON(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := WriteJSON(w, s.reg.Projects); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// handleProject serves one project.
//
// The trailing path picks the page: the project overview, or its Go API.
func (s *Server) handleProject(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	project, ok := s.find(id)
	if !ok {
		http.NotFound(w, r)
		return
	}

	// The sub-page is the part after the project id.
	rest := strings.TrimPrefix(r.URL.Path, "/projects/"+id)
	rest = strings.Trim(rest, "/")

	switch rest {
	case "api":
		s.renderProjectAPI(w, project)
	case "":
		s.renderProject(w, project)
	default:
		http.NotFound(w, r)
	}
}

// renderProject serves the overview of one project.
func (s *Server) renderProject(w http.ResponseWriter, project Project) {
	dir := filepath.Join(s.reg.Root, project.Dir)

	data := struct {
		pageData
		Project Project
		Notes   string
		Readme  string
	}{
		pageData: pageData{Title: project.Title + " — go-lab"},
		Project:  project,
		Notes:    readMarkdown(filepath.Join(dir, "NOTES.md")),
		Readme:   readMarkdown(filepath.Join(dir, "README.md")),
	}

	s.render(w, "project.html", data)
}

// renderProjectAPI serves the Go API of one project.
func (s *Server) renderProjectAPI(w http.ResponseWriter, project Project) {
	dir := filepath.Join(s.reg.Root, project.Dir)

	type packageAPI struct {
		Package Package
		Docs    []openapi.SourceDoc
	}

	var apis []packageAPI
	for _, pkg := range project.Packages {
		docs, err := openapi.PackageDocs(filepath.Join(dir, pkg.Path))
		if err != nil {
			continue
		}
		apis = append(apis, packageAPI{Package: pkg, Docs: docs})
	}

	data := struct {
		pageData
		Project Project
		APIs    []packageAPI
	}{
		pageData: pageData{Title: project.Title + " API — go-lab"},
		Project:  project,
		APIs:     apis,
	}

	s.render(w, "api.html", data)
}

// handleDocs serves the Scalar API reference page.
//
// The page loads the vendored bundle, so it works with no internet
// connection at all.
func (s *Server) handleDocs(w http.ResponseWriter, r *http.Request) {
	data := struct {
		pageData
		SpecURL string
	}{
		pageData: pageData{Title: "API reference — go-lab"},
		SpecURL:  "/api/docs/openapi.json",
	}
	s.render(w, "docs.html", data)
}

// handleDocsAsset serves the OpenAPI document and the Scalar bundle.
func (s *Server) handleDocsAsset(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/api/docs/openapi.json":
		s.serveOpenAPI(w, r)
	case "/api/docs/scalar.js":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		// The bundle is versioned with the binary, so it can be cached
		// hard.
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		_, _ = w.Write(s.scalar)
	default:
		http.NotFound(w, r)
	}
}

// serveOpenAPI serves the generated OpenAPI document.
//
// The document is generated on the fly from the Go source of the projects
// that have an HTTP surface, so it always matches the code.
func (s *Server) serveOpenAPI(w http.ResponseWriter, r *http.Request) {
	doc, err := s.openAPI()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := WriteJSON(w, doc); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// openAPI builds the OpenAPI document for the whole lab.
//
// Every project with an HTTP surface contributes its schemas. The paths
// are filled in by the project that owns the server, because the routes
// are a property of the server rather than of the types.
func (s *Server) openAPI() (map[string]any, error) {
	schemas := map[string]any{}
	paths := map[string]any{}

	for _, project := range s.reg.Projects {
		if !project.HasCode {
			continue
		}

		dir := filepath.Join(s.reg.Root, project.Dir)
		for _, pkg := range project.Packages {
			doc, err := openapi.Generate(openapi.Options{
				Dir:        filepath.Join(dir, pkg.Path),
				ImportPath: project.Module + "/" + pkg.Path,
			})
			if err != nil {
				// A package that cannot be documented is skipped
				// rather than breaking the whole document.
				continue
			}

			comp, _ := doc["components"].(map[string]any)
			compSchemas, _ := comp["schemas"].(map[string]any)
			for name, schema := range compSchemas {
				schemas[pkg.Name+"."+name] = schema
			}

			compPaths, _ := doc["paths"].(map[string]any)
			for path, item := range compPaths {
				paths[path] = item
			}
		}
	}

	return map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":   "go-lab API reference",
			"version": "1.0.0",
			"description": "Generated from the Go source of the lab, so it cannot drift " +
				"from the code. The schemas come from the exported types; the routes are " +
				"added by the project that serves them.",
		},
		"paths":      paths,
		"components": map[string]any{"schemas": schemas},
	}, nil
}

// find looks a project up by id.
func (s *Server) find(id string) (Project, bool) {
	for _, p := range s.reg.Projects {
		if p.ID == id {
			return p, true
		}
	}
	return Project{}, false
}

// render writes a template to the response.
func (s *Server) render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.tmpl.ExecuteTemplate(w, name, data); err != nil {
		// The response has already started, so the only thing left is
		// to note the failure.
		fmt.Fprintf(os.Stderr, "apidocs: render %s: %v\n", name, err)
	}
}

// pageData is what every template receives.
//
// The shared layout needs a title, so every page passes one.
type pageData struct {
	// Title is the text of the browser tab.
	Title string
}

// logRequests logs one line per request.
//
// The log goes to stderr, so it never mixes with the JSON the portal
// serves.
func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(os.Stderr, "apidocs: %s %s\n", r.Method, r.URL.Path)
		next.ServeHTTP(w, r)
	})
}

// writeJSONString renders a value as a JSON string, for embedding in a
// page.
func writeJSONString(v any) template.JS {
	data, err := json.Marshal(v)
	if err != nil {
		return template.JS("null")
	}
	return template.JS(data)
}
