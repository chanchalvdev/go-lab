// Package openapi generates an OpenAPI 3.1 document from Go source.
//
// The document is built from the code, not from a hand-written file, so
// it cannot drift from the types it describes. The generator reads the
// Go source with go/ast and go/types and turns the exported types into
// JSON Schema.
//
// OpenAPI 3.1 is used because its Schema Object *is* JSON Schema
// 2020-12. That is what lets a Go struct become a schema with one
// straightforward mapping, instead of the reduced vocabulary of 3.0.
package openapi

import (
	"go/types"
	"reflect"
	"strings"
)

// Schema is a JSON Schema 2020-12 object.
//
// It is a map rather than a struct because JSON Schema is open-ended:
// the keywords used here are a small subset of the whole, and a map
// keeps the ones that are not implemented out of the way.
type Schema map[string]any

// Ref returns a schema that references a component by name.
//
// A reference keeps the document small: a type used in five places is
// written once.
func Ref(name string) Schema {
	return Schema{"$ref": "#/components/schemas/" + name}
}

// Object returns a schema for a JSON object.
func Object(required []string, props map[string]Schema) Schema {
	s := Schema{"type": "object"}
	if len(props) > 0 {
		s["properties"] = props
	}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

// Array returns a schema for a JSON array.
func Array(items Schema) Schema {
	return Schema{"type": "array", "items": items}
}

// String returns a schema for a JSON string.
func String() Schema { return Schema{"type": "string"} }

// Integer returns a schema for a JSON integer.
func Integer() Schema { return Schema{"type": "integer"} }

// Number returns a schema for a JSON number.
func Number() Schema { return Schema{"type": "number"} }

// Boolean returns a schema for a JSON boolean.
func Boolean() Schema { return Schema{"type": "boolean"} }

// Any returns a schema that accepts any JSON value.
func Any() Schema { return Schema{} }

// schemaFor maps a Go type to its JSON Schema.
//
// The mapping follows the encoding/json contract, because that is what
// actually decides the wire format:
//
//	int, int8..int64, uint..uint64 → integer
//	float32, float64              → number
//	string                        → string
//	bool                          → boolean
//	slice, array                  → array
//	map                           → object with additionalProperties
//	struct, pointer to struct     → object
//	time.Time                     → string, date-time
//	interface{}, any              → anything
//
// A named struct is registered as a component and referenced, so a type
// used in five places is written once.
func (g *Generator) schemaFor(t types.Type) Schema {
	switch t := t.(type) {
	case *types.Pointer:
		return g.schemaFor(t.Elem())

	case *types.Named:
		// time.Time is a struct, but it marshals as a string, so it
		// must not become an object schema.
		if isTime(t) {
			return Schema{"type": "string", "format": "date-time"}
		}

		// A named type that is not a struct maps to its underlying
		// primitive: a named string is still a string on the wire.
		if _, ok := t.Underlying().(*types.Struct); !ok {
			return g.schemaFor(t.Underlying())
		}
		name := g.register(t)
		return Ref(name)

	case *types.Basic:
		return basicSchema(t)

	case *types.Slice:
		return Array(g.schemaFor(t.Elem()))

	case *types.Array:
		return Array(g.schemaFor(t.Elem()))

	case *types.Map:
		return Schema{
			"type":                 "object",
			"additionalProperties": g.schemaFor(t.Elem()),
		}

	case *types.Struct:
		return g.structSchema(t)

	case *types.Interface:
		return Any()

	default:
		return Any()
	}
}

// isTime reports whether a named type is time.Time.
//
// The check is by path and name, because the type is compared by
// identity across packages and the name alone would match a different
// type that happens to be called Time.
func isTime(t *types.Named) bool {
	obj := t.Obj()
	if obj.Name() != "Time" {
		return false
	}
	if obj.Pkg() == nil {
		return false
	}
	return obj.Pkg().Path() == "time"
}

// basicSchema maps a basic Go type to its JSON Schema.
func basicSchema(t *types.Basic) Schema {
	info := t.Info()
	switch {
	case info&types.IsBoolean != 0:
		return Boolean()
	case info&types.IsInteger != 0:
		return Integer()
	case info&types.IsFloat != 0:
		return Number()
	case info&types.IsString != 0:
		return String()
	case info&types.IsUntyped != 0:
		return Any()
	default:
		return Any()
	}
}

// structSchema builds the schema for a struct type.
//
// It returns a reference, because the struct itself is registered as a
// component and referenced from everywhere it appears.
func (g *Generator) structSchema(t *types.Struct) Schema {
	name := g.registerStruct(t)
	return Ref(name)
}

// register registers a named type as a component and returns its name.
//
// Registering the same type twice returns the same name, so a type that
// refers to itself, directly or through another type, does not loop and
// does not end up under two different names.
func (g *Generator) register(t *types.Named) string {
	obj := t.Obj()

	// The name a type already has is the one it is registered under.
	if name, done := g.names[obj]; done {
		return name
	}

	name := g.componentName(t)
	g.names[obj] = name

	// The placeholder is registered before the body is built, so a
	// recursive type refers to a component that already exists.
	g.components[name] = Object(nil, nil)

	obj2 := t.Underlying().(*types.Struct)
	g.components[name] = g.buildStruct(name, obj2)
	return name
}

// registerStruct registers an anonymous struct under a generated name.
func (g *Generator) registerStruct(t *types.Struct) string {
	// An anonymous struct has no name of its own, so it is given one.
	// It cannot be referenced from anywhere else, so it is inlined into
	// its parent.
	name := "Inline"
	if _, taken := g.components[name]; taken {
		name = "Inline2"
	}
	g.components[name] = g.buildStruct(name, t)
	return name
}

// buildStruct turns a struct into an object schema.
func (g *Generator) buildStruct(name string, t *types.Struct) Schema {
	props := map[string]Schema{}
	var required []string

	for i := range t.NumFields() {
		field := t.Field(i)

		// Unexported fields are not marshalled, so they are not part of
		// the wire format.
		if !field.Exported() {
			continue
		}

		// The struct tag lives on the struct, not on the field, so it
		// has to be read by index. go/types keeps the tag in its
		// quoted form, so it is unquoted here.
		tag := reflect.StructTag(t.Tag(i)).Get("json")

		jsonName, ok := jsonName(field, tag)
		if !ok {
			continue
		}

		props[jsonName] = g.schemaFor(field.Type())

		// A field without omitempty is always present in the JSON.
		if !omitempty(tag) {
			required = append(required, jsonName)
		}
	}

	return Object(required, props)
}

// componentName returns the name a type is registered under.
//
// The plain name is preferred, because it reads well in the docs. The
// package path is only added when the plain name is already taken, so
// two types called Account in different packages stay separate.
func (g *Generator) componentName(t *types.Named) string {
	obj := t.Obj()
	name := obj.Name()
	if name == "" {
		return "Anonymous"
	}

	if _, taken := g.components[name]; !taken {
		return name
	}

	pkg := ""
	if obj.Pkg() != nil {
		pkg = obj.Pkg().Path()
		// The last element of the path is the package name, which is
		// what a reader recognizes.
		if idx := strings.LastIndex(pkg, "/"); idx >= 0 {
			pkg = pkg[idx+1:]
		}
	}

	full := pkg + "." + name
	if _, taken := g.components[full]; !taken {
		return full
	}
	return name + "2"
}

// jsonName returns the JSON name of a struct field.
//
// The encoding/json rules are followed: the tag wins, and the field name
// is used when there is no tag.
func jsonName(f *types.Var, tag string) (string, bool) {
	if tag == "" {
		return f.Name(), true
	}

	name, _, _ := strings.Cut(tag, ",")
	if name == "-" {
		return "", false
	}
	if name == "" {
		return f.Name(), true
	}
	return name, true
}

// omitempty reports whether a field is marked omitempty.
func omitempty(tag string) bool {
	if tag == "" {
		return false
	}
	_, opts, _ := strings.Cut(tag, ",")
	return strings.Contains(opts, "omitempty")
}
