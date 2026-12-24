package testkit

import (
	"go/parser"
	"go/token"
	"testing"
)

// The texts of a file that somebody reads are those that make no plain Go error.
func TestReadTextsLeavesOutWhatADeveloperReads(t *testing.T) {
	const source = `package shop

import ("errors"; "fmt"; "log")

var (
	errClosed = errors.New("shop: closed")
	refused   = coded("shop: refused")
)

func open(err error) error {
	log.Printf("shop: %v", err)
	return fmt.Errorf("shop: open: %w", err)
}
`
	file, err := parser.ParseFile(token.NewFileSet(), "shop.go", source, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, lit := range readTexts(file) {
		if startsWithOneOf(map[string]bool{"shop": true}, lit) {
			got = append(got, lit.Value)
		}
	}
	if len(got) != 1 || got[0] != `"shop: refused"` {
		t.Errorf("texts somebody reads = %v, want the one of the coded error", got)
	}
}

// A program that ships a Model of this package does not link testing, whose
// flags it would show as its own.
func TestThePackageDoesNotImportTesting(t *testing.T) {
	for path, file := range shippedFiles(t, token.NewFileSet(), ".") {
		for _, imported := range file.Imports {
			if imported.Path.Value == `"testing"` {
				t.Errorf("%s imports testing", path)
			}
		}
	}
}
