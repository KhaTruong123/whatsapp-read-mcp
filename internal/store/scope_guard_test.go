package store

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// Every exported method on *Reader except Close must take a scope that only
// access.Gate can build, so no reader can run without passing the allowlist.
func TestStoreReadersRequireChatScope(t *testing.T) {
	files := parseSources(t)
	checked := 0
	for _, file := range files {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || !fn.Name.IsExported() || fn.Name.Name == "Close" {
				continue
			}
			if !isReaderReceiver(fn.Recv.List[0].Type) {
				continue
			}
			checked++
			if !takesScope(fn.Type.Params) {
				t.Errorf("(*Reader).%s does not take access.ChatScope or access.ScopeSet", fn.Name.Name)
			}
		}
	}
	if checked == 0 {
		t.Fatal("scan found no exported Reader methods; the guard is not looking at the right place")
	}
}

func isReaderReceiver(expr ast.Expr) bool {
	star, ok := expr.(*ast.StarExpr)
	if !ok {
		return false
	}
	id, ok := star.X.(*ast.Ident)
	return ok && id.Name == "Reader"
}

func takesScope(params *ast.FieldList) bool {
	for _, p := range params.List {
		sel, ok := p.Type.(*ast.SelectorExpr)
		if !ok {
			continue
		}
		pkg, ok := sel.X.(*ast.Ident)
		if ok && pkg.Name == "access" && (sel.Sel.Name == "ChatScope" || sel.Sel.Name == "ScopeSet") {
			return true
		}
	}
	return false
}

// parseSources parses the non-test Go files of the current package.
func parseSources(t *testing.T) []*ast.File {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, e.Name(), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	return files
}
