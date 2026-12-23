package models

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// repository is the path every Go module of this repository starts with, and
// modelsModule the path of this module.
const (
	repository   = "github.com/jinhuang712/gotato"
	modelsModule = repository + "/models"
)

// readersAndWriters are the packages that reach a file, a network or a
// database, each with the packages under it. The vocabulary holds values in
// memory, so none of its non-test files imports one.
var readersAndWriters = []string{"os", "io/fs", "path/filepath", "net", "database/sql"}

// noFiles are the imports that would let a package do file I/O.
var noFiles = []string{"os", "io/fs", "path/filepath"}

// boundaryProblems reports any forbidden import of the file rel, a path
// relative to the module root:
//   - a file imports the standard library and models/... only: no package of
//     the rest of this repository, so a program takes the module by itself;
//   - a non-test file of the vocabulary (the module root) imports no package
//     that reads or writes;
//   - a file of provider/ does no file I/O: keys and choices reach it as values.
func boundaryProblems(rel string, imports []string) []string {
	var problems []string
	slash := filepath.ToSlash(rel)
	vocabulary := !strings.Contains(slash, "/") && !strings.HasSuffix(slash, "_test.go")
	for _, path := range imports {
		if hasPrefixOrEq(path, repository) && !hasPrefixOrEq(path, modelsModule) {
			problems = append(problems, rel+" imports "+path+"; the module models imports nothing of this repository outside models/...")
		}
		if vocabulary {
			if problem := readerOrWriter(path); problem != "" {
				problems = append(problems, rel+" imports "+path+", which "+problem+"; the vocabulary does no reads and no writes")
			}
		}
		if strings.HasPrefix(slash, "provider/") && slices.Contains(noFiles, path) {
			problems = append(problems, rel+" imports "+path+"; provider reads no file, keys reach it as values")
		}
	}
	return problems
}

// readerOrWriter returns why path reads or writes, or "" when it does not.
func readerOrWriter(path string) string {
	for _, banned := range readersAndWriters {
		if hasPrefixOrEq(path, banned) {
			return "is or is under " + banned
		}
	}
	return ""
}

func hasPrefixOrEq(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

// TestBoundaries enforces the imports of every Go file of the module.
func TestBoundaries(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Dir(file)
	fset := token.NewFileSet()
	vocabularyImports := 0
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			name := entry.Name()
			if path != root && (name == "testdata" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")) {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		parsed, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		imports := make([]string, 0, len(parsed.Imports))
		for _, spec := range parsed.Imports {
			unquoted, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return err
			}
			imports = append(imports, unquoted)
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if filepath.Dir(rel) == "." && !strings.HasSuffix(rel, "_test.go") {
			vocabularyImports += len(imports)
		}
		for _, problem := range boundaryProblems(rel, imports) {
			t.Error(problem)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walking %s: %v", root, err)
	}
	if vocabularyImports == 0 {
		t.Fatal("the vocabulary imports nothing: the check reads nothing")
	}
}

// TestBoundaryProblems checks the boundary rules themselves.
func TestBoundaryProblems(t *testing.T) {
	cases := []struct {
		rel     string
		imports []string
		want    int
	}{
		{"wire/model.go", []string{"net/http", modelsModule, modelsModule + "/internal/layercheck"}, 0},
		{"provider/provider.go", []string{"fmt", modelsModule, modelsModule + "/wire", modelsModule + "/catalog"}, 0},
		{"wiretest/fakemodel.go", []string{modelsModule + "/internal/layercheck"}, 0},
		{"catalog/store.go", []string{"os", "path/filepath", "net/http"}, 0},
		{"provider/wire_test.go", []string{repository + "/gotato"}, 1},
		{"wire/wire_test.go", []string{repository + "/testkit"}, 1},
		{"provider/provider.go", []string{repository + "/internal/text"}, 1},
		{"catalog/catalog.go", []string{repository + "/harness/contract"}, 1},
		{"catalog/catalog.go", []string{repository + "/record"}, 1},
		{"catalog/catalog.go", []string{repository + "/store"}, 1},
		{"catalog/catalog.go", []string{repository + "/profile"}, 1},
		{"catalog/catalog.go", []string{repository + "/host"}, 1},
		{"wire/model.go", []string{repository}, 1},
		{"provider/provider.go", []string{"os"}, 1},
		{"provider/provider.go", []string{"io/fs"}, 1},
		{"provider/provider.go", []string{"path/filepath"}, 1},
		{"types.go", []string{"fmt", "context", "encoding/json", "io", "network"}, 0},
		{"types_test.go", []string{"os", "path/filepath"}, 0},
		{"types.go", []string{"os"}, 1},
		{"types.go", []string{"os/exec"}, 1},
		{"types.go", []string{"io/fs"}, 1},
		{"types.go", []string{"path/filepath"}, 1},
		{"types.go", []string{"net"}, 1},
		{"types.go", []string{"net/http"}, 1},
		{"types.go", []string{"database/sql"}, 1},
		{"types.go", []string{"database/sql/driver"}, 1},
	}
	for _, tc := range cases {
		got := boundaryProblems(tc.rel, tc.imports)
		if len(got) != tc.want {
			t.Errorf("%s with %v: got %d problems (%v), want %d", tc.rel, tc.imports, len(got), got, tc.want)
		}
	}
}
