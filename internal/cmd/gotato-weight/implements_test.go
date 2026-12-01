package main

import (
	"go/parser"
	"go/token"
	"testing"
)

// parse makes a source of a package directory and a file name from Go text.
func parse(t *testing.T, pkg, name, text string) source {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), name, text, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	return source{pkg: pkg, path: pkg + "/" + name, file: file}
}

// A method of an Extension on a type that declares it implements the
// Extension is an implementation; any other method of the type is a call, and
// so is every method of a type that declares nothing.
func TestAMethodOfADeclaredExtensionIsAnImplementation(t *testing.T) {
	const prefix = "example.com/mod/"
	sources := []source{
		parse(t, "core", "extensions.go", `package core
type Reader interface{ Read() string }
type Store interface {
	Reader
	Write(string)
}`),
		parse(t, "disk", "disk.go", `package disk
import "example.com/mod/core"
type Disk struct{}
var _ core.Store = (*Disk)(nil)
func (*Disk) Read() string  { return "" }
func (*Disk) Write(string)  {}
func (*Disk) Sync()         {}
type Loose struct{}
func (Loose) Read() string { return "" }`),
	}
	idx := &index{types: kindsOfTypes(sources), implemented: implemented(sources, prefix)}
	for _, tc := range []struct {
		recv, method string
		want         kind
	}{
		{"Disk", "Write", kindImplementation},
		{"Disk", "Read", kindImplementation}, // from the interface Store embeds
		{"Disk", "Sync", kindCall},
		{"Loose", "Read", kindCall},
	} {
		if got := idx.kindOfMethod("disk", tc.recv, tc.method); got != tc.want {
			t.Errorf("%s.%s is kind %d, want %d", tc.recv, tc.method, got, tc.want)
		}
	}
}

// The type an assertion names is read from each form the value can take.
func TestAssertedTypeReadsEveryForm(t *testing.T) {
	for value, want := range map[string]string{"(*T)(nil)": "T", "T{}": "T", "&T{}": "T", "T(nil)": "T"} {
		expr, err := parser.ParseExpr(value)
		if err != nil {
			t.Fatal(err)
		}
		if got := assertedType(expr); got != want {
			t.Errorf("assertedType(%s) = %q, want %q", value, got, want)
		}
	}
}

// A type that declares it implements an alias of an Extension implements the
// Extension the alias names.
func TestAnAliasOfAnExtensionHasItsMethods(t *testing.T) {
	const prefix = "example.com/mod/"
	sources := []source{
		parse(t, "core", "extensions.go", `package core
type Store interface{ Write(string) }`),
		parse(t, "gotato", "extensions.go", `package gotato
import "example.com/mod/core"
type Store = core.Store`),
		parse(t, "disk", "disk.go", `package disk
import "example.com/mod/gotato"
type Disk struct{}
var _ gotato.Store = (*Disk)(nil)
func (*Disk) Write(string) {}`),
	}
	idx := &index{types: kindsOfTypes(sources), implemented: implemented(sources, prefix)}
	if got := idx.kindOfMethod("disk", "Disk", "Write"); got != kindImplementation {
		t.Errorf("Disk.Write is kind %d, want an implementation", got)
	}
}
