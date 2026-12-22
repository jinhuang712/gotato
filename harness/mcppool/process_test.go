package mcppool

import (
	"os"
	"os/exec"
	"runtime"
	"testing"
	"time"
)

// A server's process is counted with all it started, so one begun through a
// launcher shows the work of its child.
func TestAProcessIsCountedWithItsChildren(t *testing.T) {
	t.Parallel()
	rows := parseProcesses([]byte("  10   1  1000  0.5\n 11 10 2000 1.5\n12 11 4000 2.0\n 20 1 9000 50.0\nPID PPID RSS %CPU\n 13 10 x 1\n"))
	if len(rows) != 4 {
		t.Fatalf("rows = %+v, want the 4 that can be read", rows)
	}
	got := processOf(rows, 10)
	if got == nil || got.PID != 10 || got.MemoryBytes != 7000*1024 || got.CPUPercent != 4 {
		t.Errorf("process = %+v, want 7000 KB and 4%%", got)
	}
	if gone := processOf(rows, 99); gone != nil {
		t.Errorf("a process that is gone = %+v", gone)
	}
}

// ps answers for a real process and the one it started.
func TestProcessRowsReadsRealProcesses(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no ps")
	}
	t.Parallel()
	cmd := exec.Command("sh", "-c", "sleep 30 & wait")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	alone, deadline := processOf(processRows(t.Context()), cmd.Process.Pid), time.Now().Add(5*time.Second)
	for alone == nil && time.Now().Before(deadline) {
		alone = processOf(processRows(t.Context()), cmd.Process.Pid)
	}
	if alone == nil || alone.MemoryBytes <= 0 {
		t.Fatalf("the process = %+v, want its memory", alone)
	}
	if own := processOf(processRows(t.Context()), os.Getpid()); own == nil || own.MemoryBytes <= alone.MemoryBytes {
		t.Errorf("this test = %+v, want more than its child's %+v", own, alone)
	}
}
