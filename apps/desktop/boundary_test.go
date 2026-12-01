package desktop_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	rootModule     = "github.com/jinhuang712/gotato"
	desktopModule  = rootModule + "/apps/desktop"
	catalogModule  = rootModule + "/models/catalog"
	providerModule = rootModule + "/models/provider"
	storeModule    = rootModule + "/runtime/store"
	testkitModule  = rootModule + "/internal/testkit"
	mygoModule     = "github.com/egoist/mygo"
)

// storeImporters are the files of apps/desktop that may import the runtime's
// store package, apart from test files. The harness reaches the runtime through
// host.Runner: harness.go builds the stores the Runner is given, sessions.go
// names a type the Runner's own API takes, and recover.go is a detour that
// opens a Record and a Writer itself. The list is meant to shrink, never
// to grow.
var storeImporters = []string{
	"harness/harness.go",  // builds the stores the runtime and the harness share
	"harness/recover.go",  // settles the calls a stopped Daemon left open
	"harness/sessions.go", // names store.ListQuery, which Runner.Sessions takes
}

// boundaryProblems reports any forbidden import found in a file of apps/desktop:
// - no package under apps/desktop may import gotato's internal/ packages, with one
// exception: a _test.go file may import internal/testkit, and nothing else under internal/;
// - no package under harness/ or cmd/gotato-run/ may import the window package or mygo;
// - contract imports no package of this repository;
// - timeline imports no client, window, harness/... or mygo; client imports no window,
// harness/... or mygo; window imports no harness/...;
// - the runtime's store package is imported only by the files of storeImporters and by tests;
// - the package harness itself, apart from its tests, may import neither models/catalog,
// models/provider nor harness/accounts: it reaches models through the interface it declares.
func boundaryProblems(rel string, imports []string) []string {
	var problems []string
	slash := filepath.ToSlash(rel)
	headless := strings.HasPrefix(slash, "harness/") || strings.HasPrefix(slash, "cmd/gotato-run/")
	harnessRoot := path.Dir(slash) == "harness" && !strings.HasSuffix(slash, "_test.go")
	for _, path := range imports {
		if strings.HasPrefix(slash, "contract/") && hasPrefixOrEq(path, rootModule) {
			problems = append(problems, rel+" imports "+path+"; contract imports no package of this repository")
		}
		inTimeline, inClient, inWindow := strings.HasPrefix(slash, "timeline/"), strings.HasPrefix(slash, "client/"), strings.HasPrefix(slash, "window/")
		if (inTimeline || inClient || inWindow) && hasPrefixOrEq(path, desktopModule+"/harness") {
			problems = append(problems, rel+" imports "+path+"; a UI package reaches the harness through the Daemon's routes only")
		}
		if (inTimeline || inClient) && (hasPrefixOrEq(path, desktopModule+"/window") || hasPrefixOrEq(path, mygoModule)) {
			problems = append(problems, rel+" imports "+path+"; timeline and client stay free of the window and UI toolkit")
		}
		if inTimeline && hasPrefixOrEq(path, desktopModule+"/client") {
			problems = append(problems, rel+" imports "+path+"; timeline stays free of the client")
		}
		if hasPrefixOrEq(path, storeModule) && !strings.HasSuffix(slash, "_test.go") && !slices.Contains(storeImporters, slash) {
			problems = append(problems, rel+" imports "+path+"; the harness reaches the runtime through host.Runner, and storeImporters is meant to shrink")
		}
		testKit := path == testkitModule && strings.HasSuffix(slash, "_test.go")
		if hasPrefixOrEq(path, rootModule+"/internal") && !testKit {
			problems = append(problems, rel+" imports "+path+"; apps/desktop may use Gotato through its public API only")
		}
		if headless && (hasPrefixOrEq(path, desktopModule+"/window") || hasPrefixOrEq(path, "github.com/egoist/mygo")) {
			problems = append(problems, rel+" imports "+path+"; the harness and headless command stay free of the window and UI toolkit")
		}
		if harnessRoot && (hasPrefixOrEq(path, catalogModule) || hasPrefixOrEq(path, providerModule) || hasPrefixOrEq(path, desktopModule+"/harness/accounts")) {
			problems = append(problems, rel+" imports "+path+"; the package harness reaches models through its Models interface")
		}
	}
	return problems
}

func hasPrefixOrEq(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

// TestBoundaries enforces that apps/desktop imports only the public API of the
// Gotato runtime (never internal/, apart from internal/testkit in a test) and
// that the harness and headless command remain independent of the native
// window and UI toolkit.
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
		{"harness/accounts/setup.go", []string{rootModule + "/core", providerModule}, 0},
		{"harness/local/local.go", []string{desktopModule + "/harness/accounts"}, 0},
		{"harness/rig_test.go", []string{desktopModule + "/harness/accounts"}, 0},
		{"harness/agents.go", []string{providerModule}, 1},
		{"harness/agents.go", []string{catalogModule}, 1},
		{"harness/harness.go", []string{desktopModule + "/harness/accounts"}, 1},
		{"cmd/gotato-desktop/main.go", []string{rootModule + "/core", desktopModule + "/window", "github.com/egoist/mygo"}, 0},
		{"window/chat.go", []string{rootModule + "/internal/text"}, 1},
		{"harness/accounts/setup.go", []string{rootModule + "/internal/hostlink"}, 1},
		{"harness/rig_test.go", []string{testkitModule}, 0},
		{"window/chat_test.go", []string{testkitModule, rootModule + "/core"}, 0},
		{"harness/rig.go", []string{testkitModule}, 1},
		{"harness/rig_test.go", []string{rootModule + "/internal/text"}, 1},
		{"harness/rig_test.go", []string{testkitModule + "/sub"}, 1},
		{"harness/accounts/setup.go", []string{desktopModule + "/window"}, 1},
		{"harness/accounts/setup.go", []string{"github.com/egoist/mygo/ui"}, 1},
		{"cmd/gotato-run/main.go", []string{desktopModule + "/window"}, 1},
		{"cmd/gotato-run/main.go", []string{"github.com/egoist/mygo"}, 1},
		{"contract/daemon.go", []string{"time", "encoding/json"}, 0},
		{"contract/daemon.go", []string{rootModule + "/runtime/record"}, 1},
		{"timeline/timeline.go", []string{rootModule + "/core", desktopModule + "/contract"}, 0},
		{"timeline/timeline.go", []string{desktopModule + "/client"}, 1},
		{"timeline/timeline.go", []string{desktopModule + "/window"}, 1},
		{"timeline/timeline.go", []string{desktopModule + "/harness/accounts"}, 1},
		{"timeline/timeline.go", []string{"github.com/egoist/mygo/ui"}, 1},
		{"client/client.go", []string{desktopModule + "/contract", desktopModule + "/timeline"}, 0},
		{"client/client.go", []string{desktopModule + "/window"}, 1},
		{"client/client.go", []string{desktopModule + "/harness"}, 1},
		{"client/client.go", []string{"github.com/egoist/mygo"}, 1},
		{"window/chat.go", []string{desktopModule + "/client", desktopModule + "/timeline", "github.com/egoist/mygo/ui"}, 0},
		{"window/chat.go", []string{desktopModule + "/harness"}, 1},
		{"window/chat.go", []string{desktopModule + "/harness/accounts"}, 1},
		{"harness/recover.go", []string{storeModule}, 0},
		{"harness/prompt.go", []string{storeModule}, 1},
		{"harness/accounts/setup.go", []string{storeModule}, 1},
		{"window/chat.go", []string{storeModule}, 1},
		{"harness/newfile.go", []string{storeModule}, 1},
		{"harness/recover_test.go", []string{storeModule}, 0},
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

// TestHarnessTierCarriesNoUI checks the whole dependency closure of the
// harness and of the headless command, which is what a deployment carries: no
// package of the window or of the UI toolkit is in it.
func TestHarnessTierCarriesNoUI(t *testing.T) {
	if testing.Short() {
		t.Skip("lists the dependencies with the go command")
	}
	out, err := exec.Command("go", "list", "-deps", "./cmd/gotato-run", "./harness/...").Output()
	if err != nil {
		t.Fatalf("go list -deps: %v", err)
	}
	deps := strings.Fields(string(out))
	if !slices.Contains(deps, desktopModule+"/harness") {
		t.Fatalf("the closure of ./harness/... lacks the package harness: %v", deps)
	}
	for _, dep := range deps {
		if hasPrefixOrEq(dep, mygoModule) || hasPrefixOrEq(dep, desktopModule+"/window") {
			t.Errorf("the harness tier depends on %s; it carries no UI package", dep)
		}
	}
}
