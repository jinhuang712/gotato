package llm_test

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

const rootModule = "github.com/jinhuang712/gotato"

// allowed are the packages of the root module the model layer may import.
var allowed = []string{rootModule + "/core", rootModule + "/model"}

// noFiles are the imports that would let a package do file I/O.
var noFiles = []string{"os", "io/fs", "path/filepath"}

// boundaryProblems reports any forbidden import found in a file of llm:
//   - a file imports the standard library, llm itself, and from this
//     repository only core and model: never apps/..., gotato, record,
//     store, profile, host or internal/...; a test file may also import
//     gotato, to play a model through a live Session;
//   - a file of provider/ does no file I/O: keys and choices reach it as values.
func boundaryProblems(rel string, imports []string) []string {
	var problems []string
	slash := filepath.ToSlash(rel)
	for _, path := range imports {
		if path == rootModule+"/gotato" && strings.HasSuffix(slash, "_test.go") {
			continue
		}
		if hasPrefixOrEq(path, rootModule) && !hasPrefixOrEq(path, rootModule+"/llm") && !slices.Contains(allowed, path) {
			problems = append(problems, rel+" imports "+path+"; llm imports from this repository only core and model")
		}
		if strings.HasPrefix(slash, "provider/") && slices.Contains(noFiles, path) {
			problems = append(problems, rel+" imports "+path+"; provider reads no file, keys reach it as values")
		}
	}
	return problems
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
		for _, problem := range boundaryProblems(rel, imports) {
			t.Error(problem)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walking %s: %v", root, err)
	}
}

// TestBoundaryProblemsChecksForbiddenEdges checks the boundary rules
// themselves.
func TestBoundaryProblemsChecksForbiddenEdges(t *testing.T) {
	cases := []struct {
		rel     string
		imports []string
		want    int
	}{
		{"provider/provider.go", []string{"fmt", rootModule + "/core", rootModule + "/model", rootModule + "/llm/catalog"}, 0},
		{"provider/provider.go", []string{rootModule + "/gotato"}, 1},
		{"provider/wire_test.go", []string{rootModule + "/gotato"}, 0},
		{"provider/wire_test.go", []string{rootModule + "/record"}, 1},
		{"catalog/store.go", []string{"os", "path/filepath", "net/http"}, 0},
		{"provider/provider.go", []string{"os"}, 1},
		{"provider/provider.go", []string{"io/fs"}, 1},
		{"provider/provider.go", []string{"path/filepath"}, 1},
		{"catalog/catalog.go", []string{rootModule + "/apps/desktop/contract"}, 1},
		{"catalog/catalog.go", []string{rootModule + "/record"}, 1},
		{"catalog/catalog.go", []string{rootModule + "/store"}, 1},
		{"catalog/catalog.go", []string{rootModule + "/profile"}, 1},
		{"catalog/catalog.go", []string{rootModule + "/host"}, 1},
		{"provider/provider.go", []string{rootModule + "/internal/text"}, 1},
	}
	for _, tc := range cases {
		got := boundaryProblems(tc.rel, tc.imports)
		if len(got) != tc.want {
			t.Errorf("%s with %v: got %d problems (%v), want %d", tc.rel, tc.imports, len(got), got, tc.want)
		}
	}
}
