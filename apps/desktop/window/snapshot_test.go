package window

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/gotato"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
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
func snap(t *testing.T, name string, width, height int, view func(c *ui.Context)) {
	t.Helper()
	snapEach(t, name, image.Pt(width, height), view, func(*ui.Tester) {})
}

// snapRunning snaps an App whose Run goes, with its clock moving on with the
// tester's from where it stands. A clock that stands still has the seconds
// the Run shows ask for a build at every refresh, and never settle.
func snapRunning(t *testing.T, name string, a *App) {
	t.Helper()
	base := a.cfg.Now()
	snapEach(t, name, image.Pt(snapWidth, snapHeight), a.View, func(tt *ui.Tester) {
		start := tt.Now()
		a.cfg.Now = func() time.Time { return base.Add(tt.Now().Sub(start)) }
	})
}

// snapEach draws the view as snap does, in a window of size DIPs, and gives
// each tester to started before its clock moves.
func snapEach(t *testing.T, name string, size image.Point, view func(c *ui.Context), started func(*ui.Tester)) {
	t.Helper()
	builds := 0
	counted := func(c *ui.Context) {
		builds++
		view(c)
	}
	for _, dark := range []bool{false, true} {
		tt := ui.NewTesterWith(counted, size.X, size.Y, ui.TesterOptions{Dark: dark})
		started(tt)
		tt.SetScale(snapScale)
		settle(tt, &builds)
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

// settledBuilds is the most builds a step of settle may take once every
// animation has ended: one for a blink of the caret and one for a tick of
// a clock the view shows.
const settledBuilds = 2

// settle moves the clock on until every animation has ended, in steps of
// ended, and at most by snapSettle: until the view asks for no frame, or a
// step built the view no more than settledBuilds times, as a view that only
// pulses does. builds counts the builds of the view tt draws.
func settle(tt *ui.Tester, builds *int) {
	for moved := time.Duration(0); moved < snapSettle; moved += ended {
		before := *builds
		tt.Advance(ended)
		if !tt.FramePending() || *builds-before <= settledBuilds {
			return
		}
	}
}

// fixedNow is the clock the samples are drawn at.
var fixedNow = time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)

// sampleApp is an App with a few conversations and a model, as the Daemon
// would list them.
// sampleEfforts are the efforts of the sample's Anthropic models.
var sampleEfforts = []string{"low", "medium", "high", "xhigh", "max"}

func sampleApp() *App {
	a := New(Config{Post: func(fn func()) { fn() }, Home: "/Users/sam", Now: func() time.Time { return fixedNow }})
	a.workspace = "/Users/sam/dev/gotato"
	a.status = contract.Status{PID: 4127}
	a.catalog = contract.Catalog{
		KeySet: true, DefaultModel: "anthropic/claude-sonnet-5-5", DefaultEffort: "high",
		Providers: []contract.ProviderInfo{
			{ID: "anthropic", Name: "Anthropic", Connected: true, KeyVariable: "ANTHROPIC_API_KEY"},
			{ID: "deepseek", Name: "DeepSeek", Connected: true, KeyVariable: "DEEPSEEK_API_KEY"},
			{ID: "openai", Name: "OpenAI", KeyVariable: "OPENAI_API_KEY"},
		},
		Models: []contract.ModelInfo{
			{ID: "anthropic/claude-fable-5-2", Name: "Fable 5.2", Provider: "Anthropic", Efforts: sampleEfforts},
			{ID: "anthropic/claude-opus-5-5", Name: "Opus 5.5", Provider: "Anthropic", Efforts: sampleEfforts},
			{ID: "anthropic/claude-sonnet-5-5", Name: "Sonnet 5.5", Provider: "Anthropic", WindowTokens: 2000, Efforts: sampleEfforts},
			{ID: "anthropic/claude-haiku-5-5", Name: "Haiku 5.5", Provider: "Anthropic", Efforts: sampleEfforts},
			{ID: "deepseek/deepseek-flash", Name: "DeepSeek Flash", Provider: "DeepSeek", WindowTokens: 64000},
		},
	}
	a.contextUsed = 0.42
	ago := func(d time.Duration) time.Time { return fixedNow.Add(-d) }
	a.sessions = []contract.SessionInfo{
		{ID: "s1", Title: "Split the chat window", UpdatedAt: ago(0), Running: true},
		{ID: "s2", Title: "Fix Enter while the input method composes", UpdatedAt: ago(12 * time.Minute)},
		{ID: "s3", Title: "Measure the reference service's memory", UpdatedAt: ago(2 * time.Hour)},
		{ID: "s4", Title: "Explain the race flag", UpdatedAt: ago(3 * day)},
	}
	return a
}

func TestSnapshotModelSelector(t *testing.T) {
	a := sampleApp()
	a.modelOpen = true
	snap(t, "selector", snapWidth, snapHeight, a.View)
}

func TestSnapshotEmptyConversation(t *testing.T) {
	a := sampleApp()
	a.selected = "s2"
	snap(t, "empty", snapWidth, snapHeight, a.View)
}

func TestSnapshotConversation(t *testing.T) {
	a, cv := sampleConversation(t, nil)
	for _, it := range cv.state.Items() {
		if it.Tool != nil && it.Tool.ToolID == contract.ToolBash {
			cv.open[it.ID] = true
		}
	}
	snap(t, "conversation", snapWidth, snapHeight, a.View)
}

func TestSnapshotRunning(t *testing.T) {
	a, cv := sampleConversation(t, func(e gotato.Event) bool {
		started, ok := e.(gotato.ToolStarted)
		return ok && started.ToolID == contract.ToolBash
	})
	cv.state.NoteQueued("q1", "Also update the README")
	head := gotato.NewHeader("s1", cv.state.Run().ID, 0)
	head.Number = cv.state.Head() + 1
	cv.state.Apply(gotato.MessageQueued{Header: head, MessageID: "q1", Source: gotato.MessageSourceSteer})
	a.draft = "and tell me what is still red"
	snapRunning(t, "running", a)
}

func TestSnapshotOverview(t *testing.T) {
	a, _ := sampleConversation(t, nil)
	a.overviewShown = true
	snap(t, "overview", snapWidth+overviewWidth, snapHeight, a.View)
}

func TestSnapshotSettings(t *testing.T) {
	a := sampleApp()
	a.settingsShown = true
	a.status = contract.Status{PID: 4127, Version: "0.1.0", Socket: "/Users/sam/.gotato/run/daemon-4127.sock",
		DataDir: "/Users/sam/.gotato", GlobalDir: "/Users/sam/.config/gotato", Leases: contract.Leases{Clients: 1}}
	snap(t, "settings", snapWidth, snapHeight, a.View)
}
