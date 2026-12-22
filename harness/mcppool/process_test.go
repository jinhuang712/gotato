package mcppool

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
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

// A stdio server has numbers while it runs, and none before its start, after
// its stop, or over HTTP.
func TestProcessesOfTheServers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no ps")
	}
	t.Parallel()
	remote := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return echoServer("far") }, nil))
	t.Cleanup(remote.Close)
	dir := t.TempDir()
	writeServers(t, dir, map[string]any{"near": stdio("near", filepath.Join(dir, "log")), "far": map[string]any{"url": remote.URL}})
	p := newPool(t, dir)
	if got := p.Processes(t.Context()); len(got) != 0 {
		t.Fatalf("before a start = %+v", got)
	}
	for _, name := range []string{"near", "far"} {
		if info, err := p.Check(t.Context(), name); err != nil || info.State != contract.MCPStateConnected {
			t.Fatalf("%s = %+v (%v)", name, info, err)
		}
	}
	got := p.Processes(t.Context())
	if near := got["near"]; len(got) != 1 || near.PID == 0 || near.PID == os.Getpid() || near.MemoryBytes <= 0 {
		t.Fatalf("while running = %+v, want near alone", got)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if got := p.Processes(t.Context()); len(got) != 0 {
		t.Errorf("after the stop = %+v", got)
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
