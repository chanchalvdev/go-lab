package openapi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writePackage writes a small Go package into a temporary directory and
// returns its path.
func writePackage(t *testing.T, source string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "p.go"), []byte(source), 0o600); err != nil {
		t.Fatalf("write package: %v", err)
	}
	return dir
}

// generate runs the generator over a package and returns the document.
func generate(t *testing.T, source string) map[string]any {
	t.Helper()
	dir := writePackage(t, source)

	doc, err := Generate(Options{Dir: dir, ImportPath: "example.com/p"})
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	return doc
}

// schemas returns the component schemas of a document.
func schemas(t *testing.T, doc map[string]any) map[string]any {
	t.Helper()
	comp, ok := doc["components"].(map[string]any)
	if !ok {
		t.Fatal("the document has no components")
	}
	s, ok := comp["schemas"].(map[string]any)
	if !ok {
		t.Fatal("the document has no schemas")
	}
	return s
}

// properties returns the properties of a schema.
func properties(t *testing.T, s Schema) map[string]Schema {
	t.Helper()
	raw, ok := s["properties"].(map[string]Schema)
	if !ok {
		t.Fatalf("the schema has no properties: %v", s)
	}
	return raw
}

func TestGenerateUsesJSONFieldNames(t *testing.T) {
	// The JSON name comes from the struct tag, because that is what
	// decides the wire format. A schema that used the Go field name
	// would describe an API that does not exist.
	doc := generate(t, `package p

type Account struct {
	ID      int64  `+"`json:\"id\"`"+`
	Name    string `+"`json:\"name\"`"+`
	Balance int64  `+"`json:\"balance_cents\"`"+`
}
`)

	s := schemas(t, doc)
	account, ok := s["Account"].(Schema)
	if !ok {
		t.Fatalf("no Account schema in %v", s)
	}

	props := properties(t, account)
	for _, want := range []string{"id", "name", "balance_cents"} {
		if _, ok := props[want]; !ok {
			t.Errorf("no property %q in %v", want, props)
		}
	}
	if _, ok := props["ID"]; ok {
		t.Error("the schema uses the Go field name, want the JSON name")
	}
}

func TestGenerateSkipsIgnoredFields(t *testing.T) {
	// A field tagged "-" is never marshalled, so it is not part of the
	// contract.
	doc := generate(t, `package p

type Account struct {
	Name string `+"`json:\"name\"`"+`
	Secret string `+"`json:\"-\"`"+`
}
`)

	s := schemas(t, doc)
	account := s["Account"].(Schema)
	props := properties(t, account)

	if _, ok := props["Secret"]; ok {
		t.Errorf("the schema has the ignored field: %v", props)
	}
}

func TestGenerateMarksRequiredFields(t *testing.T) {
	// A field without omitempty is always in the JSON, so it is
	// required. One with omitempty is not.
	doc := generate(t, `package p

type Account struct {
	Name  string `+"`json:\"name\"`"+`
	Nick  string `+"`json:\"nick,omitempty\"`"+`
}
`)

	s := schemas(t, doc)
	account := s["Account"].(Schema)

	required, _ := account["required"].([]string)
	if len(required) != 1 || required[0] != "name" {
		t.Errorf("required = %v, want [name]", required)
	}
}

func TestGenerateMapsPrimitives(t *testing.T) {
	doc := generate(t, `package p

type Kinds struct {
	Str   string  `+"`json:\"str\"`"+`
	Int   int64   `+"`json:\"int\"`"+`
	Float float64 `+"`json:\"float\"`"+`
	Bool  bool    `+"`json:\"bool\"`"+`
}
`)

	s := schemas(t, doc)
	kinds := s["Kinds"].(Schema)
	props := properties(t, kinds)

	want := map[string]string{
		"str": "string", "int": "integer", "float": "number", "bool": "boolean",
	}
	for name, kind := range want {
		prop := props[name]
		if prop["type"] != kind {
			t.Errorf("%s type = %v, want %v", name, prop["type"], kind)
		}
	}
}

func TestGenerateMapsSlicesAndMaps(t *testing.T) {
	doc := generate(t, `package p

type Holder struct {
	Items  []string          `+"`json:\"items\"`"+`
	Lookup map[string]int64  `+"`json:\"lookup\"`"+`
}
`)

	s := schemas(t, doc)
	holder := s["Holder"].(Schema)
	props := properties(t, holder)

	items := props["items"]
	if items["type"] != "array" {
		t.Errorf("items type = %v, want array", items["type"])
	}
	itemSchema, _ := items["items"].(Schema)
	if itemSchema["type"] != "string" {
		t.Errorf("items.items type = %v, want string", itemSchema["type"])
	}

	lookup := props["lookup"]
	if lookup["type"] != "object" {
		t.Errorf("lookup type = %v, want object", lookup["type"])
	}
}

func TestGenerateReferencesNestedTypes(t *testing.T) {
	// A nested struct becomes its own component and is referenced, so
	// the type is written once.
	doc := generate(t, `package p

type Inner struct {
	Value string `+"`json:\"value\"`"+`
}

type Outer struct {
	Inner Inner `+"`json:\"inner\"`"+`
}
`)

	s := schemas(t, doc)
	if _, ok := s["Inner"]; !ok {
		t.Fatalf("no Inner schema in %v", s)
	}

	outer := s["Outer"].(Schema)
	props := properties(t, outer)
	inner := props["inner"]

	ref, _ := inner["$ref"].(string)
	if ref != "#/components/schemas/Inner" {
		t.Errorf("inner = %v, want a reference to Inner", inner)
	}
}

func TestGenerateGivesAStableNameToAType(t *testing.T) {
	// A type that is registered twice must get the same name both
	// times. When it did not, the reference pointed at a component that
	// was never filled in, and the schema was silently wrong.
	doc := generate(t, `package p

type Inner struct {
	Value string `+"`json:\"value\"`"+`
}

type Outer struct {
	First  Inner `+"`json:\"first\"`"+`
	Second Inner `+"`json:\"second\"`"+`
}
`)

	s := schemas(t, doc)
	outer := s["Outer"].(Schema)
	props := properties(t, outer)

	first, _ := props["first"]["$ref"].(string)
	second, _ := props["second"]["$ref"].(string)

	if first == "" {
		t.Fatalf("the first Inner has no reference: %v", props["first"])
	}
	if first != second {
		t.Errorf("the two Inner fields refer to different components: %q and %q", first, second)
	}

	// The referenced component has to exist and be filled in.
	name := strings.TrimPrefix(first, "#/components/schemas/")
	schema, ok := s[name].(Schema)
	if !ok {
		t.Fatalf("the component %q is missing", name)
	}
	if len(schema) == 0 {
		t.Errorf("the component %q is empty", name)
	}
}

func TestGenerateIsValidJSON(t *testing.T) {
	doc := generate(t, `package p

type Account struct {
	ID int64 `+"`json:\"id\"`"+`
}
`)

	if _, err := json.Marshal(doc); err != nil {
		t.Fatalf("the document is not valid JSON: %v", err)
	}
}

func TestGenerateIsOpenAPI31(t *testing.T) {
	doc := generate(t, `package p

type Account struct {
	ID int64 `+"`json:\"id\"`"+`
}
`)

	if doc["openapi"] != "3.1.0" {
		t.Errorf("openapi = %v, want 3.1.0", doc["openapi"])
	}
}

func TestGenerateRejectsUnknownType(t *testing.T) {
	dir := writePackage(t, `package p

type Account struct {
	ID int64 `+"`json:\"id\"`"+`
}
`)

	_, err := Generate(Options{Dir: dir, ImportPath: "example.com/p", Types: []string{"Missing"}})
	if err == nil {
		t.Fatal("Generate() = nil error, want an error for an unknown type")
	}
}

func TestPackageDocsReadsDocComments(t *testing.T) {
	dir := writePackage(t, `package p

// Exported does something.
//
// The second paragraph explains why.
func Exported() {}

// unexported is not part of the API.
func unexported() {}

// Thing is a struct.
type Thing struct {
	Field int
}
`)

	docs, err := PackageDocs(dir)
	if err != nil {
		t.Fatalf("PackageDocs() error = %v", err)
	}

	byName := map[string]SourceDoc{}
	for _, d := range docs {
		byName[d.Name] = d
	}

	if _, ok := byName["Exported"]; !ok {
		t.Error("Exported is missing from the documentation")
	}
	if _, ok := byName["unexported"]; ok {
		t.Error("unexported is in the documentation, want it left out")
	}
	if _, ok := byName["Thing"]; !ok {
		t.Error("Thing is missing from the documentation")
	}

	if got := byName["Exported"].Doc; !strings.Contains(got, "does something") {
		t.Errorf("Doc = %q, want the doc comment", got)
	}
	if got := byName["Exported"].Signature; !strings.Contains(got, "func Exported()") {
		t.Errorf("Signature = %q, want it to look like Go", got)
	}
}

func TestPackageDocsSkipsUnexportedReceivers(t *testing.T) {
	// A method on an unexported type cannot be called from outside the
	// package, so it is not part of the API.
	dir := writePackage(t, `package p

type hidden struct{}

// Method is exported, but the type is not.
func (h *hidden) Method() {}

// Visible is a method on an exported type.
type Visible struct{}

// Do is exported.
func (v Visible) Do() {}
`)

	docs, err := PackageDocs(dir)
	if err != nil {
		t.Fatalf("PackageDocs() error = %v", err)
	}

	for _, d := range docs {
		if d.Name == "Method" {
			t.Error("a method on an unexported type is in the documentation")
		}
	}
}
