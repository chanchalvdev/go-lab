package openapi

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// SourceDoc is one documented declaration.
type SourceDoc struct {
	// Name is the declared name.
	Name string
	// Kind is "func", "type", "const" or "var".
	Kind string
	// Doc is the documentation text.
	Doc string
	// Signature is the declaration as it would be written in Go.
	Signature string
}

// PackageDocs extracts the documentation of a package.
//
// The text is taken from the doc comments, which is where Go puts the
// explanation anyway. The result is sorted by name so the output is
// stable.
func PackageDocs(dir string) ([]SourceDoc, error) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, dir, func(fi os.FileInfo) bool {
		return !strings.HasSuffix(fi.Name(), "_test.go")
	}, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("parse package: %w", err)
	}

	var docs []SourceDoc
	for _, pkg := range pkgs {
		for _, file := range pkg.Files {
			for _, decl := range file.Decls {
				switch d := decl.(type) {
				case *ast.FuncDecl:
					if !d.Name.IsExported() {
						continue
					}
					// A method on an unexported type is not part of
					// the public API, even though the method name
					// itself is exported.
					if d.Recv != nil && len(d.Recv.List) > 0 {
						if !receiverExported(d.Recv.List[0].Type) {
							continue
						}
					}
					docs = append(docs, SourceDoc{
						Name:      d.Name.Name,
						Kind:      "func",
						Doc:       commentText(d.Doc),
						Signature: funcSignature(fset, d),
					})
				case *ast.GenDecl:
					docs = append(docs, genDocs(fset, d)...)
				}
			}
		}
	}

	sort.Slice(docs, func(i, j int) bool {
		if docs[i].Name != docs[j].Name {
			return docs[i].Name < docs[j].Name
		}
		return docs[i].Kind < docs[j].Kind
	})
	return docs, nil
}

// genDocs extracts the documentation of a declaration group.
func genDocs(fset *token.FileSet, d *ast.GenDecl) []SourceDoc {
	groupDoc := commentText(d.Doc)

	var docs []SourceDoc
	for _, spec := range d.Specs {
		switch s := spec.(type) {
		case *ast.TypeSpec:
			if !s.Name.IsExported() {
				continue
			}
			doc := commentText(s.Doc)
			if doc == "" {
				doc = groupDoc
			}
			docs = append(docs, SourceDoc{
				Name:      s.Name.Name,
				Kind:      "type",
				Doc:       doc,
				Signature: typeSignature(fset, s),
			})
		case *ast.ValueSpec:
			for _, name := range s.Names {
				if !name.IsExported() {
					continue
				}
				doc := commentText(s.Doc)
				if doc == "" {
					doc = groupDoc
				}
				docs = append(docs, SourceDoc{
					Name:      name.Name,
					Kind:      "var",
					Doc:       doc,
					Signature: name.Name,
				})
			}
		}
	}
	return docs
}

// receiverExported reports whether the receiver of a method is an
// exported type.
//
// A method on an unexported type cannot be called from outside the
// package, so it is not part of the public API even when the method name
// is exported.
func receiverExported(expr ast.Expr) bool {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.IsExported()
	case *ast.StarExpr:
		return receiverExported(t.X)
	case *ast.IndexExpr:
		return receiverExported(t.X)
	case *ast.IndexListExpr:
		return receiverExported(t.X)
	default:
		return false
	}
}

// commentText returns the text of a doc comment, with the markers removed.
func commentText(group *ast.CommentGroup) string {
	if group == nil {
		return ""
	}
	return strings.TrimSpace(group.Text())
}

// funcSignature renders a function declaration as Go source.
func funcSignature(fset *token.FileSet, d *ast.FuncDecl) string {
	var b strings.Builder

	// The function type already carries the name, so only the
	// parameters and the results are taken from it. Writing the name
	// out as well would duplicate it.
	if d.Recv != nil && len(d.Recv.List) > 0 {
		b.WriteString("func (")
		b.WriteString(exprString(fset, d.Recv.List[0].Type))
		b.WriteString(") ")
		b.WriteString(d.Name.Name)
		b.WriteString(paramsAndResults(fset, d.Type))
		return b.String()
	}

	b.WriteString("func ")
	b.WriteString(d.Name.Name)
	b.WriteString(paramsAndResults(fset, d.Type))
	return b.String()
}

// paramsAndResults returns the parameter list and the result list of a
// function type.
//
// The name is cut off the front, because the caller writes it out
// separately.
func paramsAndResults(fset *token.FileSet, ft *ast.FuncType) string {
	var b strings.Builder

	if ft.Params != nil {
		b.WriteString(fieldListString(fset, ft.Params))
	}
	if ft.Results != nil && len(ft.Results.List) > 0 {
		b.WriteString(" ")
		if len(ft.Results.List) == 1 {
			b.WriteString(exprString(fset, ft.Results.List[0].Type))
		} else {
			b.WriteString("(")
			for i, res := range ft.Results.List {
				if i > 0 {
					b.WriteString(", ")
				}
				b.WriteString(exprString(fset, res.Type))
			}
			b.WriteString(")")
		}
	}
	return b.String()
}

// typeSignature renders a type declaration as Go source.
func typeSignature(fset *token.FileSet, s *ast.TypeSpec) string {
	return "type " + s.Name.Name + " " + exprString(fset, s.Type)
}

// fieldListString renders a parameter list as Go source.
//
// A field list is not an expression, so it gets its own reader rather
// than going through exprString. The closing parenthesis is included,
// so the range ends after it rather than on it.
func fieldListString(fset *token.FileSet, list *ast.FieldList) string {
	if list == nil {
		return ""
	}
	return sourceBetween(fset, list.Opening, list.Closing+1)
}

// exprString renders an expression as Go source.
//
// The source of the expression is taken from the original file, so the
// output is exactly what was written.
func exprString(fset *token.FileSet, e ast.Expr) string {
	if e == nil {
		return ""
	}
	return sourceBetween(fset, e.Pos(), e.End())
}

// sourceBetween returns the source text between two positions.
func sourceBetween(fset *token.FileSet, start, end token.Pos) string {
	from := fset.Position(start)
	to := fset.Position(end)

	data, err := os.ReadFile(from.Filename)
	if err != nil {
		return ""
	}
	if from.Offset < 0 || to.Offset > len(data) {
		return ""
	}
	return string(data[from.Offset:to.Offset])
}

// ModulePath reads the module path from a go.mod file.
//
// It is used to label the projects in the portal.
func ModulePath(dir string) (string, error) {
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return "", err
	}

	for _, line := range strings.Split(string(data), "\n") {
		if after, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
			return strings.TrimSpace(after), nil
		}
	}
	return "", fmt.Errorf("no module line in %s/go.mod", dir)
}
