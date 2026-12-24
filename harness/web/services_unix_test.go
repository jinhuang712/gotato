//go:build unix

package web

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/jinhuang712/gotato/internal/testkit"
)

// What a command of the person's own started ends with the search, whether the
// search was stopped or answered.
func TestACommandLeavesNothingBehind(t *testing.T) {
	for name, command := range map[string]string{
		"stopped":                       "sleep 60 & echo $! > \"$QUERY\"; wait",
		"answered":                      "sleep 60 >/dev/null 2>&1 & echo $! > \"$QUERY\"; echo found",
		"answered with its output held": "sleep 60 & echo $! > \"$QUERY\"; echo found",
	} {
		pidFile := filepath.Join(t.TempDir(), "pid")
		ctx, cancel := context.WithCancel(t.Context())
		var pid int
		started := make(chan struct{})
		go func() {
			defer close(started)
			testkit.Eventually(t, "the child to start", func() bool {
				raw, _ := os.ReadFile(pidFile)
				pid, _ = strconv.Atoi(strings.TrimSpace(string(raw)))
				return pid > 0
			})
			if name == "stopped" {
				cancel()
			}
		}()
		text, err := runCommand(ctx, command, pidFile)
		<-started
		cancel()
		if name != "stopped" && (text != "found" || err != nil) || name == "stopped" && !errors.Is(err, context.Canceled) {
			t.Errorf("%s: runCommand = %q, %v", name, text, err)
		}
		t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
		testkit.Eventually(t, "the child to end, "+name, func() bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) })
	}
}

// A command that fails is told with its exit code and its own words.
func TestACommandThatFailsSaysWhy(t *testing.T) {
	text, err := runCommand(t.Context(), "echo found; echo no such service >&2; exit 3", "")
	if text != "" || err == nil || err.Error() != "exit status 3 no such service" {
		t.Errorf("runCommand = %q, %v", text, err)
	}
}

// Of a command that prints without end, the start is held and no more.
func TestACommandsOutputIsBounded(t *testing.T) {
	var s start
	piece := []byte(strings.Repeat("长", 1000))
	for range 100 {
		if n, err := s.Write(piece); n != len(piece) || err != nil {
			t.Fatalf("Write = %d, %v", n, err)
		}
	}
	if s.Len() != commandBytes+1 {
		t.Errorf("%d bytes are held, want %d", s.Len(), commandBytes+1)
	}
	text, err := runCommand(t.Context(), "yes 长 | head -c 100000", "")
	if err != nil || len(text) > commandBytes || len(text) < commandBytes-4 || strings.Contains(text, "\uFFFD") {
		t.Errorf("runCommand gave %d bytes, %v", len(text), err)
	}
}
