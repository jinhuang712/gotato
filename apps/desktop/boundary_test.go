package desktop_test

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

const (
	rootModule    = "github.com/jinhuang712/gotato"
	desktopModule = rootModule + "/apps/desktop"
)

// boundaryProblems reports any forbidden import found in a file of apps/desktop:
// - no package under apps/desktop may import gotato's internal/ packages;
// - no package under harness/ or cmd/gotato-run/ may import the window package or mygo.
func boundaryProblems(rel string, imports []string) []string {
	var problems []string
	slash := filepath.ToSlash(rel)
	headless := strings.HasPrefix(slash, "harness/") || strings.HasPrefix(slash, "cmd/gotato-run/")
	for _, path := range imports {
		if hasPrefixOrEq(path, rootModule+"/internal") {
			problems = append(problems, rel+" imports "+path+"; apps/desktop may use Gotato through its public API only")
		}
		if headless && (hasPrefixOrEq(path, desktopModule+"/window") || hasPrefixOrEq(path, "github.com/egoist/mygo")) {
			problems = append(problems, rel+" imports "+path+"; the harness and headless command stay free of the window and UI toolkit")
		}
	}
	return problems
}

func hasPrefixOrEq(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

// TestBoundaries enforces that apps/desktop imports only the public API of the
// Gotato runtime (never internal/) and that the harness and headless command
// remain independent of the native window and UI toolkit.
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
			if path != root && (name == "testdata" || name == "vendor" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")) {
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

// TestBoundaryProblemsChecksForbiddenEdges checks the boundary rule itself.
func TestBoundaryProblemsChecksForbiddenEdges(t *testing.T) {
	cases := []struct {
		rel     string
		imports []string
		want    int
	}{
		{"harness/provider/provider.go", []string{rootModule + "/gotato", rootModule + "/model"}, 0},
		{"cmd/gotato-desktop/main.go", []string{rootModule + "/gotato", desktopModule + "/window", "github.com/egoist/mygo"}, 0},
		{"window/chat.go", []string{rootModule + "/internal/text"}, 1},
		{"harness/provider/provider.go", []string{rootModule + "/internal/hostlink"}, 1},
		{"harness/provider/provider.go", []string{desktopModule + "/window"}, 1},
		{"harness/provider/provider.go", []string{"github.com/egoist/mygo/ui"}, 1},
		{"cmd/gotato-run/main.go", []string{desktopModule + "/window"}, 1},
		{"cmd/gotato-run/main.go", []string{"github.com/egoist/mygo"}, 1},
	}
	for _, tc := range cases {
		got := boundaryProblems(tc.rel, tc.imports)
		if len(got) != tc.want {
			t.Errorf("%s with %v: got %d problems (%v), want %d", tc.rel, tc.imports, len(got), got, tc.want)
		}
	}
	if !slices.Equal(boundaryProblems("cmd/gotato-desktop/main.go", nil), nil) {
		t.Error("expected empty problems for empty imports")
	}
}
