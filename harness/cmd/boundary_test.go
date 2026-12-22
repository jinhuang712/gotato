// Package cmd_test checks the boundary of the module of the commands and of
// their optional MCP extension.
package cmd_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	rootModule    = "github.com/jinhuang712/gotato"
	commandModule = rootModule + "/harness/cmd"
	desktopModule = rootModule + "/apps/desktop"
	testkitModule = rootModule + "/internal/testkit"
	mygoModule    = "github.com/egoist/mygo"
)

// boundaryProblems reports the forbidden imports of a file of the module:
//   - none of Gotato's internal/ packages, except that a _test.go file may
//     import internal/testkit;
//   - nothing of the desktop app or of its UI toolkit, which take this module
//     and are never taken by it.
func boundaryProblems(rel string, imports []string) []string {
	var problems []string
	for _, path := range imports {
		testKit := path == testkitModule && strings.HasSuffix(rel, "_test.go")
		if in(path, rootModule+"/internal") && !testKit {
			problems = append(problems, rel+" imports "+path+"; the module uses Gotato through its public API only")
		}
		if in(path, desktopModule) || in(path, mygoModule) {
			problems = append(problems, rel+" imports "+path+"; the commands stay free of the desktop app and its UI toolkit")
		}
	}
	return problems
}

// in reports whether a package is module, or in it.
func in(path, module string) bool { return path == module || strings.HasPrefix(path, module+"/") }

// TestBoundaries checks every file of the module.
func TestBoundaries(t *testing.T) {
	t.Parallel()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Dir(file)
	fset, checked := token.NewFileSet(), 0
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if path != root && isNestedModule(path) {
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
		imports := make([]string, len(parsed.Imports))
		for i, spec := range parsed.Imports {
			if imports[i], err = strconv.Unquote(spec.Path.Value); err != nil {
				return err
			}
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		checked++
		for _, problem := range boundaryProblems(rel, imports) {
			t.Error(problem)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walking %s: %v", root, err)
	}
	if checked < 2 {
		t.Errorf("only %d files were checked", checked)
	}
}

// isNestedModule reports whether dir is the root of a Go module.
func isNestedModule(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "go.mod"))
	return err == nil
}

// TestBoundaryProblemsChecksForbiddenEdges checks the boundary rule itself.
func TestBoundaryProblemsChecksForbiddenEdges(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		rel, imports string
		want         int
	}{
		{"gotato/main.go", rootModule + "/harness/cli", 0},
		{"gotato/main.go", commandModule + "/mcp", 0},
		{"gotato/main.go", desktopModule + "/window", 1},
		{"gotato/main.go", mygoModule, 1},
		{"mcp/provider.go", rootModule + "/harness", 0},
		{"mcp/mcppool/pool.go", rootModule + "/adapters/mcp", 0},
		{"mcp/mcppool/pool.go", "github.com/modelcontextprotocol/go-sdk/mcp", 0},
		{"mcp/provider.go", testkitModule, 1},
		{"mcp/rig_test.go", testkitModule, 0},
		{"mcp/rig_test.go", testkitModule + "/sub", 1},
		{"mcp/rig_test.go", rootModule + "/internal/text", 1},
		{"mcp/rig_test.go", mygoModule + "/ui", 1},
	} {
		if got := boundaryProblems(tc.rel, []string{tc.imports}); len(got) != tc.want {
			t.Errorf("%s with %s: got %d problems (%v), want %d", tc.rel, tc.imports, len(got), got, tc.want)
		}
	}
}

// TestTheCommandsCarryNoUI checks the whole dependency closure of the module,
// its tests included: the command and the MCP extension are in it, and no
// package of the desktop app or of its UI toolkit is.
func TestTheCommandsCarryNoUI(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("lists the dependencies with the go command")
	}
	out, err := exec.Command("go", "list", "-deps", "-test", "./...").Output()
	if err != nil {
		t.Fatalf("go list -deps -test: %v", err)
	}
	deps := strings.Fields(string(out))
	for _, want := range []string{commandModule + "/gotato", commandModule + "/mcp"} {
		if !slices.Contains(deps, want) {
			t.Errorf("the closure of ./... lacks %s", want)
		}
	}
	for _, dep := range deps {
		if in(dep, desktopModule) || in(dep, mygoModule) {
			t.Errorf("the module depends on %s; the commands carry no UI", dep)
		}
	}
}
