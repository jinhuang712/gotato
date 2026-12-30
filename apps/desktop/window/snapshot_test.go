package window

import (
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"

	"github.com/jinhuang712/gotato/harness/contract"
)

// snapshotDir names the directory the snapshots are written to. It is unset
// in a normal test run, which then draws every view and writes nothing.
const snapshotDir = "GOTATO_SNAPSHOT_DIR"

// The size and the scale a snapshot is drawn at, and how long the clock is
// moved on so that every animation has ended.
const (
	snapWidth  = 1180
	snapHeight = 780
	snapScale  = 2
	snapSettle = 5 * time.Second
)

// snap draws the view offscreen in both appearances and, when snapshotDir is
// set, writes each frame as a PNG named name-light.png and name-dark.png.
func snap(t *testing.T, name string, width, height int, view func()) {
	t.Helper()
	snapEach(t, name, image.Pt(width, height), view, func(*ui.Tester) {})
}

// snapRunning snaps an App whose Run goes, with its clock moving on with the
// tester's from where it stands, so that the seconds the Run shows count on
// as the tester's clock moves.
func snapRunning(t *testing.T, name string, a *App) {
	t.Helper()
	base := a.cfg.Now()
	var window *ui.Context
	view := func() {
		window = ui.Current()
		a.View()
	}
	snapEach(t, name, image.Pt(snapWidth, snapHeight), view, func(*ui.Tester) {
		start := window.Now()
		a.cfg.Now = func() time.Time { return base.Add(window.Now().Sub(start)) }
	})
}

// snapEach draws the view as snap does, in a window of size DIPs, and gives
// each tester to started before its clock moves.
func snapEach(t *testing.T, name string, size image.Point, view func(), started func(*ui.Tester)) {
	t.Helper()
	for _, dark := range []bool{false, true} {
		tt := ui.NewTesterWith(view, float32(size.X), float32(size.Y), ui.TesterOptions{Dark: dark})
		started(tt)
		tt.SetScale(snapScale)
		settle(tt)
		tt.Frame()
		dir := os.Getenv(snapshotDir)
		if dir == "" {
			continue
		}
		suffix := "-light.png"
		if dark {
			suffix = "-dark.png"
		}
		f, err := os.Create(filepath.Join(dir, name+suffix))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// settle moves the clock on until nothing moves, in steps of ended, and at
// most by snapSettle, which a view that never rests, as one whose Run
// pulses, is given.
func settle(tt *ui.Tester) {
	for moved := time.Duration(0); moved < snapSettle; moved += ended {
		tt.Advance(ended)
		// A list that scrolls asks for frames and counts as no animation.
		if !tt.Animating() && !tt.FrameRequested() {
			return
		}
	}
}

// fixedNow is the clock the samples are drawn at.
var fixedNow = time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)

// sampleWindowTokens is the context window of the sample's default model.
const sampleWindowTokens = 2000

// sampleEfforts are the efforts of the sample's Anthropic models.
var sampleEfforts = []string{"low", "medium", "high", "xhigh", "max"}

// sampleApp is an App with a few conversations and a model, as the Daemon
// would list them.
func sampleApp() *App {
	a := New(Config{Post: func(fn func()) { fn() }, Home: "/Users/sam", Now: func() time.Time { return fixedNow }})
	dealInOrder(a)
	// Its Post runs at once, on whatever goroutine calls it, so a sample takes no file
	// that is read beside the UI thread: its window has closed for them.
	closed, end := context.WithCancel(context.Background())
	end()
	a.daemon = a.daemon.within(closed)
	a.workspace.Set("/Users/sam/dev/gotato")
	a.status.hear(contract.Status{PID: 4127})
	a.catalog.hear(contract.Catalog{
		KeySet: true, DefaultModel: "anthropic/claude-sonnet-5-5", DefaultEffort: "high",
		Providers: []contract.ProviderInfo{
			{ID: "anthropic", Name: "Anthropic", Connected: true, KeyVariable: "ANTHROPIC_API_KEY"},
			{ID: "deepseek", Name: "DeepSeek", Connected: true, KeyVariable: "DEEPSEEK_API_KEY"},
			{ID: "openai", Name: "OpenAI", KeyVariable: "OPENAI_API_KEY"},
		},
		Models: []contract.ModelInfo{
			{ID: "anthropic/claude-fable-5-2", Name: "Fable 5.2", Provider: "Anthropic", Efforts: sampleEfforts},
			{ID: "anthropic/claude-opus-5-5", Name: "Opus 5.5", Provider: "Anthropic", Efforts: sampleEfforts},
			{ID: "anthropic/claude-sonnet-5-5", Name: "Sonnet 5.5", Provider: "Anthropic", WindowTokens: sampleWindowTokens, Efforts: sampleEfforts},
			{ID: "anthropic/claude-haiku-5-5", Name: "Haiku 5.5", Provider: "Anthropic", Efforts: sampleEfforts},
			{ID: "deepseek/deepseek-flash", Name: "DeepSeek Flash", Provider: "DeepSeek", WindowTokens: 64000},
		},
	})
	ago, dir := func(d time.Duration) time.Time { return fixedNow.Add(-d) }, a.workspace.Peek()
	a.convs.sessions.hear([]contract.SessionInfo{
		{ID: "s1", Title: "Split the chat window", Workspace: dir, UpdatedAt: ago(0), Running: true},
		{ID: "s2", Title: "Fix Enter while the input method composes", Workspace: dir, UpdatedAt: ago(12 * time.Minute)},
		{ID: "s3", Title: "Measure the reference service's memory", Workspace: dir, UpdatedAt: ago(2 * time.Hour)},
		{ID: "s4", Title: "Explain the race flag", Workspace: dir, UpdatedAt: ago(3 * day)},
	})
	return a
}

func TestSnapshotModelSelector(t *testing.T) {
	a := sampleApp()
	a.picker.modelOpen.Set(true)
	snap(t, "selector", snapWidth, snapHeight, a.View)
}

func TestSnapshotEffortMenu(t *testing.T) {
	a := sampleApp()
	a.picker.effortOpen.Set(true)
	snap(t, "efforts", snapWidth, snapHeight, a.View)
}

func TestSnapshotEmptyConversation(t *testing.T) {
	a := sampleApp()
	a.convs.selected.Set("s2")
	snap(t, "empty", snapWidth, snapHeight, a.View)
}

func TestSnapshotConversation(t *testing.T) {
	a, cv := sampleConversation(t, nil)
	for _, it := range cv.live.Peek().Items() {
		if it.Tool != nil && it.Tool.ToolID == contract.ToolBash {
			cv.open.Add(it.ID)
		}
	}
	snap(t, "conversation", snapWidth, snapHeight, a.View)
}

func TestSnapshotRunning(t *testing.T) {
	a, cv := sampleConversation(t, func(e core.Event) bool {
		started, ok := e.(core.ToolStarted)
		return ok && started.ToolID == contract.ToolBash
	})
	state := cv.live.Peek()
	head := core.NewHeader("s1", state.Run().ID, 0)
	head.Number = state.Head() + 1
	state.Apply(waiting(head, "q1", "Also update the README"))
	a.draft.write("and tell me what is still red")
	snapRunning(t, "running", a)
}

func TestSnapshotOverview(t *testing.T) {
	a, _ := sampleConversation(t, nil)
	a.room.overviewShown.Set(true)
	snap(t, "overview", snapWidth+overviewWidth, snapHeight, a.View)
}

func TestSnapshotSettings(t *testing.T) {
	a := sampleApp()
	a.panes.showPage(a.panes.page)
	a.status.hear(contract.Status{PID: 4127, Version: "0.1.0", Socket: "/Users/sam/.gotato/run/daemon-4127.sock",
		DataDir: "/Users/sam/.gotato", GlobalDir: "/Users/sam/.config/gotato", Leases: contract.Leases{Clients: 1}})
	snap(t, "settings", snapWidth, snapHeight, a.View)
}
