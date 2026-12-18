# apidocs — the documentation portal

One port for the whole lab: the guide and notes of every project, the Go
API of every package, and an OpenAPI reference for the projects that
have an HTTP surface.

The OpenAPI document is **generated from the Go source**, so it cannot
drift from the code it describes. The Scalar viewer is **vendored into
the binary**, so the portal works with no internet connection at all.

---

## Run it

```bash
cd tools/apidocs
GOWORK=off go run ./cmd/apidocs -root ../.. -addr localhost:8080
```

Or from the lab root:

```bash
make apidocs                    # serves on localhost:8080
make apidocs APIDOCS_ADDR=:9000 # serves on another port
make apidocs-build              # builds bin/apidocs
```

Then open <http://localhost:8080>.

`GOWORK=off` is needed because the tool is its own module. The lab's
`go.work` has to stay identical on every branch, so the tools are
deliberately outside the workspace.

### Run it in the background (macOS)

`make apidocs` runs in the foreground and stops when you stop it. To
have it up whenever the machine is on, install it as a `launchd`
service:

```bash
make apidocs-install     # builds, installs and starts it
make apidocs-uninstall   # stops it and removes the agent
```

That writes a `launchd` agent into `~/Library/LaunchAgents/`. It starts
at login, restarts the portal if it dies, and is not tied to any
terminal session — which matters, because a server started from a
terminal dies with the terminal.

The agent's path is rewritten to point at this checkout, so it has to be
reinstalled after moving the repository.

To check on it:

```bash
launchctl list | grep apidocs
curl -s -o /dev/null -w "%{http_code}\n" http://localhost:8080/
tail -f /tmp/go-lab-apidocs.log
```

---

## The routes

| Route | What it serves |
|---|---|
| `/` | every project, with its concepts and links |
| `/projects/{id}/` | one project: its notes, its readme, its packages |
| `/projects/{id}/api` | the Go API of one project, from the doc comments |
| `/api/docs` | the API reference, rendered by Scalar |
| `/api/docs/openapi.json` | the generated OpenAPI document |
| `/api/docs/scalar.js` | the vendored Scalar bundle |
| `/api/projects.json` | the project registry as JSON |
| `/static/style.css` | the stylesheet |

The projects are discovered from the `projects/` directory, so a new
project appears in the portal with no code change here.

---

## How the OpenAPI document is made

**Code-first, with the standard library only.**

The generator reads the Go source with `go/ast` and `go/types` and
turns the exported types into JSON Schema. It uses
`importer.ForCompiler(fset, "source", nil)`, which type-checks from
source: nothing is executed, no binary is built, and the package's own
imports are resolved.

The mapping follows the `encoding/json` contract, because that is what
actually decides the wire format:

| Go | JSON Schema |
|---|---|
| `int`, `int64`, `uint`… | `integer` |
| `float32`, `float64` | `number` |
| `string` | `string` |
| `bool` | `boolean` |
| `[]T` | `array` of T |
| `map[K]V` | `object` with `additionalProperties` |
| `struct` | `object` |
| `time.Time` | `string` with `format: date-time` |
| `any` | anything |

**The JSON name comes from the struct tag**, not the Go field name,
because the tag is what decides the wire format. A field tagged `json:"-"`
is left out entirely, and a field tagged `json:",omitempty"` is not
marked required.

**OpenAPI 3.1** is used because its Schema Object *is* JSON Schema
2020-12. That is what makes the mapping above straightforward, instead
of the reduced vocabulary of 3.0.

### Why the document cannot lie

A hand-written `openapi.yaml` is a second source of truth. Rename a
field, forget the YAML, and the documentation describes an API that does
not exist — and nothing fails.

Here the schema *is* the Go type. The only things a human writes are the
doc comments, which are the documentation Go readers expect anyway.

### What the generator does not do

The **paths** are not generated. Which routes exist is a property of the
server, not of the types, so the project that owns the server fills them
in. The schemas are generated for every project; the paths appear as
each project adds them.

---

## Why Scalar

| Renderer | OpenAPI 3.1 | Try-it console | Offline | Licence |
|---|---|---|---|---|
| **Scalar** | full | yes, a full client | yes, vendored | MIT |
| Swagger UI | partial | yes | with vendoring | Apache-2.0 |
| Redoc CE | yes | no | with vendoring | MIT |
| Stoplight Elements | yes | yes | with vendoring | MIT |

Scalar was chosen because it is the strongest of the open-source
renderers: full OpenAPI 3.1 support, a real API client built in, modern
theming, and it works from a single script tag.

The other Go tools for this — `godoclive`, `stdocs`, `gota`, `apispec` —
all need either extra dependencies or are pre-1.0. This one needs
**nothing beyond the standard library**.

### Vendoring

The bundle is committed at
`internal/portal/ui/scalar/standalone.js` (4.7MB, MIT, Scalar
`@scalar/api-reference@1.89.0`) and embedded with `//go:embed`.

That is the same approach P2's dashboard takes: no npm, no
`node_modules`, no build step, and the documentation still works on a
plane. The licence is committed next to it.

The bundle is served with `Cache-Control: immutable`, because it only
changes when the version is bumped.

---

## Layout

```
tools/apidocs/
├── go.mod                    its own module, outside go.work
├── cmd/apidocs/main.go       flags, the server, graceful shutdown
└── internal/
    ├── openapi/
    │   ├── generator.go      the type checker and the document
    │   ├── schema.go         the Go type → JSON Schema mapping
    │   ├── docs.go           the doc comments → API pages
    │   └── *_test.go
    └── portal/
        ├── registry.go       finding the projects, reading the notes
        ├── server.go         the routes
        ├── templates/        the HTML
        ├── ui/style.css      the stylesheet
        ├── ui/scalar/        the vendored bundle and its licence
        └── *_test.go
```

---

## Tests

```bash
cd tools/apidocs
GOWORK=off go test ./... -race
```

The tests cover the parts that are easy to get wrong:

- the JSON field names come from the struct tags;
- an ignored field is left out;
- `omitempty` fields are not required;
- a nested type is referenced and the reference points at a component
  that exists;
- a type registered twice gets the same name;
- the doc comments are extracted, and an unexported declaration and a
  method on an unexported type are left out;
- every route serves what it should, and an unknown project is a 404;
- the OpenAPI document is valid JSON and declares version 3.1;
- the docs page points at the **vendored** bundle and at no CDN.

---

## Where to look when something breaks

| Symptom | Look at |
|---|---|
| a field has the wrong name in the schema | `internal/openapi/schema.go`, the tag reading |
| a type is missing from the document | `internal/openapi/generator.go`, `targets` |
| a reference points at nothing | `internal/openapi/schema.go`, `register` |
| the portal shows no projects | `internal/portal/registry.go`, `Load` |
| the page is empty | `internal/portal/server.go`, `render` |
