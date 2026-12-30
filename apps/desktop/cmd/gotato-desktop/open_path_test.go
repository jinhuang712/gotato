package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/internal/testkit"
)

// openWith puts a program in the place of the system's open: a script, or none for "".
func openWith(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	if script != "" {
		if err := os.WriteFile(filepath.Join(dir, "open"), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
}

// A file that no app opens is revealed, and the window says why it did not open.
func TestAFileThatDoesNotOpenIsRevealed(t *testing.T) {
	for name, script := range map[string]string{"no app opens it": "exit 1", "the system has no way to open it": ""} {
		t.Run(name, func(t *testing.T) {
			openWith(t, script)
			problems, revealed := make(chan string, 1), make(chan struct{}, 1)
			openPath(t.TempDir(), "/work/lease.pages", func(msg string) { problems <- msg }, func() { revealed <- struct{}{} })
			select {
			case <-revealed:
			case <-time.After(testkit.HangLimit):
				t.Fatal("the file was not revealed")
			}
			if msg := <-problems; !strings.HasPrefix(msg, "Could not open lease.pages: ") {
				t.Errorf("the window says %q", msg)
			}
		})
	}
}

// A file that opens is given to the system as it is, and is not revealed.
func TestAFileThatOpensIsNotRevealed(t *testing.T) {
	given := filepath.Join(t.TempDir(), "given")
	openWith(t, `printf %s "$*" > "`+given+`.part"; /bin/mv "`+given+`.part" "`+given+`"`)
	openPath(t.TempDir(), "/work/the lease.pdf", func(msg string) { t.Errorf("the window says %q", msg) }, func() { t.Error("the file was revealed") })
	testkit.Eventually(t, "the file to open", func() bool { _, err := os.Stat(given); return err == nil })
	if got, err := os.ReadFile(given); err != nil || string(got) != "/work/the lease.pdf" {
		t.Errorf("the system was given %q (%v)", got, err)
	}
}
