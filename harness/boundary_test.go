package harness_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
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
	harnessModule  = rootModule + "/harness"
	desktopModule  = rootModule + "/apps/desktop"
	catalogModule  = rootModule + "/models/catalog"
	providerModule = rootModule + "/models/provider"
	storeModule    = rootModule + "/runtime/store"
	testkitModule  = rootModule + "/internal/testkit"
	mygoModule     = "github.com/egoist/mygo"
	// commandModule is the module of the commands and of the optional MCP
	// adapter, nested in this one's folder.
	commandModule    = harnessModule + "/cmd"
	mcpAdapterModule = rootModule + "/adapters/mcp"
	mcpSDKModule     = "github.com/modelcontextprotocol/go-sdk"
	// sameOriginPackage is the one rule about redirects, which every HTTP
	// client that sends a person's keys follows. It knows nothing of a Daemon.
	sameOriginPackage = harnessModule + "/internal/sameorigin"
	// contractPackage is the names that the Daemon and a Client share.
	contractPackage = harnessModule + "/contract"
	// wordingPackage writes the text a model reads, and reads the facts of a
	// notice and of a message back, for the harness and a Client alike.
	wordingPackage = harnessModule + "/wording"
)

// optionalModules are what the harness reaches through its ToolProvider port, so
// that a program without MCP carries none of it.
var optionalModules = []string{commandModule, mcpAdapterModule, mcpSDKModule}

// storeImporters are the files of the harness that may import the runtime's
// store package, apart from test files. The harness reaches the runtime through
// host.Runner: config.go opens the store the Runner is given, sessions.go
// names a type the Runner's own API takes, and writer.go reads authoritative
// stored Records/holders and performs CAS-guarded settled/post-close title
// writes (crash settlement goes through host.Runner.Settle). The list is meant
// to shrink, never to grow.
var storeImporters = []string{
	"config.go",   // names the store a program gives, and opens one when it gives none
	"writer.go",   // reads stored Records/holders and writes CAS-guarded settled/post-close titles
	"sessions.go", // names store.ListQuery, which Runner.Sessions takes
}

// boundaryProblems reports any forbidden import found in a file of the harness:
// - no package of the harness may import gotato's internal/ packages, with one
// exception: a _test.go file may import internal/testkit, and nothing else under internal/;
// - no package of the harness may import apps/desktop or mygo;
// - no package of the harness, tests included, may import what optionalModules lists;
// - contract imports no package of this repository;
// - wording imports, of the harness, only contract;
// - client and timeline import, of the harness, only contract, client sameOriginPackage too, and timeline wording;
// - the runtime's store package is imported only by the files of storeImporters and by tests;
// - the package harness itself, apart from its tests, may import neither models/catalog,
// models/provider nor harness/accounts: it reaches models through the interface it declares.
func boundaryProblems(rel string, imports []string) []string {
	var problems []string
	slash := filepath.ToSlash(rel)
	harnessRoot := path.Dir(slash) == "." && !strings.HasSuffix(slash, "_test.go")
	for _, path := range imports {
		if strings.HasPrefix(slash, "contract/") && hasPrefixOrEq(path, rootModule) {
			problems = append(problems, rel+" imports "+path+"; contract imports no package of this repository")
		}
		if strings.HasPrefix(slash, "wording/") && hasPrefixOrEq(path, harnessModule) && !slices.Contains([]string{contractPackage, wordingPackage}, path) {
			problems = append(problems, rel+" imports "+path+"; a Client reads the facts of a message with wording, so it carries no more of the harness than the contract")
		}
		if strings.HasPrefix(slash, "client/") && hasPrefixOrEq(path, harnessModule) && path != contractPackage && path != sameOriginPackage {
			problems = append(problems, rel+" imports "+path+"; client reaches the harness through the Daemon's routes only")
		}
		if strings.HasPrefix(slash, "timeline/") && hasPrefixOrEq(path, harnessModule) && !slices.Contains([]string{contractPackage, harnessModule + "/timeline", wordingPackage}, path) {
			problems = append(problems, rel+" imports "+path+"; timeline is a Client's, and reads the Events, the contract and the facts of a message only")
		}
		if hasPrefixOrEq(path, storeModule) && !strings.HasSuffix(slash, "_test.go") && !slices.Contains(storeImporters, slash) {
			problems = append(problems, rel+" imports "+path+"; the harness reaches the runtime through host.Runner, and storeImporters is meant to shrink")
		}
		testKit := path == testkitModule && strings.HasSuffix(slash, "_test.go")
		if hasPrefixOrEq(path, rootModule+"/internal") && !testKit {
			problems = append(problems, rel+" imports "+path+"; the harness may use Gotato through its public API only")
		}
		if hasPrefixOrEq(path, desktopModule) || hasPrefixOrEq(path, mygoModule) {
			problems = append(problems, rel+" imports "+path+"; the harness and headless command stay free of the desktop app and UI toolkit")
		}
		if inAny(path, optionalModules) {
			problems = append(problems, rel+" imports "+path+"; the harness reaches MCP through its ToolProvider port")
		}
		if harnessRoot && (hasPrefixOrEq(path, catalogModule) || hasPrefixOrEq(path, providerModule) || hasPrefixOrEq(path, harnessModule+"/accounts")) {
			problems = append(problems, rel+" imports "+path+"; the package harness reaches models through its Models interface")
		}
	}
	return problems
}

func hasPrefixOrEq(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

// inAny reports whether path is in one of modules.
func inAny(path string, modules []string) bool {
	return slices.ContainsFunc(modules, func(module string) bool { return hasPrefixOrEq(path, module) })
}

// isNestedModule reports whether dir is the root of a Go module.
func isNestedModule(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "go.mod"))
	return err == nil
}

// TestBoundaries enforces that the harness imports only the public API of the
// Gotato runtime (never internal/, apart from internal/testkit in a test) and
// that the harness remains independent of the desktop app, its UI toolkit and
// MCP. A module nested in its folder, such as cmd, checks its own.
func TestBoundaries(t *testing.T) {
	t.Parallel()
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
			if path != root && (name == "testdata" || name == "vendor" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || isNestedModule(path)) {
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
	t.Parallel()
	cases := []struct {
		rel     string
		imports []string
		want    int
	}{
		{"accounts/setup.go", []string{rootModule + "/core", providerModule}, 0},
		{"local/local.go", []string{harnessModule + "/accounts"}, 0},
		{"rig_test.go", []string{harnessModule + "/accounts"}, 0},
		{"agents.go", []string{providerModule}, 1},
		{"agents.go", []string{catalogModule}, 1},
		{"harness.go", []string{harnessModule + "/accounts"}, 1},
		{"accounts/setup.go", []string{rootModule + "/internal/hostlink"}, 1},
		{"rig_test.go", []string{testkitModule}, 0},
		{"rig.go", []string{testkitModule}, 1},
		{"rig_test.go", []string{rootModule + "/internal/text"}, 1},
		{"rig_test.go", []string{testkitModule + "/sub"}, 1},
		{"accounts/setup.go", []string{desktopModule + "/window"}, 1},
		{"accounts/setup.go", []string{"github.com/egoist/mygo/ui"}, 1},
		{"cli/command.go", []string{rootModule + "/core", harnessModule, harnessModule + "/local", harnessModule + "/client"}, 0},
		{"cli/command.go", []string{desktopModule + "/window"}, 1},
		{"cli/command.go", []string{"github.com/egoist/mygo"}, 1},
		{"local/local.go", []string{commandModule + "/mcp"}, 1},
		{"local/mcp_test.go", []string{commandModule + "/mcp/mcppool"}, 1},
		{"mcp.go", []string{mcpAdapterModule}, 1},
		{"mcp_test.go", []string{mcpSDKModule + "/mcp"}, 1},
		{"contract/daemon.go", []string{"time", "encoding/json"}, 0},
		{"contract/daemon.go", []string{rootModule + "/runtime/record"}, 1},
		{"contract/daemon.go", []string{harnessModule + "/client"}, 1},
		{"client/client.go", []string{contractPackage, rootModule + "/core"}, 0},
		{"wording/said.go", []string{rootModule + "/models", contractPackage}, 0},
		{"wording/said_test.go", []string{wordingPackage}, 0},
		{"wording/said.go", []string{harnessModule + "/timeline"}, 1},
		{"wording/said.go", []string{harnessModule}, 1},
		{"client/client.go", []string{sameOriginPackage}, 0},
		{"client/client.go", []string{harnessModule + "/internal/settingsfile"}, 1},
		{"client/client.go", []string{harnessModule + "/timeline"}, 1},
		{"timeline/timeline.go", []string{rootModule + "/core", contractPackage}, 0},
		{"timeline/state_test.go", []string{harnessModule + "/timeline"}, 0},
		{"timeline/timeline.go", []string{harnessModule + "/client"}, 1},
		{"timeline/timeline.go", []string{harnessModule}, 1},
		{"timeline/timeline.go", []string{"github.com/egoist/mygo/ui"}, 1},
		{"client/client.go", []string{desktopModule + "/window"}, 1},
		{"client/client.go", []string{harnessModule}, 1},
		{"client/client.go", []string{harnessModule + "/local"}, 1},
		{"client/client.go", []string{"github.com/egoist/mygo"}, 1},
		{"writer.go", []string{storeModule}, 0},
		{"prompt.go", []string{storeModule}, 1},
		{"accounts/setup.go", []string{storeModule}, 1},
		{"newfile.go", []string{storeModule}, 1},
		{"writer_test.go", []string{storeModule}, 0},
	}
	for _, tc := range cases {
		got := boundaryProblems(tc.rel, tc.imports)
		if len(got) != tc.want {
			t.Errorf("%s with %v: got %d problems (%v), want %d", tc.rel, tc.imports, len(got), got, tc.want)
		}
	}
	if !slices.Equal(boundaryProblems("cli/command.go", nil), nil) {
		t.Error("expected empty problems for empty imports")
	}
}

// TestHarnessTierCarriesNoUIAndNoMCP checks the whole dependency closure of the
// harness, its tests included: no package of the desktop app, of the UI toolkit
// or of MCP is in it, and go.mod asks for no module of them.
func TestHarnessTierCarriesNoUIAndNoMCP(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("lists the dependencies with the go command")
	}
	out, err := exec.Command("go", "list", "-deps", "-test", "./...").Output()
	if err != nil {
		t.Fatalf("go list -deps -test: %v", err)
	}
	forbidden := append([]string{mygoModule, desktopModule}, optionalModules...)
	deps := strings.Fields(string(out))
	if !slices.Contains(deps, harnessModule) || !slices.Contains(deps, harnessModule+"/cli") {
		t.Fatalf("the closure of ./... lacks the package harness or the shared command: %v", deps)
	}
	for _, dep := range deps {
		if inAny(dep, forbidden) {
			t.Errorf("the harness tier depends on %s; it carries no package of the desktop app, the UI toolkit or MCP", dep)
		}
	}
	mod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	for word := range strings.FieldsSeq(string(mod)) {
		if inAny(word, forbidden) {
			t.Errorf("go.mod asks for %s; a program without MCP downloads none of it", word)
		}
	}
}
