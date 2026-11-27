// Command gotato-weight counts what a user of Gotato learns and depends on,
// the weight of decision 053: the terms of GLOSSARY.md, and the exported names
// and the settings of the shipped packages. It prints one line per package and
// the totals. B13 in plan/GOALS.md tracks the totals.
//
//	go run ./internal/cmd/gotato-weight [repository root]
//
// An exported name is a package-level exported identifier, or an exported
// method of an exported type. A setting is an exported field of an exported
// struct whose name ends in Config or Policy, or an exported function that
// returns a type whose name ends in Option.
//
// The names come in three kinds, by the file that declares them. An Extension
// is declared in a package's extensions.go, and is what a team implements. An
// Event is declared in events.go or eventkinds.go, and is what a user reads. A
// method counts with its type. The rest is what a user calls, and is the
// number that Keep subtracting watches.
package main

import (
	"bufio"
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// skipped are the directories that hold no shipped package: our test tools,
// the applications, the reference service, the notes and the worktrees.
var skipped = map[string]bool{"internal": true, "examples": true, "bench": true, "notes": true, "testdata": true, ".claude": true, ".git": true, "bin": true}

// maxGlossaryLineBytes is the longest line of GLOSSARY.md that countTerms reads.
const maxGlossaryLineBytes = 1 << 20

// weight is what one package weighs: its exported names, how many of them are
// Extensions and Events, and its settings.
type weight struct{ names, extensions, events, settings int }

// The files that declare a package's Extensions and its Events.
const (
	extensionsFile = "extensions.go"
	eventsFile     = "events.go"
	eventKindsFile = "eventkinds.go"
)

// kind says what a name is, by the file that declares it or its type.
type kind int

const (
	kindRest kind = iota
	kindExtension
	kindEvent
)

// kindOfFile is the kind of the names a file declares.
func kindOfFile(path string) kind {
	switch filepath.Base(path) {
	case extensionsFile:
		return kindExtension
	case eventsFile, eventKindsFile:
		return kindEvent
	}
	return kindRest
}

// source is one parsed file of a shipped package.
type source struct {
	pkg  string // the package's directory, relative to the root
	path string
	file *ast.File
}

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	terms, err := countTerms(filepath.Join(root, "GLOSSARY.md"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	pkgs, err := weighPackages(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	printReport(pkgs, terms)
}

// weighPackages walks the shipped packages under root and counts the weight of each, by directory.
func weighPackages(root string) (map[string]*weight, error) {
	sources, err := parsePackages(root)
	if err != nil {
		return nil, err
	}
	types := kindsOfTypes(sources)
	pkgs := map[string]*weight{}
	for _, src := range sources {
		w := pkgs[src.pkg]
		if w == nil {
			w = &weight{}
			pkgs[src.pkg] = w
		}
		count(src, types, w)
	}
	return pkgs, nil
}

// kindsOfTypes gives the kind of every type, by package and name: a method
// counts with its type, wherever it is declared.
func kindsOfTypes(sources []source) map[string]kind {
	types := map[string]kind{}
	for _, src := range sources {
		for _, spec := range typeSpecs(src.file) {
			types[src.pkg+"."+spec.Name.Name] = kindOfFile(src.path)
		}
	}
	return types
}

// typeSpecs returns the type declarations of a file.
func typeSpecs(file *ast.File) []*ast.TypeSpec {
	var out []*ast.TypeSpec
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range gen.Specs {
			if t, ok := spec.(*ast.TypeSpec); ok {
				out = append(out, t)
			}
		}
	}
	return out
}

// parsePackages parses the files of the shipped packages under root.
func parsePackages(root string) ([]source, error) {
	var sources []source
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && skipped[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		src, ok, err := parseSource(root, path)
		if ok {
			sources = append(sources, src)
		}
		return err
	})
	return sources, err
}

// parseSource parses one file of a shipped package. ok is false for a file
// that is not Go, is a test, or belongs to a main package.
func parseSource(root, path string) (src source, ok bool, err error) {
	if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
		return source{}, false, nil
	}
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
	if err != nil {
		return source{}, false, err
	}
	if f.Name.Name == "main" {
		return source{}, false, nil
	}
	rel, _ := filepath.Rel(root, filepath.Dir(path))
	return source{pkg: rel, path: path, file: f}, true, nil
}

// printReport prints one line per package, the totals and the number of terms.
func printReport(pkgs map[string]*weight, terms int) {
	names := make([]string, 0, len(pkgs))
	for p := range pkgs {
		names = append(names, p)
	}
	sort.Strings(names)
	var total weight
	const row = "%-22s %6d %11d %7d %6d %9d\n"
	fmt.Printf("%-22s %6s %11s %7s %6s %9s\n", "package", "names", "extensions", "events", "rest", "settings")
	for _, p := range names {
		w := pkgs[p]
		total.names += w.names
		total.extensions += w.extensions
		total.events += w.events
		total.settings += w.settings
		fmt.Printf(row, p, w.names, w.extensions, w.events, w.names-w.extensions-w.events, w.settings)
	}
	fmt.Printf(row, "total", total.names, total.extensions, total.events, total.names-total.extensions-total.events, total.settings)
	fmt.Printf("terms in GLOSSARY.md   %d\n", terms)
}

// add counts n names of kind k in w.
func (w *weight) add(n int, k kind) {
	w.names += n
	switch k {
	case kindExtension:
		w.extensions += n
	case kindEvent:
		w.events += n
	}
}

// count adds the exported names and the settings of one file to w. types
// holds the kind of every type, by package and name.
func count(src source, types map[string]kind, w *weight) {
	of := kindOfFile(src.path)
	for _, decl := range src.file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			countFunc(d, src.pkg, of, types, w)
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				countSpec(spec, of, w)
			}
		}
	}
}

// countFunc adds an exported function, or an exported method of an exported
// type, to w, and a setting when the function returns an Option. A method has
// the kind of its type, and a function the kind of its file.
func countFunc(d *ast.FuncDecl, pkg string, of kind, types map[string]kind, w *weight) {
	if !d.Name.IsExported() {
		return
	}
	if d.Recv != nil {
		if recv := receiverName(d.Recv.List[0].Type); ast.IsExported(recv) {
			w.add(1, types[pkg+"."+recv])
		}
		return
	}
	w.add(1, of)
	if d.Type.Results != nil && len(d.Type.Results.List) == 1 && strings.HasSuffix(typeName(d.Type.Results.List[0].Type), "Option") {
		w.settings++
	}
}

// countSpec adds the exported names of a type or value declaration to w, and
// the settings of a Config or Policy struct.
func countSpec(spec ast.Spec, of kind, w *weight) {
	switch s := spec.(type) {
	case *ast.TypeSpec:
		if !s.Name.IsExported() {
			return
		}
		w.add(1, of)
		w.settings += settingsOf(s)
	case *ast.ValueSpec:
		w.add(exported(s.Names), of)
	}
}

// settingsOf counts the exported fields of a struct type whose name ends in
// Config or Policy.
func settingsOf(s *ast.TypeSpec) int {
	st, ok := s.Type.(*ast.StructType)
	if !ok || !strings.HasSuffix(s.Name.Name, "Config") && !strings.HasSuffix(s.Name.Name, "Policy") {
		return 0
	}
	n := 0
	for _, field := range st.Fields.List {
		n += exported(field.Names)
	}
	return n
}

// exported counts the exported identifiers among names.
func exported(names []*ast.Ident) int {
	n := 0
	for _, name := range names {
		if name.IsExported() {
			n++
		}
	}
	return n
}

// receiverName is the type a method is declared on, without a pointer or type parameters.
func receiverName(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.StarExpr:
		return receiverName(t.X)
	case *ast.IndexExpr:
		return receiverName(t.X)
	case *ast.IndexListExpr:
		return receiverName(t.X)
	case *ast.Ident:
		return t.Name
	}
	return ""
}

// typeName is the last name of a type expression, such as Option for gotato.Option.
func typeName(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.StarExpr:
		return typeName(t.X)
	case *ast.SelectorExpr:
		return t.Sel.Name
	case *ast.Ident:
		return t.Name
	}
	return ""
}

// countTerms counts the rows of the tables in GLOSSARY.md, one term to a row.
func countTerms(path string) (int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	n := 0
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, maxGlossaryLineBytes), maxGlossaryLineBytes)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "| ") && !strings.HasPrefix(line, "| Term ") {
			n++
		}
	}
	return n, sc.Err()
}
