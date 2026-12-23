package desktop_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models/catalog"
)

// The measures run only when measureEnv is set. They start the program
// measureBinEnv names, or build one, and write what they took to the
// directory measureOutEnv names, when it is set.
const (
	measureEnv    = "GOTATO_MEASURE"
	measureBinEnv = "GOTATO_MEASURE_BIN"
	measureOutEnv = "GOTATO_MEASURE_OUT"
)

// The counts and waits of the Daemon's measures.
const (
	// measureStarts is how many Daemons are started for the start time.
	measureStarts = 5
	// measureSettle is how long after its first answer the idle Daemon's
	// memory is read, and after a batch of Sessions the Daemon's.
	measureSettle = 2 * time.Second
	// measureSessionsBase and measureSessionsMore are how many Sessions the
	// Daemon has before and how many are added, to find what one more costs.
	measureSessionsBase = 10
	measureSessionsMore = 100
	// measurePoll is how often a starting Daemon is asked whether it
	// answers, and measureWait the longest it may take, or take to end.
	measurePoll = 2 * time.Millisecond
	measureWait = 10 * time.Second
	// kilobytesPerMegabyte converts what ps reports.
	kilobytesPerMegabyte = 1024
)

// measure is one number the measuring tests take.
type measure struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Value float64 `json:"value"`
	Unit  string  `json:"unit"`
	How   string  `json:"how"`
}

// skipUnlessMeasuring skips a measuring test in an ordinary run.
func skipUnlessMeasuring(t *testing.T) {
	t.Helper()
	if os.Getenv(measureEnv) == "" {
		t.Skip("set " + measureEnv + "=1 to measure")
	}
}

// writeMeasures logs the measures and writes them as name.json to the
// directory measureOutEnv names.
func writeMeasures(t *testing.T, name string, ms []measure) {
	t.Helper()
	for _, m := range ms {
		t.Logf("%s: %.3f %s (%s)", m.Name, m.Value, m.Unit, m.How)
	}
	dir := os.Getenv(measureOutEnv)
	if dir == "" {
		return
	}
	data, err := json.MarshalIndent(ms, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// median is the middle of the samples, by the nearest rank.
func median(samples []float64) float64 {
	s := slices.Clone(samples)
	slices.Sort(s)
	return s[(len(s)-1)/2]
}

// measuredBinary is the program the measures start: the one measureBinEnv
// names, or one built with cgo off.
func measuredBinary(t *testing.T) string {
	t.Helper()
	if bin := os.Getenv(measureBinEnv); bin != "" {
		return bin
	}
	return buildProgram(t)
}

// buildProgram builds the program with cgo off and the build flags given,
// and returns its path.
func buildProgram(t *testing.T, flags ...string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "gotato-desktop")
	args := append(append([]string{"build"}, flags...), "-o", bin, "./cmd/gotato-desktop")
	build := exec.Command("go", args...)
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build the program: %v\n%s", err, out)
	}
	return bin
}

// measuredDaemon is the real program running as a Daemon on a home of its
// own.
type measuredDaemon struct {
	cmd    *exec.Cmd
	client *client.Client
	exited chan struct{}
	// ended is what Wait returned, once exited is closed.
	ended error
	once  sync.Once
}

// startDaemonProcess starts bin as a Daemon on a new short home directory,
// with GOTATO_RUN_DIR set, no key and no login shell, and returns once it
// answers on its socket, with how long that took.
func startDaemonProcess(t *testing.T, bin string) (*measuredDaemon, time.Duration) {
	t.Helper()
	// A socket's path has a small limit, so the home directory is short.
	home, err := os.MkdirTemp("", "gm")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	return startDaemonIn(t, bin, home, filepath.Join(home, "run"))
}

// startDaemonIn starts bin as a Daemon of the home directory, with its
// socket in run, no key in its environment and no login shell, and returns
// once it answers on its socket, with how long that took.
func startDaemonIn(t *testing.T, bin, home, run string) (*measuredDaemon, time.Duration) {
	t.Helper()
	env := []string{"HOME=" + home, contract.EnvRunDir + "=" + run, "PATH=" + os.Getenv("PATH"), "SHELL=", "TMPDIR=" + os.TempDir()}
	for _, p := range catalog.Embedded().Providers {
		for _, name := range p.Env {
			env = append(env, name+"=")
		}
	}
	d := &measuredDaemon{cmd: exec.Command(bin, "daemon"), exited: make(chan struct{})}
	d.cmd.Env = env
	start := time.Now()
	if err := d.cmd.Start(); err != nil {
		t.Fatalf("start the Daemon: %v", err)
	}
	// [LIVENESS] the Daemon is reaped when it ends, and killed if the test ends first.
	go func() { d.ended = d.cmd.Wait(); close(d.exited) }()
	t.Cleanup(d.stop)
	d.client = client.New(client.Config{Socket: contract.SocketPath(run, d.cmd.Process.Pid)})
	deadline := time.Now().Add(measureWait)
	for !d.client.Healthy(context.Background()) {
		if time.Now().After(deadline) {
			t.Fatal("the Daemon did not answer")
		}
		select {
		case <-d.exited:
			t.Fatalf("the Daemon ended before it answered: %v", d.ended)
		case <-time.After(measurePoll):
		}
	}
	return d, time.Since(start)
}

// stop asks the Daemon to end and kills it when it does not. Only its
// first call does anything.
func (d *measuredDaemon) stop() {
	d.once.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), measureWait)
		defer cancel()
		_ = d.client.Shutdown(ctx)
		select {
		case <-d.exited:
		case <-ctx.Done():
			// [LIVENESS] a Daemon that does not end when asked is killed.
			_ = d.cmd.Process.Kill()
			<-d.exited
		}
	})
}

// rss is the Daemon's resident memory in megabytes, as ps reports it.
func (d *measuredDaemon) rss(t *testing.T) float64 {
	t.Helper()
	out, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(d.cmd.Process.Pid)).Output()
	if err != nil {
		t.Fatalf("read the Daemon's memory: %v", err)
	}
	kb, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil {
		t.Fatalf("read the Daemon's memory from %q: %v", out, err)
	}
	return kb / kilobytesPerMegabyte
}

// The real program's Daemon starts, and idles, in this time and memory.
func TestMeasureDaemonStartAndIdleMemory(t *testing.T) {
	skipUnlessMeasuring(t)
	bin := measuredBinary(t)
	var starts, idle []float64
	for range measureStarts {
		d, took := startDaemonProcess(t, bin)
		starts = append(starts, float64(took)/float64(time.Millisecond))
		time.Sleep(measureSettle)
		idle = append(idle, d.rss(t))
		d.stop()
	}
	how := fmt.Sprintf("`gotato-desktop daemon` (built with CGO_ENABLED=0) on a new temporary home, GOTATO_RUN_DIR set, no key, SHELL empty; median of %d starts", measureStarts)
	writeMeasures(t, "daemon", []measure{
		{ID: "daemon_start", Name: "Daemon start to first answer", Value: median(starts), Unit: "ms",
			How: how + "; from exec Start to the first Healthy answer on its socket, polled every 2 ms; all: " + fmt.Sprint(starts)},
		{ID: "daemon_idle_rss", Name: "Daemon memory idle", Value: median(idle), Unit: "MB",
			How: how + "; ps -o rss= 2 s after its first answer, no Client attached; all: " + fmt.Sprint(idle)},
	})
}

// The memory one more Session costs the real program's Daemon.
func TestMeasureMemoryPerSession(t *testing.T) {
	skipUnlessMeasuring(t)
	d, _ := startDaemonProcess(t, measuredBinary(t))
	ctx := t.Context()
	// The window's lease, so that the Daemon does not end while idle.
	notices, err := d.client.Notices(ctx)
	if err != nil {
		t.Fatalf("watch the Daemon's notices: %v", err)
	}
	defer func() { _ = notices.Close() }()
	create := func(n int) {
		for range n {
			if _, err := d.client.NewSession(ctx, contract.NewSession{}); err != nil {
				t.Fatalf("create a Session: %v", err)
			}
		}
		time.Sleep(measureSettle)
	}
	create(measureSessionsBase)
	base := d.rss(t)
	create(measureSessionsMore)
	more := d.rss(t)
	listed, err := d.client.Sessions(ctx)
	if err != nil || len(listed) != measureSessionsBase+measureSessionsMore {
		t.Fatalf("the Daemon lists %d Sessions (%v)", len(listed), err)
	}
	writeMeasures(t, "sessions", []measure{
		{ID: "rss_per_session", Name: "Memory for one more Session", Value: (more - base) / measureSessionsMore, Unit: "MB/Session",
			How: fmt.Sprintf("the real program as a Daemon, one Client watching its notices; "+
				"%d Sessions created through POST %s (not run, no key), RSS %.1f MB; %d more, RSS %.1f MB; "+
				"(RSS(n+k) - RSS(n)) / k, each RSS read with ps 2 s after its batch",
				measureSessionsBase, contract.RouteSessions, base, measureSessionsMore, more)},
	})
}
