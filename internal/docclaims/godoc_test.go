package docclaims

import (
	"go/ast"
	"go/doc"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every exported function, method and type of a public package has a doc
// comment that starts with its name, so `go doc` and pkg.go.dev say what it
// does. jwt.Middleware had none: its comment had slid onto newParser.
func TestExportedNamesAreDocumented(t *testing.T) {
	root := "../.."
	checked := 0
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if rel != "." && (strings.HasPrefix(d.Name(), ".") || d.Name() == "internal" || d.Name() == "testdata" ||
			d.Name() == "node_modules" || rel == "examples" || rel == "benchmarks" || rel == "docs") {
			return filepath.SkipDir
		}
		fset := token.NewFileSet()
		entries, err := os.ReadDir(p)
		if err != nil {
			return err
		}
		byPkg := map[string][]*ast.File{} // a directory can hold a //go:build ignore helper
		for _, e := range entries {
			if n := e.Name(); e.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(fset, filepath.Join(p, e.Name()), nil, parser.ParseComments)
			if err != nil {
				return err
			}
			byPkg[f.Name.Name] = append(byPkg[f.Name.Name], f)
		}
		for _, files := range byPkg {
			dp, err := doc.NewFromFiles(fset, files, rel)
			if err != nil {
				return err
			}
			check := func(name, text string) {
				checked++
				if !strings.HasPrefix(text, name+" ") && !strings.HasPrefix(text, "Deprecated:") {
					t.Errorf("%s: %s: the doc comment does not start with %q: %q", rel, name, name, firstLine(text))
				}
			}
			for _, f := range dp.Funcs {
				check(f.Name, f.Doc)
			}
			for _, ty := range dp.Types {
				if ast.IsExported(ty.Name) {
					check(ty.Name, ty.Doc)
				}
				for _, f := range ty.Funcs {
					check(f.Name, f.Doc)
				}
				for _, m := range ty.Methods {
					check(m.Name, m.Doc)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 200 {
		t.Fatalf("only %d names checked; the walk is wrong", checked)
	}
}

func firstLine(s string) string { line, _, _ := strings.Cut(s, "\n"); return line }
