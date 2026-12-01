package core

import (
	"go/build"
	"strings"
	"testing"
)

// readersAndWriters are the packages that reach a file, a network or a
// database, each with the packages under it. The core holds values in memory,
// so none of its non-test files imports one.
var readersAndWriters = []string{"os", "io/fs", "path/filepath", "net", "database/sql"}

// TestCoreDoesNoReadsAndNoWrites fails when a non-test file of core imports
// a package that reads or writes.
func TestCoreDoesNoReadsAndNoWrites(t *testing.T) {
	pkg, err := build.ImportDir(".", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(pkg.Imports) == 0 {
		t.Fatal("core imports nothing: the check reads nothing")
	}
	for _, path := range pkg.Imports {
		if problem := readerOrWriter(path); problem != "" {
			t.Errorf("core imports %s, which %s; the core does no reads and no writes", path, problem)
		}
	}
}

// readerOrWriter returns why path reads or writes, or "" when it does not.
func readerOrWriter(path string) string {
	for _, banned := range readersAndWriters {
		if path == banned || strings.HasPrefix(path, banned+"/") {
			return "is or is under " + banned
		}
	}
	return ""
}

// The check catches each banned package and the packages under it, and lets
// the rest through.
func TestReaderOrWriter(t *testing.T) {
	for path, banned := range map[string]bool{
		"os": true, "os/exec": true, "io/fs": true, "path/filepath": true,
		"net": true, "net/http": true, "database/sql": true, "database/sql/driver": true,
		"io": false, "fmt": false, "context": false, "encoding/json": false, "network": false,
	} {
		if got := readerOrWriter(path) != ""; got != banned {
			t.Errorf("readerOrWriter(%q) banned = %v, want %v", path, got, banned)
		}
	}
}
