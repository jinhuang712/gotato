package local

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// How many goroutines run at once belongs to the program that serves a Daemon,
// which may do more than that.
//
//nolint:paralleltest // GOMAXPROCS belongs to the whole process.
func TestServingADaemonLeavesTheProcessorsToTheProgram(t *testing.T) {
	// A data directory that is a file has it end before it serves.
	file := filepath.Join(t.TempDir(), "data")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	was := runtime.GOMAXPROCS(1)
	defer runtime.GOMAXPROCS(was)
	if err := ServeDaemon(Dirs{Data: file, Global: t.TempDir(), Run: t.TempDir()}, nil, io.Discard); err == nil {
		t.Fatal("a Daemon served a data directory that is a file")
	}
	if got := runtime.GOMAXPROCS(0); got != 1 {
		t.Errorf("%d goroutines may run at once after it, want the 1 of the program", got)
	}
}
