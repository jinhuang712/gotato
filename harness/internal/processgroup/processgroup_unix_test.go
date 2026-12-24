//go:build unix

package processgroup

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
)

func startShell(t *testing.T, line string) *Group {
	t.Helper()
	g, err := Start(exec.Command("sh", "-c", line))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { g.Kill() })
	return g
}

// A group goes on after its first process, and its end is that of the last.
func TestAGroupLivesAsLongAsOneOfItsProcesses(t *testing.T) {
	t.Parallel()
	g := startShell(t, "sleep 60 & exit 3")
	<-g.Exited()
	if code := g.ExitCode(); code != 3 {
		t.Errorf("exit code = %d, want 3", code)
	}
	select {
	case <-g.Gone():
		t.Fatal("the group is gone while a process of it runs")
	default:
	}
	if !g.Stop() {
		t.Error("the group did not end")
	}
	<-g.Gone()
	if !g.Stop() || !g.Kill() {
		t.Error("a group that is gone counts as one that did not end")
	}
}

// A process that does not listen to the first signal is killed.
func TestAGroupThatIgnoresTheFirstSignalIsKilled(t *testing.T) {
	t.Parallel()
	ready := filepath.Join(t.TempDir(), "ready")
	g := startShell(t, "trap '' TERM; : > '"+ready+"'; while :; do sleep 0.1; done")
	testkit.Eventually(t, "the trap", func() bool { _, err := os.Stat(ready); return err == nil })
	if !g.Stop() {
		t.Fatal("the group did not end")
	}
	if code := g.ExitCode(); code != contract.SignalExitBase+int(syscall.SIGKILL) {
		t.Errorf("exit code = %d, want that of SIGKILL", code)
	}
}
