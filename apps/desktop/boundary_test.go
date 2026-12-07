package desktop_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path"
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
	harnessModule = rootModule + "/harness"
	storeModule   = rootModule + "/runtime/store"
	testkitModule = rootModule + "/internal/testkit"
	mygoModule    = "github.com/egoist/mygo"
)

// boundaryProblems reports any forbidden import found in a file of apps/desktop:
// - no package under apps/desktop may import gotato's internal/ packages, with one
// exception: a _test.go file may import internal/testkit, and nothing else under internal/;
// - timeline imports no window and no UI toolkit, and of the harness only contract;
// - window imports, of the harness, only client and contract;
// - only cmd/gotato-desktop and the test files of the module's root may import the other
// packages of the harness (the package harness, daemon, local, ...);
// - the runtime's store package is imported by tests only.
func boundaryProblems(rel string, imports []string) []string {
	var problems []string
	slash := filepath.ToSlash(rel)
	inTimeline, inWindow := strings.HasPrefix(slash, "timeline/"), strings.HasPrefix(slash, "window/")
	wiring := strings.HasPrefix(slash, "cmd/gotato-desktop/") || (path.Dir(slash) == "." && strings.HasSuffix(slash, "_test.go"))
	for _, path := range imports {
		clientSide := path == harnessModule+"/contract" || path == harnessModule+"/client"
		switch {
		case !hasPrefixOrEq(path, harnessModule):
		case inTimeline && path != harnessModule+"/contract":
			problems = append(problems, rel+" imports "+path+"; timeline reaches the harness through contract only")
		case inWindow && !clientSide:
			problems = append(problems, rel+" imports "+path+"; the window reaches the harness through the Daemon's routes only")
		case !inTimeline && !inWindow && !wiring && !clientSide:
			problems = append(problems, rel+" imports "+path+"; only cmd/gotato-desktop and the module's own tests wire the harness in")
		}
		if inTimeline && (hasPrefixOrEq(path, desktopModule+"/window") || hasPrefixOrEq(path, mygoModule)) {
			problems = append(problems, rel+" imports "+path+"; timeline stays free of the window and UI toolkit")
		}
		if hasPrefixOrEq(path, storeModule) && !strings.HasSuffix(slash, "_test.go") {
			problems = append(problems, rel+" imports "+path+"; the desktop app reaches the runtime through the harness")
		}
		testKit := path == testkitModule && strings.HasSuffix(slash, "_test.go")
		if hasPrefixOrEq(path, rootModule+"/internal") && !testKit {
			problems = append(problems, rel+" imports "+path+"; apps/desktop may use Gotato through its public API only")
		}
	}
	return problems
}

func hasPrefixOrEq(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

// TestBoundaries enforces that apps/desktop imports only the public API of the
// Gotato runtime (never internal/, apart from internal/testkit in a test) and
// that its UI packages reach the harness through the client and the contract.
func TestBoundaries(t *testing.T) {
	fset := token.NewFileSet()
	eachGoFile(t, moduleRoot(t), func(rel, path string) error {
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
		for _, problem := range boundaryProblems(rel, imports) {
			t.Error(problem)
		}
		return nil
	})
}

// moduleRoot is the directory of the module apps/desktop, where this file lies.
func moduleRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Dir(file)
}

// eachGoFile calls visit with every .go file of the module, by its path and by
// its path from root, and fails the test when the walk or a visit does.
func eachGoFile(t *testing.T, root string, visit func(rel, path string) error) {
	t.Helper()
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
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		return visit(rel, path)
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
		{"cmd/gotato-desktop/main.go", []string{rootModule + "/core", desktopModule + "/window", "github.com/egoist/mygo"}, 0},
		{"cmd/gotato-desktop/daemon.go", []string{harnessModule + "/daemon", harnessModule + "/local", harnessModule}, 0},
		{"e2e_test.go", []string{harnessModule + "/daemon", harnessModule + "/local"}, 0},
		{"e2e.go", []string{harnessModule + "/daemon"}, 1},
		{"window/chat.go", []string{rootModule + "/internal/text"}, 1},
		{"window/chat_test.go", []string{testkitModule, rootModule + "/core"}, 0},
		{"window/chat_test.go", []string{rootModule + "/internal/text"}, 1},
		{"window/chat_test.go", []string{testkitModule + "/sub"}, 1},
		{"timeline/timeline.go", []string{rootModule + "/core", harnessModule + "/contract"}, 0},
		{"timeline/timeline.go", []string{harnessModule + "/client"}, 1},
		{"timeline/timeline.go", []string{desktopModule + "/window"}, 1},
		{"timeline/timeline.go", []string{harnessModule + "/accounts"}, 1},
		{"timeline/timeline.go", []string{"github.com/egoist/mygo/ui"}, 1},
		{"window/chat.go", []string{harnessModule + "/client", harnessModule + "/contract", desktopModule + "/timeline", "github.com/egoist/mygo/ui"}, 0},
		{"window/chat.go", []string{harnessModule}, 1},
		{"window/chat.go", []string{harnessModule + "/accounts"}, 1},
		{"window/chat_test.go", []string{harnessModule + "/local"}, 1},
		{"newpkg/newpkg.go", []string{harnessModule + "/client", harnessModule + "/contract"}, 0},
		{"newpkg/newpkg.go", []string{harnessModule + "/daemon"}, 1},
		{"window/chat.go", []string{storeModule}, 1},
		{"cmd/gotato-desktop/daemon.go", []string{storeModule}, 1},
		{"cmd/gotato-desktop/crash_test.go", []string{storeModule}, 0},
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
