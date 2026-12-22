package mcp_test

import (
	"context"
	"os/exec"
	"sync/atomic"
	"testing"

	gmcp "github.com/jinhuang712/gotato/adapters/mcp"
)

// A stdio server has the process its command started, from the connect to the
// close. A server reached another way has none here.
func TestPID(t *testing.T) {
	t.Parallel()
	for _, tc := range allTransports {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			set := newSet(t, tc.make(t, newServer()))
			if pid := set.PID(); pid != 0 {
				t.Fatalf("PID before the connect = %d", pid)
			}
			specs(t, set)
			if pid := set.PID(); (pid != 0) != (tc.name == "stdio") {
				t.Fatalf("PID while connected = %d", pid)
			}
			if err := set.Close(); err != nil && tc.name != "stdio" {
				t.Fatal(err)
			}
			if pid := set.PID(); pid != 0 {
				t.Fatalf("PID after the close = %d", pid)
			}
		})
	}
}

func TestPIDIsOfTheCommand(t *testing.T) {
	t.Parallel()
	var started atomic.Pointer[exec.Cmd]
	set := newSet(t, commandOf(&started))
	if _, err := set.Tools(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, want := set.PID(), started.Load().Process.Pid; got != want {
		t.Fatalf("PID = %d, want %d", got, want)
	}
}

func commandOf(started *atomic.Pointer[exec.Cmd]) gmcp.Transport {
	return gmcp.StdioCommand(func() *exec.Cmd {
		cmd := serverCommand()
		started.Store(cmd)
		return cmd
	})
}
