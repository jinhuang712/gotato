package testkit

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"path/filepath"
	"strconv"
	"strings"
)

// reporter is the part of a testing.TB that a check of the source needs, for the
// reason that failer gives.
type reporter interface {
	failer
	Errorf(format string, args ...any)
}

// goErrorCalls make the texts that a developer reads, in a log, in a panic or
// from an error with no code. Such a text says first which package it is of.
var goErrorCalls = map[string]bool{"errors.New": true, "fmt.Errorf": true, "log.Printf": true, "panic": true}

// RequireReadableTexts fails the test when a text in the Go files under dirs
// starts with the name of a package and is not made for a developer: it is the
// Message of an error with a code, which a person or a model reads. exempt are
// the files whose own texts are read in a log.
func RequireReadableTexts(t reporter, dirs []string, exempt ...string) {
	t.Helper()
	files := map[string]*ast.File{}
	set := token.NewFileSet()
	for _, dir := range dirs {
		maps.Copy(files, shippedFiles(t, set, dir))
	}
	packages := map[string]bool{"gotato": true}
	for _, file := range files {
		packages[file.Name.Name] = true
	}
	for _, path := range exempt {
		delete(files, filepath.Clean(path))
	}
	for _, file := range files {
		for _, lit := range readTexts(file) {
			if startsWithOneOf(packages, lit) {
				t.Errorf("%s: %s starts with the name of a package, which tells its reader nothing", set.Position(lit.Pos()), lit.Value)
			}
		}
	}
}

// startsWithOneOf reports whether the text of lit starts with the name of one
// of packages.
func startsWithOneOf(packages map[string]bool, lit *ast.BasicLit) bool {
	text, _ := strconv.Unquote(lit.Value)
	lead, _, found := strings.Cut(text, ": ")
	return found && packages[lead]
}

// shippedFiles parses the Go files under dir that are no tests, by path.
func shippedFiles(t reporter, set *token.FileSet, dir string) map[string]*ast.File {
	t.Helper()
	files := map[string]*ast.File{}
	err := filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		files[path], err = parser.ParseFile(set, path, nil, parser.SkipObjectResolution)
		return err
	})
	if err != nil || len(files) == 0 {
		t.Fatalf("read the Go files under %s: %d files, %v", dir, len(files), err)
	}
	return files
}

// readTexts are the string literals of file but for those that goErrorCalls take.
func readTexts(file *ast.File) []*ast.BasicLit {
	var texts []*ast.BasicLit
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			return !goErrorCalls[calledName(n)]
		case *ast.BasicLit:
			if n.Kind == token.STRING {
				texts = append(texts, n)
			}
		}
		return true
	})
	return texts
}

// calledName is the name of the function a call names, after that of its
// package when it has one, or "".
func calledName(call *ast.CallExpr) string {
	switch called := call.Fun.(type) {
	case *ast.Ident:
		return called.Name
	case *ast.SelectorExpr:
		if pkg, ok := called.X.(*ast.Ident); ok {
			return pkg.Name + "." + called.Sel.Name
		}
	}
	return ""
}
