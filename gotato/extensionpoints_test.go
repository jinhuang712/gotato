package gotato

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
// extension points (decision 058): its Seams, the exported interfaces and
// function types a team implements to replace a default, and in the core the
// six stages of an Extension.
const extensionsFile = "extensions.go"

// extensionPackages are the shipped packages a team builds on, as paths
// relative to the module root. The test helpers (testkit, store/storetest)
// take functions of a test's own, which are not extension points.
var extensionPackages = []string{"gotato", "ref", "record", "store", "profile", "host", "model", "adapter/http", "adapter/mcp"}

// notExtensionPoints are the exported interfaces and function types of
// extensionPackages that are declared outside an extensions.go, keyed by
// package path and name, each with why a team does not plug its own in.
// A function type whose name ends in Option is a setting and needs no entry.
var notExtensionPoints = map[string]string{
	"gotato.Event":              "sealed: a type is an Event by embedding Header, and no other way",
	"gotato.PublicError":        "an error a Tool returns to say why it failed, not a default a team replaces",
	"gotato.Subscription":       "the queue a subscriber reads, not a default a team replaces",
	"gotato.ContextBuilderFunc": "adapts a function to the ContextBuilder Seam",
	"gotato.ToolProgressFunc":   "a callback the Session hands a Tool",
}

// Every extension point is declared in its package's extensions.go, so what a
// team may plug into is read in one file per package, and a new one is added on
// purpose.
func TestExtensionPointsAreDeclaredInOneFile(t *testing.T) {
	root := moduleRoot(t)
	seen := map[string]bool{}
	for _, pkg := range extensionPackages {
		for name, file := range pluggableTypes(t, filepath.Join(root, pkg)) {
			key := pkg + "." + name
			seen[key] = true
			rel := pkg + "/" + file
			if _, listed := notExtensionPoints[key]; listed {
				if file == extensionsFile {
					t.Errorf("%s is in notExtensionPoints and declared in %s", key, rel)
				}
				continue
			}
			if file != extensionsFile {
				t.Errorf("%s is declared in %s: move it to %s/%s, or list it in notExtensionPoints with a reason", key, rel, pkg, extensionsFile)
			}
		}
	}
	for key := range notExtensionPoints {
		if !seen[key] {
			t.Errorf("notExtensionPoints lists %s, which no shipped package declares", key)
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
	found := pluggableTypes(t, filepath.Join(moduleRoot(t), "gotato"))
	for name, file := range map[string]string{"Model": extensionsFile, "TurnStopper": extensionsFile, "Event": "events.go", "ContextBuilderFunc": "context.go"} {
		if found[name] != file {
			t.Errorf("%s is declared in %q, want %q", name, found[name], file)
		}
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
