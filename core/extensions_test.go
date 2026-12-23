package core

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// extensionsFile is the one file of a shipped package that declares its
// Extensions (decision 058): the exported interfaces and function types a team
// implements to extend Gotato.
const extensionsFile = "extensions.go"

// extensionPackages are the shipped packages a team builds on, as paths
// relative to the module root. The test helpers (internal/testkit,
// runtime/store/storetest) take functions of a test's own, which are not
// Extensions.
var extensionPackages = []string{
	"models", "core", "core/ref", "runtime/record", "runtime/compaction", "runtime/store", "runtime/profile", "runtime/host",
	"models/wire", "adapters/http", "adapters/mcp",
}

// notExtensions are the exported interfaces and function types of
// extensionPackages that are declared outside an extensions.go, keyed by
// package path and name, each with why a team does not implement it to extend
// Gotato.
// A function type whose name ends in Option is a setting and needs no entry.
var notExtensions = map[string]string{
	"core.Event":              "sealed: a type is an Event by embedding Header, and no other way",
	"core.PublicError":        "an error a Tool returns to say why it failed, not a default a team replaces",
	"core.Subscription":       "the queue a subscriber reads, not a default a team replaces",
	"core.ContextBuilderFunc": "adapts a function to the ContextBuilder Extension",
	"models.ToolProgressFunc": "a callback the Session hands a Tool",
}

// Every Extension is declared in its package's extensions.go, so what a team
// may extend is read in one file per package, and a new one is added on
// purpose.
func TestExtensionsAreDeclaredInOneFile(t *testing.T) {
	t.Parallel()
	root := moduleRoot(t)
	seen := map[string]bool{}
	for _, pkg := range extensionPackages {
		for name, file := range pluggableTypes(t, filepath.Join(root, pkg)) {
			key := pkg + "." + name
			seen[key] = true
			rel := pkg + "/" + file
			if _, listed := notExtensions[key]; listed {
				if file == extensionsFile {
					t.Errorf("%s is in notExtensions and declared in %s", key, rel)
				}
				continue
			}
			if file != extensionsFile {
				t.Errorf("%s is declared in %s: move it to %s/%s, or list it in notExtensions with a reason", key, rel, pkg, extensionsFile)
			}
		}
	}
	for key := range notExtensions {
		if !seen[key] {
			t.Errorf("notExtensions lists %s, which no shipped package declares", key)
		}
	}
}

// pluggableTypes returns the exported interfaces and function types that the
// non-test files of dir declare, each with the file that declares it. A
// function type whose name ends in Option is left out.
func pluggableTypes(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	paths, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range gen.Specs {
				if name, ok := pluggable(spec); ok {
					out[name] = filepath.Base(path)
				}
			}
		}
	}
	return out
}

// pluggable reports whether spec declares an exported interface, or an exported
// function type that is not an Option, and returns its name.
func pluggable(spec ast.Spec) (string, bool) {
	typ, ok := spec.(*ast.TypeSpec)
	if !ok || !typ.Name.IsExported() {
		return "", false
	}
	switch typ.Type.(type) {
	case *ast.InterfaceType:
		return typ.Name.Name, true
	case *ast.FuncType:
		return typ.Name.Name, !strings.HasSuffix(typ.Name.Name, "Option")
	}
	return "", false
}

// The check sees an interface outside extensions.go, and leaves an Option out.
func TestPluggableTypes(t *testing.T) {
	t.Parallel()
	found := pluggableTypes(t, filepath.Join(moduleRoot(t), "core"))
	for name, file := range map[string]string{"ContextBuilder": extensionsFile, "TurnStopper": extensionsFile, "Event": "events.go", "ContextBuilderFunc": "context.go"} {
		if found[name] != file {
			t.Errorf("%s is declared in %q, want %q", name, found[name], file)
		}
	}
	// An alias names a declaration of another package, and is not one.
	if file, ok := found["Model"]; ok {
		t.Errorf("the alias Model is found in %s", file)
	}
	inModels := pluggableTypes(t, filepath.Join(moduleRoot(t), "models"))
	if inModels["Model"] != extensionsFile || inModels["ToolProgressFunc"] != "tool.go" {
		t.Errorf("models: Model in %q, ToolProgressFunc in %q", inModels["Model"], inModels["ToolProgressFunc"])
	}
	if _, ok := found["SessionOption"]; ok {
		t.Error("an Option is a setting, and must not be found")
	}
}

// moduleRoot returns the directory that holds the packages.
func moduleRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("no caller")
	}
	return filepath.Dir(filepath.Dir(file))
}
