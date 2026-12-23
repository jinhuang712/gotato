package core

import (
	"fmt"
	"go/build"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

const modulePath = "github.com/jinhuang712/gotato"

// allowedImports is the layering of the shipped packages: for each package
// (a path relative to the module root), the only packages of this repository
// its non-test code may import, again as paths relative to the root. It is
// the real import graph, written down. An edge missing from the table fails
// TestLayering, and so does an entry no code uses any more; so a change of
// the graph is a change of this table, made on purpose and seen in review.
//
// internal/text, internal/hostlink and internal/recordlink are the shared
// packages of internal/ (standard library only): the first is text helpers, the
// second the calls the core hands the host that runs its Sessions and the
// layers that store their Events, and those the layers below the host hand it
// (decision 048), the third the calls a Record
// hands the writer that stores it and the compaction that reads it back. The rest of
// internal/ is our test tools, which no shipped package may import, and so
// never appear here.
//
// adapters/mcp and adapters/http are modules of their own, but they are shipped
// packages, so they are held to the same table: adapters/mcp may import models,
// core and the text helpers and nothing else, and adapters/http the layers up to
// host.
//
// models, the vocabulary of a model call, and models/wire are the module
// models, which imports nothing of this repository and holds that rule in its
// own boundary test; here they are the lowest layer and a package beside the
// layers that the rows name.
var allowedImports = map[string][]string{
	"core":           {"internal/hostlink", "internal/text", "models", "core/ref"},
	"runtime/record": {"core", "internal/hostlink", "internal/recordlink", "internal/text", "models"},
	// compaction sits on the Record: it decides when and how a Session's
	// history shrinks, and reads back what it moved out of the Context. The
	// Record never imports it.
	"runtime/compaction":      {"core", "core/ref", "internal/hostlink", "internal/recordlink", "internal/text", "models", "runtime/record"},
	"runtime/store":           {"core", "internal/hostlink", "internal/recordlink", "internal/text", "models", "runtime/record"}, // text.NewID: a removed Record's tomb is named with a random identifier
	"core/ref":                {},
	"runtime/store/storetest": {"core", "models", "runtime/record", "runtime/store"},
	// profile is optional: the definitions a host runs, and where they come from
	// (decision 044). It sits between the host and the layers below it, and
	// imports no host.
	"runtime/profile": {"core", "internal/hostlink", "models", "runtime/compaction", "runtime/record", "runtime/store"},
	"runtime/host":    {"core", "internal/hostlink", "models", "runtime/compaction", "runtime/profile", "runtime/record", "runtime/host/internal/clock", "runtime/host/internal/heartbeat", "runtime/host/internal/runs", "runtime/host/internal/warm", "runtime/store"},
	// runtime/host/internal holds the parts of the Runner (decision 048): each is
	// standard library only, or the core, and none imports another.
	"runtime/host/internal/clock":           {},
	"runtime/host/internal/clock/clocktest": {"runtime/host/internal/clock"}, // the clock a test moves by hand
	"runtime/host/internal/heartbeat":       {"runtime/host/internal/clock", "internal/text", "models", "runtime/store"},
	"runtime/host/internal/runs":            {"runtime/host/internal/warm"},
	"runtime/host/internal/warm":            {"runtime/host/internal/clock"},
	"adapters/http":                         {"core", "runtime/compaction", "runtime/host", "models", "runtime/record", "runtime/store"},
	"adapters/mcp":                          {"core", "internal/text", "models"},
}

// layerOrder is the order of the layers of decision 050, from the lowest: a
// package imports its own layer and the ones before it, never one after it, so
// store cannot import profile or host, record cannot import compaction or
// store, and core cannot import any of them, nor models import core. A sub-package (runtime/host/internal/warm,
// runtime/store/storetest) is in the layer of the longest entry that is its path or a
// prefix of it, so core/ref is a layer of its own below core.
var layerOrder = []string{"core/ref", "models", "core", "runtime/record", "runtime/compaction", "runtime/store", "runtime/profile", "runtime/host"}

// beside lists the packages that sit beside the layers and import down: no
// layer may import them. Every package under adapters/ is one of them.
var beside = []string{"models/wire", "models/catalog", "models/provider", "internal/testkit"}

// layerOf returns the position of pkg's layer in layerOrder, or -1 for a
// package that is in none.
func layerOf(pkg string) int {
	rank, longest := -1, 0
	for i, layer := range layerOrder {
		if (pkg == layer || strings.HasPrefix(pkg, layer+"/")) && len(layer) > longest {
			rank, longest = i, len(layer)
		}
	}
	return rank
}

// orderProblems returns one message for each import of pkg that points up the
// layers, or that a layer makes of a package beside them. imported is the full
// list of import paths of pkg's non-test code.
func orderProblems(pkg string, imported []string) []string {
	rank := layerOf(pkg)
	if rank < 0 {
		return nil
	}
	var problems []string
	for _, path := range imported {
		rel, ok := strings.CutPrefix(path, modulePath+"/")
		if !ok {
			continue
		}
		if slices.Contains(beside, rel) || strings.HasPrefix(rel, "adapters/") {
			problems = append(problems, fmt.Sprintf("%s (layer %s) imports %s, which sits beside the layers and imports down: no layer imports it", pkg, layerOrder[rank], rel))
		} else if up := layerOf(rel); up > rank {
			problems = append(problems, fmt.Sprintf("%s (layer %s) imports %s (layer %s): imports point down runtime/host -> runtime/profile -> runtime/store -> runtime/compaction -> runtime/record -> core -> models -> core/ref, never up", pkg, layerOrder[rank], rel, layerOrder[up]))
		}
	}
	return problems
}

// standardOnly lists the packages that may import the standard library alone
// from outside this repository: the core, and the shared package it uses.
var standardOnly = []string{"core", "internal/text", "core/ref"}

// sharedInternal are the shared packages of internal/, the only ones a row of
// allowedImports may name: every other package under internal/, the test kit
// internal/testkit among them, is a test tool.
var sharedInternal = []string{"internal/hostlink", "internal/recordlink", "internal/text"}

// TestLayering enforces plan/decisions/010 (a light library): dependencies point inward: every shipped
// package imports only what allowedImports lists for it, the core and the
// shared package of internal/ use the standard library alone, and the module
// root holds no Go package.
func TestLayering(t *testing.T) {
	t.Parallel()
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Dir(filepath.Dir(file)) // the module root: documents, and directories of packages
	if files, _ := filepath.Glob(filepath.Join(root, "*.go")); len(files) > 0 {
		t.Fatalf("the module root holds Go files %v; every package lives in a directory", files)
	}

	// Every package that ships must be in the table, so a new one cannot
	// slip past it.
	shipped := append(modulePackages(t, root), "adapters/http", "adapters/mcp")
	for _, rel := range shipped {
		if _, ok := allowedImports[rel]; !ok {
			t.Errorf("package %s is not in allowedImports (core/layering_test.go); add it with the in-repo packages it may import", rel)
		}
	}

	for rel, allowed := range allowedImports {
		for _, dep := range allowed {
			if strings.HasPrefix(dep, "internal/") && !slices.Contains(sharedInternal, dep) {
				t.Errorf("allowedImports lets %s import %s, a test tool of internal/ (such as internal/testkit) that no shipped package may import", rel, dep)
			}
		}
		imported := importsOf(t, filepath.Join(root, filepath.FromSlash(rel)))
		for _, problem := range layeringProblems(rel, imported, allowed) {
			t.Error(problem)
		}
		for _, problem := range orderProblems(rel, imported) {
			t.Error(problem)
		}
		if slices.Contains(standardOnly, rel) {
			for _, path := range imported {
				if !strings.HasPrefix(path, modulePath+"/") && strings.Contains(strings.SplitN(path, "/", 2)[0], ".") {
					t.Errorf("%s imports %q; it may import only the standard library and the packages of this repository that allowedImports lists", rel, path)
				}
			}
		}
	}

	// A shared package of internal/ imports the standard library only.
	for _, shared := range []string{"text", "hostlink", "recordlink"} {
		for _, path := range importsOf(t, filepath.Join(root, "internal", shared)) {
			if strings.Contains(path, ".") {
				t.Errorf("internal/%s imports %q; it may import only the standard library", shared, path)
			}
		}
	}
}

// layeringProblems returns one message for each edge of pkg that the table
// does not allow, and one for each allowed edge that pkg does not use. imported
// is the full list of import paths of pkg's non-test code.
func layeringProblems(pkg string, imported, allowed []string) []string {
	var problems []string
	used := map[string]bool{}
	for _, path := range imported {
		rel, ok := strings.CutPrefix(path, modulePath+"/")
		if !ok {
			continue
		}
		used[rel] = true
		if !slices.Contains(allowed, rel) {
			problems = append(problems, fmt.Sprintf(
				"%s imports %s, which allowedImports does not list for it; change the code so that it does not, or, if the dependency is meant, extend the table in core/layering_test.go and say why in the commit (tools under internal/ may never be added)",
				pkg, rel))
		}
	}
	for _, rel := range allowed {
		if !used[rel] {
			problems = append(problems, fmt.Sprintf(
				"allowedImports lists %s for %s, but it no longer imports it; remove the entry so that the table stays the real graph",
				rel, pkg))
		}
	}
	return problems
}

// importsOf returns the import paths of the non-test code of the package in dir.
func importsOf(t *testing.T, dir string) []string {
	t.Helper()
	pkg, err := build.ImportDir(dir, 0)
	if err != nil {
		t.Fatalf("%s: %v", dir, err)
	}
	return pkg.Imports
}

// modulePackages returns the packages of the root module that ship, as paths
// relative to root: every directory with Go code except internal/ (our test
// tools and the shared package) and adapters/ (a module of its own, checked by
// name). A nested module (harness, apps/desktop, bench/refservice) sits
// above the layers, and is skipped.
func modulePackages(t *testing.T, root string) []string {
	t.Helper()
	seen := map[string]bool{}
	var rels []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			name := entry.Name()
			if path != root && (name == "testdata" || name == "vendor" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")) {
				return fs.SkipDir
			}
			if path != root {
				if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
					return fs.SkipDir
				}
			}
			rel, _ := filepath.Rel(root, path)
			for _, outer := range []string{"adapters", "internal"} {
				if rel == outer || strings.HasPrefix(rel, outer+string(filepath.Separator)) {
					return fs.SkipDir
				}
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		dir := filepath.Dir(path)
		if dir == root || seen[dir] {
			return nil
		}
		seen[dir] = true
		rel, _ := filepath.Rel(root, dir)
		rels = append(rels, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatalf("walking the module tree: %v", err)
	}
	return rels
}

// TestLayeringProblems tests the check itself: an edge outside the table, an
// edge to a test tool, and a stale entry each fail, and the real edges pass.
func TestLayeringProblems(t *testing.T) {
	t.Parallel()
	p := func(rel string) string { return modulePath + "/" + rel }
	cases := []struct {
		name     string
		imported []string
		allowed  []string
		want     int
		contains string
	}{
		{"exact", []string{"fmt", p("core"), "gopkg.in/yaml.v3"}, []string{"core"}, 0, ""},
		{"edge outside the table", []string{p("core"), p("runtime/store")}, []string{"core"}, 1, "extend the table"},
		{"test tool", []string{p("internal/reftasks")}, []string{}, 1, "internal/reftasks"},
		{"test kit", []string{p("internal/testkit")}, []string{}, 1, "internal/testkit"},
		{"stale entry", []string{p("core")}, []string{"core", "runtime/store"}, 1, "remove the entry"},
	}
	for _, tc := range cases {
		got := layeringProblems("pkg", tc.imported, tc.allowed)
		if len(got) != tc.want {
			t.Errorf("%s: %d problems %v, want %d", tc.name, len(got), got, tc.want)
			continue
		}
		if tc.want > 0 && !strings.Contains(got[0], tc.contains) {
			t.Errorf("%s: message %q lacks %q", tc.name, got[0], tc.contains)
		}
	}
}

// TestOrderProblems tests the order check: each import that points up the
// layers fails (store to host or profile, record to compaction or store, compaction to store, core to any of
// them), so does a layer's import of a package beside the layers, and the
// imports that point down, or stay in the layer, pass.
func TestOrderProblems(t *testing.T) {
	t.Parallel()
	p := func(rel string) string { return modulePath + "/" + rel }
	cases := []struct {
		pkg      string
		imported []string
		want     int
	}{
		{"runtime/host", []string{p("runtime/profile"), p("runtime/store"), p("runtime/record"), p("core"), p("core/ref"), p("runtime/host/internal/warm")}, 0},
		{"runtime/profile", []string{p("runtime/store"), p("runtime/record"), p("core")}, 0},
		{"runtime/store", []string{p("runtime/record"), p("core")}, 0},
		{"runtime/store/storetest", []string{p("runtime/store"), p("runtime/record")}, 0},
		{"runtime/record", []string{p("core"), p("core/ref"), p("internal/text")}, 0},
		{"runtime/compaction", []string{p("runtime/record"), p("core"), p("core/ref"), p("models")}, 0},
		{"core", []string{p("models"), p("core/ref"), p("internal/hostlink"), p("internal/text")}, 0},
		{"models", []string{p("core/ref")}, 0},
		{"models/wire", []string{p("models")}, 0},
		{"adapters/http", []string{p("runtime/host"), p("runtime/store")}, 0},
		{"runtime/store", []string{p("runtime/host")}, 1},
		{"runtime/store", []string{p("runtime/profile")}, 1},
		{"runtime/record", []string{p("runtime/store")}, 1},
		{"runtime/record", []string{p("runtime/compaction")}, 1},
		{"runtime/compaction", []string{p("runtime/store")}, 1},
		{"core", []string{p("runtime/record")}, 1},
		{"core", []string{p("runtime/store"), p("runtime/profile"), p("runtime/host")}, 3},
		{"core/ref", []string{p("core")}, 1},
		{"core/ref", []string{p("models")}, 1},
		{"models", []string{p("core")}, 1},
		{"models", []string{p("runtime/record"), p("runtime/host")}, 2},
		{"runtime/host/internal/warm", []string{p("runtime/host")}, 0}, // the layer itself: the table of allowedImports keeps parts from importing their host
		{"runtime/host", []string{p("models/wire")}, 1},
		{"runtime/profile", []string{p("adapters/http")}, 1},
		{"runtime/record", []string{p("internal/testkit")}, 1},
	}
	for _, tc := range cases {
		if got := orderProblems(tc.pkg, tc.imported); len(got) != tc.want {
			t.Errorf("%s importing %v: %d problems %v, want %d", tc.pkg, tc.imported, len(got), got, tc.want)
		}
	}
}
