// Package layercheck holds a package's files to the layers stated for them: a
// file may use a declaration of its own layer or of a lower one, never of a
// higher one. The packages that layer their files (core, record, compaction,
// store) state their layers in a layers_test.go and run this one check. The
// layers of the package models are stated beside those of core, since the
// module models imports nothing of this repository.
//
// It is a test tool: it imports the standard library only, and no shipped
// package imports it outside its tests.
package layercheck

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Check is what a test states about the layers of a package's files. The
// messages call Layers fileLayer and BackEdges knownBackEdges, which is what the
// tests call the variables they give.
type Check struct {
	// Dir is the package's folder, and the folder the test runs in when empty.
	Dir string
	// Package is the package's name.
	Package string
	// Layers gives the layer of every non-test file, from 1 up. A file that is
	// not listed is a problem, and so is a listed file that does not exist.
	Layers map[string]int
	// BackEdges lists the uses that point up, as "user -> used" with the
	// reason. A new upward use is a problem, and so is an entry that no
	// longer exists, so the list may only shrink.
	BackEdges map[string]string
	// Unit is the word the package uses for a layer in its messages: "layer"
	// when empty.
	Unit string
}

// Run checks the package, and fails t with one line for each problem.
func Run(t *testing.T, c Check) {
	t.Helper()
	problems, err := Problems(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, problem := range problems {
		t.Error(problem)
	}
}

// Problems returns what is wrong with the layers of the package, in a fixed
// order: the files with no layer and the listed files that do not exist, then
// the uses that point up, then the stale entries of BackEdges.
func Problems(c Check) ([]string, error) {
	c.Unit = cmp.Or(c.Unit, "layer")
	fset := token.NewFileSet()
	files, names, err := parseFiles(fset, c.Dir)
	if err != nil {
		return nil, err
	}
	out := listProblems(names, c)
	info := &types.Info{Uses: map[*ast.Ident]types.Object{}}
	conf := types.Config{Importer: importer.ForCompiler(fset, "source", nil)}
	pkg, err := conf.Check(c.Package, fset, files, info)
	if err != nil {
		return nil, err
	}
	return append(out, edgeProblems(upwardUses(fset, pkg, info, c.Layers), c)...), nil
}

// parseFiles parses the non-test Go files of dir and returns them with their
// base names.
func parseFiles(fset *token.FileSet, dir string) (files []*ast.File, names []string, err error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, nil, err
	}
	for _, p := range paths {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			return nil, nil, err
		}
		files = append(files, f)
		names = append(names, filepath.Base(p))
	}
	return files, names, nil
}

// listProblems says which files have no layer, and which listed files do not
// exist.
func listProblems(names []string, c Check) []string {
	var out []string
	for _, name := range names {
		if c.Layers[name] == 0 {
			out = append(out, fmt.Sprintf("%s has no %s; add it to fileLayer", name, c.Unit))
		}
	}
	var missing []string
	for name := range c.Layers {
		if !slices.Contains(names, name) {
			missing = append(missing, name)
		}
	}
	slices.Sort(missing)
	for _, name := range missing {
		out = append(out, fmt.Sprintf("fileLayer lists %s, which does not exist; remove it", name))
	}
	return out
}

// upwardUses returns every use, as "user -> used", of a declaration of pkg in
// a file of a higher layer than the file that uses it.
func upwardUses(fset *token.FileSet, pkg *types.Package, info *types.Info, layers map[string]int) map[string]bool {
	seen := map[string]bool{}
	for id, obj := range info.Uses {
		if obj.Pkg() != pkg || !obj.Pos().IsValid() {
			continue
		}
		user := filepath.Base(fset.Position(id.Pos()).Filename)
		used := filepath.Base(fset.Position(obj.Pos()).Filename)
		if user != used && layers[used] > layers[user] {
			seen[user+" -> "+used] = true
		}
	}
	return seen
}

// edgeProblems says which upward uses are new, and which entries of BackEdges
// no longer exist.
func edgeProblems(seen map[string]bool, c Check) []string {
	var fresh, stale []string
	for edge := range seen {
		if _, ok := c.BackEdges[edge]; !ok {
			fresh = append(fresh, edge)
		}
	}
	for edge := range c.BackEdges {
		if !seen[edge] {
			stale = append(stale, edge)
		}
	}
	slices.Sort(fresh)
	slices.Sort(stale)
	var out []string
	for _, edge := range fresh {
		out = append(out, fmt.Sprintf("%s points up (a file may use only its own %s or a lower one); move the declaration down or its user up", edge, c.Unit))
	}
	for _, edge := range stale {
		out = append(out, fmt.Sprintf("knownBackEdges lists %q, which no longer exists; remove it", edge))
	}
	return out
}
