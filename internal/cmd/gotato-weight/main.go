// Command gotato-weight counts what a user of Gotato learns and depends on,
// the weight of decision 053: the terms of docs/runtime/GLOSSARY.md, and the exported names
// and the settings of the shipped packages. It prints one line per package and
// the totals. B13 in docs/runtime/plan/GOALS.md tracks the totals.
//
//	go run ./internal/cmd/gotato-weight [repository root]
//
// An exported name is a package-level exported identifier, or an exported
// method of an exported type. A setting is an exported field of an exported
// struct whose name ends in Config or Policy, or an exported function that
// returns a type whose name ends in Option.
//
// The names come in seven kinds. Two are known by the file that declares them:
// an Extension is declared in a package's extensions.go, and is what a team
// implements; an Event is declared in events.go or eventkinds.go, and is what
// a user reads. A method counts with its type. The others are known by their
// declaration: an error is a variable named Err… or a constant of type
// ErrorCode, a value is any other constant or variable, a type is a type, and
// a function or a method is a call, unless the method is one of an Extension
// its type says it implements (see implements.go): then it is an
// implementation, a name the Extension already taught. The calls are what a
// user has to learn to use Gotato, and the number that Keep subtracting
// watches first.
//
// A re-export, a name that only names the declaration of the same name in
// another package (an alias type, a constant or variable set to it, a
// function that only returns its call), is one name to learn, and counts
// only where it is declared (see reexport.go).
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

// weight is what one package weighs: its exported names by kind, and its
// settings.
type weight struct {
	kinds    [kindCount]int
	settings int
}

// names is the number of exported names, of every kind.
func (w *weight) names() int {
	n := 0
	for _, k := range w.kinds {
		n += k
	}
	return n
}

// The files that declare a package's Extensions and its Events.
const (
	extensionsFile = "extensions.go"
	eventsFile     = "events.go"
	eventKindsFile = "eventkinds.go"
)

// kind says what a name is, by the file that declares it or its type.
type kind int

const (
	kindExtension kind = iota
	kindEvent
	kindError
	kindValue
	kindType
	kindImplementation
	kindCall
	kindCount
)

// kindNames are the columns of the report, in the order of the kinds.
var kindNames = [kindCount]string{"extensions", "events", "errors", "values", "types", "implements", "calls"}

// kindOfFile is the kind of the names a file declares, when the file decides
// it: ok is false for a file that is neither a package's Extensions nor its
// Events.
func kindOfFile(path string) (k kind, ok bool) {
	switch filepath.Base(path) {
	case extensionsFile:
		return kindExtension, true
	case eventsFile, eventKindsFile:
		return kindEvent, true
	}
	return 0, false
}

// kindOr is the kind the file decides, and otherwise the kind of the
// declaration.
func kindOr(path string, declared kind) kind {
	if k, ok := kindOfFile(path); ok {
		return k
	}
	return declared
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
	terms, err := countTerms(filepath.Join(root, "docs", "runtime", "GLOSSARY.md"))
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
	idx := &index{types: kindsOfTypes(sources), implemented: implemented(sources, modulePrefix(root))}
	pkgs := map[string]*weight{}
	for _, src := range sources {
		w := pkgs[src.pkg]
		if w == nil {
			w = &weight{}
			pkgs[src.pkg] = w
		}
		count(src, idx, w)
	}
	return pkgs, nil
}

// index is what the count of a method needs to know of its type.
type index struct {
	// types is the kind of the types that are Extensions or Events, by
	// package and name.
	types map[string]kind
	// implemented is the methods of the Extensions a type says it implements,
	// by the type's package and name.
	implemented map[string]map[string]bool
}

// kindOfMethod is the kind of a method of the type named recv in pkg.
func (idx *index) kindOfMethod(pkg, recv, name string) kind {
	if k, ok := idx.types[pkg+"."+recv]; ok {
		return k
	}
	if idx.implemented[pkg+"."+recv][name] {
		return kindImplementation
	}
	return kindCall
}

// kindsOfTypes gives the kind of every type that is an Extension or an Event,
// by package and name: a method counts with its type, wherever it is declared.
func kindsOfTypes(sources []source) map[string]kind {
	types := map[string]kind{}
	for _, src := range sources {
		for _, spec := range typeSpecs(src.file) {
			if k, ok := kindOfFile(src.path); ok {
				types[src.pkg+"."+spec.Name.Name] = k
			}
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
	fmt.Printf("%-16s %6s", "package", "names")
	for _, name := range kindNames {
		fmt.Printf(" %10s", name)
	}
	fmt.Printf(" %9s\n", "settings")
	var total weight
	for _, p := range names {
		w := pkgs[p]
		for k, n := range w.kinds {
			total.kinds[k] += n
		}
		total.settings += w.settings
		printRow(p, w)
	}
	printRow("total", &total)
	fmt.Printf("terms in GLOSSARY.md   %d\n", terms)
}

// printRow prints the weight of one package, or of all.
func printRow(label string, w *weight) {
	fmt.Printf("%-16s %6d", label, w.names())
	for _, n := range w.kinds {
		fmt.Printf(" %10d", n)
	}
	fmt.Printf(" %9d\n", w.settings)
}

// count adds the exported names and the settings of one file to w.
func count(src source, idx *index, w *weight) {
	for _, decl := range src.file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			countFunc(d, src, idx, w)
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				countSpec(spec, d.Tok, src.path, w)
			}
		}
	}
}

// countFunc adds an exported function, or an exported method of an exported
// type, to w, and a setting when the function returns an Option. A method has
// the kind its type gives it (see kindOfMethod), and a function the kind of
// its file, or is a call.
func countFunc(d *ast.FuncDecl, src source, idx *index, w *weight) {
	if !d.Name.IsExported() || reexportsFunc(d) {
		return
	}
	if d.Recv != nil {
		if recv := receiverName(d.Recv.List[0].Type); ast.IsExported(recv) {
			w.kinds[idx.kindOfMethod(src.pkg, recv, d.Name.Name)]++
		}
		return
	}
	w.kinds[kindOr(src.path, kindCall)]++
	if d.Type.Results != nil && len(d.Type.Results.List) == 1 && strings.HasSuffix(typeName(d.Type.Results.List[0].Type), "Option") {
		w.settings++
	}
}

// countSpec adds the exported names of a type or value declaration to w, and
// the settings of a Config or Policy struct. tok says whether a value is a
// constant or a variable.
func countSpec(spec ast.Spec, tok token.Token, path string, w *weight) {
	switch s := spec.(type) {
	case *ast.TypeSpec:
		if !s.Name.IsExported() || reexportsType(s) {
			return
		}
		w.kinds[kindOr(path, kindType)]++
		w.settings += settingsOf(s)
	case *ast.ValueSpec:
		for i, name := range s.Names {
			if name.IsExported() && !reexportsValue(s, i) {
				w.kinds[kindOr(path, valueKind(tok, name.Name, s.Type))]++
			}
		}
	}
}

// valueKind says whether a constant or a variable is an error: a variable
// named Err…, or a constant of type ErrorCode. Any other is a value.
func valueKind(tok token.Token, name string, typ ast.Expr) kind {
	if tok == token.VAR && strings.HasPrefix(name, "Err") {
		return kindError
	}
	if tok == token.CONST && typ != nil && typeName(typ) == "ErrorCode" {
		return kindError
	}
	return kindValue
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
