package desktop_test

import (
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/cmd/mcp"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/daemon"
	"github.com/jinhuang712/gotato/harness/local"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// The live test talks to a real model, so it costs money and needs a key. It
// runs only when liveEnv is set, never in the ordinary checks.
const (
	// liveEnv turns the live test on, and liveDirEnv names the directory its
	// frames and its report are written to.
	liveEnv    = "GOTATO_LIVE"
	liveDirEnv = "GOTATO_LIVE_DIR"
	// liveKeyVariable names the key the live test sends.
	liveKeyVariable = "ANTHROPIC_API_KEY"
	// liveWait is the longest one Run of the live test may take, liveTick
	// how often the window is drawn while it goes, and liveShot how often a
	// frame is kept.
	liveWait = 4 * time.Minute
	liveTick = 30 * time.Millisecond
	liveShot = 3 * time.Second
	// liveScale is the scale the frames are drawn at.
	liveScale = 2
)

// liveTasks are what the person types, one Run each, in one conversation.
var liveTasks = []string{
	"In this folder, create race-notes.txt with three short lines about what Go's race detector does. " +
		"Then read it back and tell me in two sentences what it says. Report your steps as you work.",
	"Rename race-notes.txt to race.md, add a heading on its first line, and show me the final file in a code block.",
}

// liveRun is what one Run of the live test did, as the report keeps it.
type liveRun struct {
	Task      string               `json:"task"`
	Seconds   float64              `json:"seconds"`
	Status    core.RunStatus       `json:"status"`
	Requests  []timeline.TurnUsage `json:"requests"`
	CacheRate float64              `json:"cache_rate"`
	Title     string               `json:"title"`
	Steps     []timeline.Step      `json:"steps"`
	Kinds     []string             `json:"kinds"`
	OnScreen  []string             `json:"on_screen"`
}

// live is the window, the Daemon's Client and the conversation's state as a
// second reader of its stream folds it.
type live struct {
	t     *testing.T
	v     *view
	c     *client.Client
	dir   string
	shots int

	// mu guards state, which a second reader of the conversation's stream
	// folds; ends counts the Runs that ended, and following says the reader
	// has started.
	mu        sync.Mutex
	state     *timeline.State
	ends      atomic.Int64
	following bool
}

// A person works two tasks through the window with a real model. The test
// keeps frames of the window as the work goes and a report of what the
// model did and used, and checks what must hold whatever the model says:
// each Run completes, the files are on disk, and the second Run reads its
// prompt from the cache.
func TestLiveTwoTasksWithARealModel(t *testing.T) {
	if os.Getenv(liveEnv) == "" {
		t.Skip("set " + liveEnv + "=1 to run against the real model")
	}
	key := liveKey(t)
	d := newDesk(t)
	c, stop := startLiveDaemon(t, d, key)
	defer stop()
	l := &live{t: t, v: openWindow(t, c, d), c: c, dir: os.Getenv(liveDirEnv)}
	l.v.tt.SetScale(liveScale)
	l.v.until("Haiku 5.5")

	var runs []liveRun
	for _, task := range liveTasks {
		runs = append(runs, l.work(task))
	}
	l.report(runs)

	for i, run := range runs {
		if run.Status != core.RunStatusCompleted {
			t.Errorf("run %d ended %s, want completed", i+1, run.Status)
		}
	}
	if _, err := os.Stat(filepath.Join(d.workspace, "race.md")); err != nil {
		t.Errorf("race.md is not in the folder: %v", err)
	}
	if last := runs[len(runs)-1]; last.CacheRate == 0 {
		t.Errorf("the second Run read nothing from the prompt cache: %+v", last.Requests)
	}
}

// liveKey is the Anthropic key of the person's key file, or of the
// environment.
func liveKey(t *testing.T) string {
	t.Helper()
	if key := os.Getenv(liveKeyVariable); key != "" {
		return key
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(local.DirsOf(home).Global, contract.KeyFile))
	if err != nil {
		t.Fatalf("no key for the live test: %v", err)
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		if name, value, ok := strings.Cut(strings.TrimSpace(line), "="); ok && strings.TrimSpace(name) == liveKeyVariable {
			return strings.TrimSpace(value)
		}
	}
	t.Fatalf("no %s for the live test", liveKeyVariable)
	return ""
}

// startLiveDaemon starts a Daemon on d that asks the real provider with
// key, on Haiku 5.5, whose rates come from the catalog.
func startLiveDaemon(t *testing.T, d desk, key string) (*client.Client, func()) {
	t.Helper()
	global := configure(t, d, liveKeyVariable+"="+key+"\n")
	harness, err := local.New(local.Config{DataDir: d.data, GlobalDir: global, Version: "live", ToolProvider: mcp.NewToolProvider(global)})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() {
		served <- daemon.Serve(ctx, daemon.Config{Harness: harness.Harness, RunDir: d.run, Grace: time.Hour})
	}()
	stop := func() {
		cancel()
		if err := <-served; err != nil {
			t.Errorf("the Daemon ended with %v", err)
		}
		if err := harness.Close(context.Background()); err != nil {
			t.Errorf("closing the harness: %v", err)
		}
	}
	c := client.New(client.Config{Socket: contract.SocketPath(d.run, os.Getpid())})
	deadline := time.Now().Add(e2eWait)
	for !c.Healthy(context.Background()) {
		if time.Now().After(deadline) {
			stop()
			t.Fatal("the Daemon did not answer")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return c, stop
}

// work types one task, presses Enter, and draws the window on the real
// clock until the Run it started has ended, keeping a frame now and then.
func (l *live) work(task string) liveRun {
	l.t.Helper()
	before := l.ends.Load()
	l.v.tt.Type(task)
	l.v.tt.Key(0, ui.KeyEnter)
	started := time.Now()
	nextShot := started.Add(liveShot / 2)
	for l.ends.Load() == before {
		if time.Since(started) > liveWait {
			l.t.Fatalf("the Run did not end in %s; the window shows %q", liveWait, l.v.tt.Texts())
		}
		l.follow()
		l.draw(liveTick)
		if time.Now().After(nextShot) {
			l.shoot("going")
			nextShot = time.Now().Add(liveShot)
		}
	}
	took := time.Since(started)
	// What ended at the Daemon reaches the window a moment later.
	for range int(time.Second / liveTick) {
		l.draw(liveTick)
	}
	l.v.tt.Advance(e2eSettle)
	l.shoot("ended")
	return l.told(task, took)
}

// told is what the Run that just ended did.
func (l *live) told(task string, took time.Duration) liveRun {
	l.mu.Lock()
	defer l.mu.Unlock()
	turns := l.state.Turns()
	run := liveRun{
		Task: task, Seconds: took.Seconds(), Status: l.state.Run().Status,
		Requests: lastRun(turns), CacheRate: timeline.CacheRate(timeline.Sum(lastRun(turns))),
		Title: l.state.Semantic().Title, Steps: l.state.Semantic().Steps, OnScreen: l.v.tt.Texts(),
	}
	for _, it := range l.state.Items() {
		run.Kinds = append(run.Kinds, string(it.Kind))
	}
	return run
}

// draw runs what the window posted for d of the real clock, then moves the
// window's clock by the same d and draws a frame.
func (l *live) draw(d time.Duration) {
	until := time.After(d)
	for {
		select {
		case fn := <-l.v.posts:
			fn()
		case <-until:
			l.v.tt.Advance(d)
			l.v.tt.Frame()
			return
		}
	}
}

// follow starts a second reader of the conversation's stream once the
// conversation exists. It folds the Events as the window does and counts
// the Runs that end.
func (l *live) follow() {
	if l.following {
		return
	}
	sessions, err := l.c.Sessions(context.Background())
	if err != nil || len(sessions) == 0 {
		return
	}
	l.following = true
	l.state = timeline.New()
	ctx, stop := context.WithCancel(context.Background())
	l.t.Cleanup(stop)
	go func() {
		_ = l.c.Watch(ctx, sessions[0].ID, client.Watcher{Apply: func(e core.Event) {
			l.mu.Lock()
			l.state.Apply(e)
			l.mu.Unlock()
			if _, ok := e.(core.RunEnded); ok {
				l.ends.Add(1)
			}
		}})
	}()
}

// lastRun is the requests of the Run that came last.
func lastRun(turns []timeline.TurnUsage) []timeline.TurnUsage {
	if len(turns) == 0 {
		return nil
	}
	last := turns[len(turns)-1].Run
	for i, turn := range turns {
		if turn.Run == last {
			return turns[i:]
		}
	}
	return nil
}

// shoot keeps the frame the window shows, when a directory was named.
func (l *live) shoot(what string) {
	l.t.Helper()
	if l.dir == "" {
		return
	}
	l.shots++
	f, err := os.Create(filepath.Join(l.dir, fmt.Sprintf("%02d-%s.png", l.shots, what)))
	if err != nil {
		l.t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if err := png.Encode(f, l.v.tt.Image()); err != nil {
		l.t.Fatal(err)
	}
}

// report writes what the Runs did, when a directory was named.
func (l *live) report(runs []liveRun) {
	l.t.Helper()
	if l.dir == "" {
		return
	}
	data, err := json.MarshalIndent(runs, "", "  ")
	if err != nil {
		l.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(l.dir, "report.json"), data, 0o600); err != nil {
		l.t.Fatal(err)
	}
}
