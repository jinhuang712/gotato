//go:build unix

package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// loginShell is a shell whose profile runs the given lines, set as the
// person's, with a PATH of its own.
func loginShell(t *testing.T, profile string) {
	t.Helper()
	shell := filepath.Join(t.TempDir(), "shell")
	script := "#!/bin/sh\nPATH=/mine/bin:/usr/bin:/bin\n" + profile + "\neval \"$2\"\necho Goodbye\n"
	if err := os.WriteFile(shell, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHELL", shell)
	t.Setenv("PATH", "/usr/bin:/bin")
}

// What a profile prints beside is no part of the PATH.
func TestTheLoginPathLeavesAGreetingOut(t *testing.T) {
	loginShell(t, "echo Welcome")
	adoptLoginPath()
	if got := os.Getenv("PATH"); got != "/mine/bin:/usr/bin:/bin" {
		t.Errorf("the PATH is %q", got)
	}
}

// A program that a profile leaves running holds the shell's output open, and the
// PATH is there all the same.
func TestTheLoginPathWaitsForNoProgramOfTheProfile(t *testing.T) {
	left := filepath.Join(t.TempDir(), "pid")
	loginShell(t, "sleep 20 &\necho $! > '"+left+"'")
	t.Cleanup(func() {
		pid, err := os.ReadFile(left)
		if err != nil {
			t.Error(err)
			return
		}
		if n, err := strconv.Atoi(strings.TrimSpace(string(pid))); err == nil && n > 1 {
			_ = syscall.Kill(n, syscall.SIGKILL)
		}
	})
	began := time.Now()
	adoptLoginPath()
	if took := time.Since(began); took >= loginPathWait {
		t.Errorf("the PATH came after %v", took)
	}
	if got := os.Getenv("PATH"); got != "/mine/bin:/usr/bin:/bin" {
		t.Errorf("the PATH is %q", got)
	}
}
