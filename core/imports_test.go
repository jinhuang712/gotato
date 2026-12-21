package core

import (
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// readersAndWriters are the standard packages that reach a file, the network
// or a database, each with the packages under it. The agent holds its Session
// in memory and does no reads and no writes; a Transcript, a Store or a Tool
// given to it does them.
var readersAndWriters = []string{"os", "io/fs", "path/filepath", "net", "net/http", "database/sql"}

// readWriteProblems returns one message for each import of the non-test code
// of core that reaches a file, the network or a database.
func readWriteProblems(imported []string) []string {
	var problems []string
	for _, path := range imported {
		if slices.ContainsFunc(readersAndWriters, func(p string) bool { return path == p || strings.HasPrefix(path, p+"/") }) {
			problems = append(problems, "core imports "+path+"; the agent does no reads and no writes")
		}
	}
	return problems
}

// No non-test file of core imports a package that reads or writes.
func TestCoreDoesNoReadsOrWrites(t *testing.T) {
	t.Parallel()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("no caller")
	}
	for _, problem := range readWriteProblems(importsOf(t, filepath.Dir(file))) {
		t.Error(problem)
	}
}

// TestReadWriteProblems tests the check itself.
func TestReadWriteProblems(t *testing.T) {
	t.Parallel()
	cases := []struct {
		imported []string
		want     int
	}{
		{[]string{"context", "encoding/json", "io", "runtime/debug", modulePath + "/models"}, 0},
		{[]string{"os"}, 1},
		{[]string{"os/exec"}, 1},
		{[]string{"io/fs", "path/filepath"}, 2},
		{[]string{"net/http", "net"}, 2},
		{[]string{"database/sql/driver"}, 1},
		{[]string{"osx", "network"}, 0},
	}
	for _, tc := range cases {
		if got := readWriteProblems(tc.imported); len(got) != tc.want {
			t.Errorf("%v: %d problems %v, want %d", tc.imported, len(got), got, tc.want)
		}
	}
}
