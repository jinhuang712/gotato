package desktop_test

import (
	"encoding/json"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/local"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// inspectHeight is a window so high that nothing the test reads is out of view.
const inspectHeight = 6000

// inspected is a conversation in the window, with the model and the Daemon
// that made it.
type inspected struct {
	*view

	c     *client.Client
	model *cachedModel
}

// ask sends a message and waits for the reply to the last request.
func (v *inspected) ask(text string) {
	v.t.Helper()
	before := v.model.Calls()
	v.tt.Type(text)
	v.tt.Key(0, ui.KeyEnter)
	v.wait(func() string {
		requests, _ := v.model.turns()
		if v.model.Calls() == before || len(requests) == 0 || !v.shows(answerTo(requests[len(requests)-1])) {
			return "answered " + text
		}
		return ""
	})
	atRest(v.t, v.c)
	v.untilGone("Working")
}

// events are the stored Events of the conversation, as the Daemon gives them.
func (v *inspected) events() []core.Event {
	v.t.Helper()
	sessions, err := v.c.Sessions(v.t.Context())
	if err != nil || len(sessions) != 1 {
		v.t.Fatalf("the Daemon lists %+v (%v)", sessions, err)
	}
	stream, err := v.c.Stream(v.t.Context(), sessions[0].ID, client.Position{})
	if err != nil {
		v.t.Fatal(err)
	}
	defer func() { _ = stream.Close() }()
	var events []core.Event
	for number := uint64(0); number < stream.Head(); {
		e, err := stream.Next(v.t.Context())
		if err != nil {
			v.t.Fatal(err)
		}
		events, number = append(events, e), max(number, e.Head().Number)
	}
	return events
}

// lastOf is the last Event of a type.
func lastOf[E core.Event](t *testing.T, events []core.Event) E {
	t.Helper()
	var last E
	found := false
	for _, e := range events {
		if e, ok := e.(E); ok {
			last, found = e, true
		}
	}
	if !found {
		t.Fatalf("no %T among %d Events", last, len(events))
	}
	return last
}

// openContext opens the Context view, and closeContext goes back to the
// conversation.
func (v *inspected) openContext() {
	v.t.Helper()
	v.app.ToggleContext()
	v.until("Breakdown")
}

func (v *inspected) closeContext() {
	v.t.Helper()
	v.app.ToggleContext()
	v.untilGone("Breakdown")
}

// report is what Copy report as JSON of the Context view holds.
type report struct {
	Context     timeline.Context     `json:"context"`
	Turns       []timeline.TurnUsage `json:"turns"`
	Totals      models.Usage         `json:"totals"`
	Compactions []core.Compaction    `json:"compactions"`
}

// copied is the report the open Context view copies.
func (v *inspected) copied() report {
	v.t.Helper()
	v.click("Copy report as JSON")
	var got report
	if err := json.Unmarshal([]byte(v.tt.Clipboard()), &got); err != nil {
		v.t.Fatal(err)
	}
	return got
}

// The Context view of a conversation on a real Daemon says what the model got
// and what it used, before and after a compaction, and for a request that
// could not reuse its prefix. What the preview shows is what the next request
// begins with.
func TestInspectionShowsWhatTheModelGot(t *testing.T) {
	d, model := newDesk(t), newCachedModel(t)
	c, stop := serveDaemon(t, d, local.Config{
		DataDir: d.data, GlobalDir: configure(t, d, "ANTHROPIC_API_KEY=test-key\n"), Version: "test",
		NewModel: func(string, string) (models.Model, error) { return model, nil },
	})
	defer stop()
	v := &inspected{view: openWindow(t, c, d), c: c, model: model}
	contextView, usageViews, filesView := contextChecks{v}, usageChecks{v}, filesChecks{v}
	defer v.app.Close()
	v.tt.Resize(e2eWidth, inspectHeight)
	v.until("Haiku 5.5")

	v.ask("Read the note, please")
	v.ask("What does it say?")
	v.openContext()
	contextView.check("before the compaction")
	names, bodies := contextView.preview()
	v.closeContext()
	v.ask("Read the note once more")
	requests, _ := model.turns()
	contextView.checkPreview("before the compaction", names, bodies, requests[len(requests)-2])

	v.openContext()
	contextView.compact()
	names, bodies = contextView.preview()
	v.closeContext()
	v.ask("What did it say?")
	requests, _ = model.turns()
	contextView.checkPreview("after the compaction", names, bodies, requests[len(requests)-1])
	v.openContext()
	contextView.check("after the compaction")
	contextView.checkBudget()
	v.closeContext()

	model.forget()
	v.ask("And now?")
	requests, used := model.turns()
	if last := used[len(used)-1]; last.CacheReadTokens != 0 || last.CacheWriteTokens == 0 {
		t.Fatalf("the last request used %+v, want one that reused nothing", last)
	}
	v.openContext()
	contextView.check("after the cache was lost")
	v.closeContext()
	usageViews.checkEach(requests[len(requests)-1], used)
	filesView.check()
}

// checkEach opens the views that count usage, each from its card, and checks
// what they say of the requests made so far, the last of which is last.
func (v usageChecks) checkEach(last models.ModelRequest, used []models.Usage) {
	v.t.Helper()
	// The sidebar shows the last reply too, and its row has a menu of its own.
	v.click("Toggle sidebar")
	v.untilGone("New conversation")
	v.checkLedger(answerTo(last))
	v.tt.Key(0, ui.KeyEscape)
	v.untilGone("Compaction · Segment #1")
	v.checkSpeed(used)
	v.app.ToggleOverview()
	v.tt.Key(0, ui.KeyEscape)
	v.untilGone("Output speed")
	v.checkCache()
	v.app.ToggleOverview()
	v.tt.Key(0, ui.KeyEscape)
	v.tt.Key(0, ui.KeyEscape)
	v.untilGone("Hit rate")
	v.checkCost()
	v.app.ToggleOverview()
	v.tt.Key(0, ui.KeyEscape)
	v.untilGone("By pricing")
}
