package window

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/contract"
)

// changedPath is the file the sample changes, as the Overview pane writes
// it in the rig, whose folder is the home directory.
const changedPath = "dev/gotato/apps/desktop/window/chat.go"

// pricedModel is the model the priced sample answers as.
const pricedModel = "claude-sonnet-5-5"

// sonnetRates are the rates the priced samples state for pricedModel.
var sonnetRates = contract.Rates{Input: 3, CacheRead: 0.3, CacheWrite: 3.75, Output: 15}

// pricedEvents runs the sample conversation with a usage on every request
// and a bash call that starts the background task "t1".
func pricedEvents(t *testing.T) []core.Event {
	t.Helper()
	var scripts []testkit.Script
	for i, s := range sampleScripts(t) {
		n := uint64(i + 1)
		usage := models.ModelEvent{Kind: models.ModelEventKindUsage, Model: pricedModel, Usage: models.Usage{
			InputTokens: 10000 + 6000*n, CacheReadTokens: 6000 * (n - 1), CacheWriteTokens: 2400, OutputTokens: 180 * n}}
		last := len(s) - 1
		scripts = append(scripts, append(append(append(testkit.Script{}, s[:last]...), usage), s[last]))
	}
	tools := append(sampleTools()[:3], fact(contract.ToolBash, "Started in the background.", map[string]string{
		contract.MetaTaskID: "t1", contract.MetaPID: "4242", contract.MetaLog: "/tmp/t1.log"}))
	ctx := context.Background()
	session, err := core.NewSession(ctx, core.WithModel(testkit.NewFakeModel(scripts...)), core.WithTools(tools...))
	if err != nil {
		t.Fatal(err)
	}
	recorder := testkit.RecordEvents(session)
	if _, err := session.Prompt(ctx, models.UserMessage("Split chat.go so the window only draws.")); err != nil {
		t.Fatal(err)
	}
	if err := session.Close(ctx); err != nil {
		t.Fatal(err)
	}
	return recorder.Events()
}

// openPriced opens the priced sample in the rig, once its Run ended.
func (r *rig) openPriced() *conversation {
	r.t.Helper()
	r.app.sessions.Set([]contract.SessionInfo{{ID: "s1", Title: "A task"}})
	r.app.open("s1")
	for _, e := range pricedEvents(r.t) {
		r.daemon.events <- e
	}
	cv := r.app.convs["s1"]
	r.until("the Run ends", func() bool { return cv.live.Peek().Run().Status == core.RunStatusCompleted })
	return cv
}

// Shift+Command+I opens the Context view in the conversation's place, and
// Escape goes back to the conversation.
func TestShortcutOpensTheContextView(t *testing.T) {
	r := newRig(t)
	r.openPriced()
	r.tt.Key(ui.Cmd|ui.Shift, ui.KeyI)
	r.tt.Frame()
	if !r.shows("What the request holds") || !r.shows("Usage") || r.shows("The window now only draws") {
		t.Fatalf("the Context view does not show: %q", r.tt.Texts())
	}
	r.tt.Key(0, ui.KeyEscape)
	r.tt.Frame()
	if r.shows("What the request holds") || !r.shows("The window now only draws") {
		t.Errorf("Escape did not go back: %q", r.tt.Texts())
	}
	if n := r.daemon.count(func() int { return r.daemon.aborts }); n != 0 {
		t.Errorf("Escape in the Context view stopped %d Runs", n)
	}
}

// Compact now in the Context view asks the Daemon to compact, and Copy as
// JSON puts the ledger on the clipboard.
func TestContextViewActions(t *testing.T) {
	r := newRig(t)
	r.openPriced()
	r.app.ToggleContext()
	r.tt.Frame()
	if err := r.tt.Click("Compact now"); err != nil {
		t.Fatal(err)
	}
	r.until("the compaction reaches the Daemon", func() bool { return r.daemon.count(func() int { return r.daemon.compacts }) == 1 })
	if err := r.tt.Click("Copy as JSON"); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	if got := r.tt.Clipboard(); !strings.Contains(got, `"turns"`) || !strings.Contains(got, `"cache_rate"`) {
		t.Errorf("the clipboard holds %q", got)
	}
}

// Compact now is not drawn while a Run goes.
func TestNoCompactWhileRunning(t *testing.T) {
	r := newRig(t)
	r.running()
	r.app.ToggleContext()
	r.tt.Frame()
	if !r.shows("Copy as JSON") || r.shows("Compact now") {
		t.Errorf("the Context view of a running conversation shows %q", r.tt.Texts())
	}
}

// Stop on a running background task stops it at the Daemon.
func TestStopStopsATask(t *testing.T) {
	r := newRig(t)
	// [CONCURRENCY] the App's first load of the tasks may still be reading them.
	r.daemon.mu.Lock()
	r.daemon.tasks = []contract.TaskInfo{{ID: "t1", Session: "s1", Running: true, StartedAt: time.Now().Add(-time.Minute)}}
	r.daemon.mu.Unlock()
	r.app.reloadTasks()
	r.until("the tasks load", func() bool { return len(r.app.tasks.Peek()) == 1 })
	r.openPriced()
	r.app.overviewShown.Set(true)
	r.tt.Frame()
	if err := r.tt.Click("Stop"); err != nil {
		t.Fatalf("%v: %q", err, r.tt.Texts())
	}
	r.until("the stop reaches the Daemon", func() bool {
		return r.daemon.count(func() int { return len(r.daemon.stopped) }) == 1
	})
	if r.daemon.stopped[0] != "t1" {
		t.Errorf("stopped %q", r.daemon.stopped)
	}
}

// A right click on a changed file copies its path, and offers Reveal in
// Finder only when the window can.
func TestChangedFileMenu(t *testing.T) {
	r := newRig(t)
	r.openPriced()
	r.app.overviewShown.Set(true)
	r.tt.Frame()
	if err := r.tt.RightClick(changedPath); err != nil {
		t.Fatalf("%v: %q", err, r.tt.Texts())
	}
	if r.shows("Reveal in Finder") {
		t.Errorf("the menu offers Reveal with no way to: %q", r.tt.Texts())
	}
	r.pick("Copy path")
	if got := r.tt.Clipboard(); got != "/Users/sam/dev/gotato/apps/desktop/window/chat.go" {
		t.Errorf("the clipboard holds %q", got)
	}
	var revealed string
	r.app.cfg.Reveal = func(path string) { revealed = path }
	if err := r.tt.RightClick(changedPath); err != nil {
		t.Fatal(err)
	}
	r.pick("Reveal in Finder")
	if revealed == "" {
		t.Error("Reveal in Finder revealed nothing")
	}
}

// pricedApp is the sample App with the priced conversation open: its model
// has rates, the Context was compacted once, and one background task runs
// beside one that failed.
func pricedApp(t *testing.T) (*App, *conversation) {
	t.Helper()
	a := sampleApp()
	setCatalogModels(a, func(models []contract.ModelInfo) []contract.ModelInfo {
		for i := range models {
			if models[i].ID == "anthropic/"+pricedModel {
				models[i].Rates = &sonnetRates
				models[i].WindowTokens = 200_000
			}
		}
		return models
	})
	cv := newConversation("s1", func() {})
	state := cv.live.Peek()
	for _, e := range pricedEvents(t) {
		state.Apply(e)
	}
	head := core.NewHeader("s1", "", 0)
	head.Number = state.Head() + 1
	head.Time = fixedNow.Add(-40 * time.Minute)
	state.Apply(core.CompactionEnded{Header: head, Why: core.CompactionWhyPastCeiling,
		Compaction: &core.Compaction{At: head.Time, TokensBefore: 184_200, TokensAfter: 41_800}})
	cv.live.Notify()
	a.convs["s1"] = cv
	a.selected.Set("s1")
	a.tasks.Set([]contract.TaskInfo{{ID: "t1", Session: "s1", Running: true, StartedAt: fixedNow.Add(-125 * time.Second)}})
	return a, cv
}

// setCatalogModels replaces the models of the App's catalog with what edit
// returns for a copy of them.
func setCatalogModels(a *App, edit func(models []contract.ModelInfo) []contract.ModelInfo) {
	c := a.catalog.Peek()
	c.Models = edit(slices.Clone(c.Models))
	a.catalog.Set(c)
}

func TestSnapshotContextView(t *testing.T) {
	a, _ := pricedApp(t)
	a.contextShown.Set(true)
	snap(t, "context", snapWidth, snapHeight+200, a.View)
}

func TestSnapshotFullOverview(t *testing.T) {
	a, _ := pricedApp(t)
	a.overviewShown.Set(true)
	snap(t, "overview-full", snapWidth+overviewWidth, snapHeight, a.View)
}
