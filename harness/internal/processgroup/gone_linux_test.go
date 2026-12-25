package processgroup

import (
	"os/exec"
	"strconv"
	"syscall"
	"testing"

	"github.com/jinhuang712/gotato/internal/testkit"
)

// join starts a command in the group of g and returns its process ID. Nobody
// waits for it before the test ends, as nobody does for an orphan in a container
// without an init.
func join(t *testing.T, g *Group, name string, args ...string) string {
	t.Helper()
	orphan := exec.Command(name, args...)
	orphan.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pgid: g.PID()}
	if err := orphan.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = orphan.Wait() })
	return strconv.Itoa(orphan.Process.Pid)
}

// A process that ended and that nobody waits for keeps no group.
func TestAGroupIsGoneOnceNothingOfItRuns(t *testing.T) {
	t.Parallel()
	g := startShell(t, "sleep 60")
	join(t, g, "sleep", "60")
	if !g.Stop() {
		t.Fatal("the group did not end")
	}
	if !exists(g.PID()) {
		t.Error("the system waited for the orphan, which this test does itself")
	}
}

// What ended does not hide what still runs beside it.
func TestAGroupLivesBesideAProcessThatEnded(t *testing.T) {
	t.Parallel()
	g := startShell(t, "sleep 60 & exit 0")
	<-g.Exited()
	orphan, group := join(t, g, "true"), strconv.Itoa(g.PID())
	testkit.Eventually(t, "the orphan to end", func() bool {
		in, ended := groupOf(orphan)
		return in == group && ended
	})
	if runner, ended := look(group); runner == "" || runner == orphan || ended {
		t.Errorf("look = %q, ended %t, want the one that runs", runner, ended)
	}
	select {
	case <-g.Gone():
		t.Error("the group is gone while a process of it runs")
	default:
	}
}
