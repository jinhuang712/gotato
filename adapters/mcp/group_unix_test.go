//go:build unix

package mcp_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	gmcp "github.com/jinhuang712/gotato/adapters/mcp"
)

// launched is a stdio server that started another process and leaves it behind,
// as a launcher such as npx can. pid returns that process.
func launched(t *testing.T, prepare func(*exec.Cmd)) (transport gmcp.Transport, pid func() int) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "pid")
	transport = gmcp.StdioCommand(func() *exec.Cmd {
		server := serverCommand()
		cmd := exec.Command("sh", "-c", `sleep 60 & echo $! > "$1"; exec "$0"`, server.Path, file)
		cmd.Env = server.Env
		prepare(cmd)
		return cmd
	})
	return transport, func() int {
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(text)))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
		return pid
	}
}

func runs(pid int) bool { return !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }

func TestCloseEndsWhatTheServerStarted(t *testing.T) {
	t.Parallel()
	transport, started := launched(t, func(*exec.Cmd) {})
	set := newSet(t, transport)
	if _, err := set.Tools(context.Background()); err != nil {
		t.Fatal(err)
	}
	pid := started()
	if !runs(pid) {
		t.Fatal("what the server started does not run")
	}
	if err := set.Close(); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); runs(pid); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("what the server started runs after the close")
		}
	}
}

// A host that sets how the command starts keeps the say over its processes: a
// process it left in its own group is never signaled as a group.
func TestCloseLeavesTheProcessesOfAHostThatSetHowTheyStart(t *testing.T) {
	t.Parallel()
	transport, started := launched(t, func(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{} })
	set := newSet(t, transport)
	if _, err := set.Tools(context.Background()); err != nil {
		t.Fatal(err)
	}
	pid := started()
	if err := set.Close(); err != nil {
		t.Fatal(err)
	}
	if !runs(pid) {
		t.Fatal("the close ended a process of a group that is not the adapter's")
	}
}
