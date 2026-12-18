package openapi

import (
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"sort"
	"strings"
)

// Generator builds an OpenAPI document from a Go package.
//
// It works from the source, not from a compiled program: the package is
// type-checked with go/types in source mode, so nothing is executed and
// no binary has to be built.
type Generator struct {
	// components holds the named schemas, keyed by component name.
	components map[string]Schema
	// names maps a type to the component name it was registered under.
	//
	// The mapping has to be stable: a type that is registered twice
	// must get the same name both times, or the second registration
	// would point at a component that was never filled in.
	names map[types.Object]string
	// fset is the file set the package was parsed with.
	fset *token.FileSet
	// pkg is the type-checked package.
	pkg *types.Package
	// docs holds the documentation of every exported declaration.
	docs map[string]string
}

// Options configures a Generator.
type Options struct {
	// Dir is the directory holding the package.
	Dir string
	// ImportPath is the import path of the package. It is used to
	// resolve the package's own imports.
	ImportPath string
	// Types are the names of the types to document. An empty list
	// documents every exported struct.
	Types []string
}

// Generate builds the OpenAPI document for a package.
//
// The document has the schemas of the named types as its components. The
// paths are left to the caller: which routes exist is a property of the
// server, not of the types.
func Generate(opts Options) (map[string]any, error) {
	g, err := newGenerator(opts)
	if err != nil {
		return nil, err
	}

	names, err := g.targets(opts.Types)
	if err != nil {
		return nil, err
	}

	for _, name := range names {
		obj := g.pkg.Scope().Lookup(name)
		if obj == nil {
			return nil, fmt.Errorf("type %q not found in package %s", name, opts.ImportPath)
		}

		// Only a type declaration becomes a schema. A struct-valued
		// variable is not a type, even though its type is a struct.
		if _, ok := obj.(*types.TypeName); !ok {
			return nil, fmt.Errorf("%s is not a type declaration", name)
		}

		named, ok := obj.Type().(*types.Named)
		if !ok {
			return nil, fmt.Errorf("%s is not a named type", name)
		}
		if _, ok := named.Underlying().(*types.Struct); !ok {
			return nil, fmt.Errorf("%s is not a struct", name)
		}

		g.register(named)
	}

	return g.document(), nil
}

// newGenerator type-checks the package and prepares the generator.
func newGenerator(opts Options) (*Generator, error) {
	if opts.Dir == "" {
		return nil, fmt.Errorf("no directory given")
	}

	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, opts.Dir, func(fi os.FileInfo) bool {
		return !strings.HasSuffix(fi.Name(), "_test.go")
	}, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("parse package: %w", err)
	}

	// A directory holds one package, so the first one is the one.
	var files []*ast.File
	var pkgName string
	for name, pkg := range pkgs {
		pkgName = name
		for _, f := range pkg.Files {
			files = append(files, f)
		}
		break
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no Go files in %s", opts.Dir)
	}

	// The source importer type-checks from source, so the package's own
	// imports are resolved without anything being executed or linked.
	imp := importer.ForCompiler(fset, "source", nil)

	conf := types.Config{
		Importer:                 imp,
		IgnoreFuncBodies:         true,
		DisableUnusedImportCheck: true,
		Error:                    func(error) {},
	}

	pkg, _ := conf.Check(pkgName, fset, files, nil)

	return &Generator{
		components: map[string]Schema{},
		names:      map[types.Object]string{},
		fset:       fset,
		pkg:        pkg,
		docs:       map[string]string{},
	}, nil
}

// targets returns the names of the types to document.
func (g *Generator) targets(requested []string) ([]string, error) {
	if len(requested) > 0 {
		return requested, nil
	}

	scope := g.pkg.Scope()
	var names []string
	for _, name := range scope.Names() {
		obj := scope.Lookup(name)
		if !obj.Exported() {
			continue
		}
		named, ok := obj.Type().(*types.Named)
		if !ok {
			continue
		}
		if _, ok := named.Underlying().(*types.Struct); !ok {
			continue
		}

		// A named struct that is not a type declaration but a value,
		// such as a struct-valued variable, is not a schema.
		if _, isType := obj.(*types.TypeName); !isType {
			continue
		}
		names = append(names, name)
	}

	sort.Strings(names)
	return names, nil
}

// document assembles the OpenAPI document.
func (g *Generator) document() map[string]any {
	schemas := map[string]any{}
	for name, schema := range g.components {
		schemas[name] = schema
	}

	return map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":       "go-lab API",
			"version":     "1.0.0",
			"description": "Generated from the Go source, so it cannot drift from the code.",
		},
		"paths":      map[string]any{},
		"components": map[string]any{"schemas": schemas},
	}
}

// Docs returns the documentation of every exported declaration.
//
// The text comes from the doc comments in the source, which is the
// documentation a Go reader expects to find.
func (g *Generator) Docs() map[string]string {
	return g.docs
}
