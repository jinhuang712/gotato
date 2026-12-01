package main

import (
	"go/ast"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// A type says which Extensions it implements with a declaration the compiler
// checks:
//
//	var _ gotato.Transcript = (*Record)(nil)
//
// The methods a type has for such an Extension are not names of their own:
// they are exported because the interface is, and a user who knows the
// Extension knows them. implemented finds them.

// implemented gives, for each type that declares it implements an Extension,
// the names of the methods of those Extensions, by the type's package and
// name. prefix is the import path of the repository root with a slash, which
// turns an import into a package's directory.
func implemented(sources []source, prefix string) map[string]map[string]bool {
	methods := extensionMethods(sources, prefix)
	out := map[string]map[string]bool{}
	for _, src := range sources {
		imports := importDirs(src.file, prefix)
		for _, spec := range blankVars(src.file) {
			extension := refKey(spec.Type, src.pkg, imports)
			typ := src.pkg + "." + assertedType(spec.Values[0])
			if out[typ] == nil {
				out[typ] = map[string]bool{}
			}
			for name := range methods[extension] {
				out[typ][name] = true
			}
		}
	}
	return out
}

// extensionMethods gives the method names of every interface that an
// extensions.go declares, with those of the interfaces it embeds, by package
// and name. An alias an extensions.go declares (type Model = core.Model) has
// the methods of the interface it names.
func extensionMethods(sources []source, prefix string) map[string]map[string]bool {
	own := map[string]map[string]bool{}
	embedded := map[string][]string{}
	aliases := map[string]string{}
	for _, src := range sources {
		if k, ok := kindOfFile(src.path); ok && k == kindExtension {
			readExtensions(src, prefix, own, embedded, aliases)
		}
	}
	addAliased(own, aliases)
	addEmbedded(own, embedded)
	return own
}

// readExtensions adds the interfaces of one extensions.go to own and
// embedded, and its aliases to aliases, each by package and name.
func readExtensions(src source, prefix string, own map[string]map[string]bool, embedded map[string][]string, aliases map[string]string) {
	imports := importDirs(src.file, prefix)
	for _, spec := range typeSpecs(src.file) {
		key := src.pkg + "." + spec.Name.Name
		if spec.Assign.IsValid() {
			aliases[key] = refKey(spec.Type, src.pkg, imports)
		} else if iface, ok := spec.Type.(*ast.InterfaceType); ok {
			own[key], embedded[key] = methodsOf(iface, src.pkg, imports)
		}
	}
}

// addAliased gives each alias the methods of the interface it names.
func addAliased(own map[string]map[string]bool, aliases map[string]string) {
	for key, target := range aliases {
		if methods, ok := own[target]; ok {
			own[key] = methods
		}
	}
}

// methodsOf returns the names of the methods an interface declares, and the
// interfaces it embeds, each as a package and a name.
func methodsOf(iface *ast.InterfaceType, pkg string, imports map[string]string) (names map[string]bool, embedded []string) {
	names = map[string]bool{}
	for _, field := range iface.Methods.List {
		if len(field.Names) == 0 {
			embedded = append(embedded, refKey(field.Type, pkg, imports))
		}
		for _, name := range field.Names {
			names[name.Name] = true
		}
	}
	return names, embedded
}

// addEmbedded adds to each interface the methods of those it embeds.
func addEmbedded(own map[string]map[string]bool, embedded map[string][]string) {
	for key, refs := range embedded {
		for _, ref := range refs {
			for name := range own[ref] {
				own[key][name] = true
			}
		}
	}
}

// blankVars returns the declarations of file of the form var _ T = value.
func blankVars(file *ast.File) []*ast.ValueSpec {
	var out []*ast.ValueSpec
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.VAR {
			continue
		}
		for _, spec := range gen.Specs {
			value, ok := spec.(*ast.ValueSpec)
			if ok && len(value.Names) == 1 && value.Names[0].Name == "_" && value.Type != nil && len(value.Values) == 1 {
				out = append(out, value)
			}
		}
	}
	return out
}

// refKey is the package and name a type expression names: Name is of pkg, and
// alias.Name of the package the file imports as alias.
func refKey(e ast.Expr, pkg string, imports map[string]string) string {
	switch t := e.(type) {
	case *ast.Ident:
		return pkg + "." + t.Name
	case *ast.SelectorExpr:
		if x, ok := t.X.(*ast.Ident); ok {
			return imports[x.Name] + "." + t.Sel.Name
		}
	}
	return ""
}

// assertedType is the type a value of an assertion has: T for (*T)(nil), T{},
// &T{} and T(nil).
func assertedType(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.CallExpr:
		return assertedType(t.Fun)
	case *ast.ParenExpr:
		return assertedType(t.X)
	case *ast.StarExpr:
		return assertedType(t.X)
	case *ast.UnaryExpr:
		return assertedType(t.X)
	case *ast.CompositeLit:
		return assertedType(t.Type)
	case *ast.Ident:
		return t.Name
	}
	return ""
}

// importDirs gives the directory of each package of this repository that file
// imports, by the name the file uses for it.
func importDirs(file *ast.File, prefix string) map[string]string {
	out := map[string]string{}
	for _, spec := range file.Imports {
		full, err := strconv.Unquote(spec.Path.Value)
		if err != nil || prefix == "" || !strings.HasPrefix(full, prefix) {
			continue
		}
		dir := strings.TrimPrefix(full, prefix)
		name := path.Base(dir)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		out[name] = filepath.FromSlash(dir)
	}
	return out
}

// modulePrefix is the import path of the module at root with a slash, read
// from its go.mod, and "" when there is none.
func modulePrefix(root string) string {
	b, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return ""
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		if rest, ok := strings.CutPrefix(line, "module "); ok {
			return strings.TrimSpace(rest) + "/"
		}
	}
	return ""
}
