package window

import (
	"image"

	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

func inspectionSample(t *testing.T) *App {
	t.Helper()
	a := sampleApp()
	cv := newConversation("s1", func() {})
	// Use fixed times and names so the light and dark shots can be compared.
	recaps := []string{
		"Conversation layout",
		"Separate session state",
		"Window refactor\nThe window draws the conversation. Session state lives outside the view. Streaming preserves the reader’s scroll position.",
		"Keyboard input",
		"Reconnect sessions",
	}
	active := []int{}
	for i, recap := range recaps {
		head := core.NewHeader("s1", "", 0)
		head.Number = cv.live.Peek().Head() + 1
		from := fixedNow.Add(time.Duration(i) * 23 * time.Minute)
		seg := core.Segment{Number: i + 1, Recap: recap, From: from, To: from.Add(22 * time.Minute)}
		cp := &core.Compaction{Segment: i + 1, At: seg.To, TokensBefore: 98500, TokensAfter: 14500}
		why := core.CompactionWhyPastSoftCeiling
		if i == 2 {
			why = core.CompactionWhyPastBudget
			cp.Merged = active
			for _, id := range active {
				start := fixedNow.Add(time.Duration(id-1) * 23 * time.Minute)
				seg.Merged = append(seg.Merged, core.MergedSegment{Number: id, From: start, To: start.Add(22 * time.Minute)})
			}
			seg.From = fixedNow
			active = nil
		}
		active = append(active, seg.Number)
		cv.live.Peek().Apply(core.SegmentClosed{Header: head, Segment: seg})
		head.Number++
		cv.live.Peek().Apply(core.CompactionEnded{Header: head, Compaction: cp, Why: why, Segments: active})
	}
	head := core.NewHeader("s1", "", 0)
	head.Number = cv.live.Peek().Head() + 1
	cv.live.Peek().Apply(core.ContextBuilt{Header: head, Parts: []core.ContextPart{
		{Kind: core.ContextPartKindTools, Name: "MCP · GitHub", Tokens: 2500},
		{Kind: core.ContextPartKindToolResult, Name: "read", Tokens: 17500},
		{Kind: core.ContextPartKindInstruction, Tokens: 3200},
		{Kind: core.ContextPartKindReply, Tokens: 30100},
		{Kind: core.ContextPartKindUser, Tokens: 10300},
		{Kind: core.ContextPartKindNotice, Tokens: 2700},
		{Kind: core.ContextPartKindTools, Name: "Built-in", Tokens: 5900},
		{Kind: core.ContextPartKindSegment, Name: "3", Tokens: 2100},
		{Kind: core.ContextPartKindSegment, Name: "4", Tokens: 1600},
		{Kind: core.ContextPartKindSegment, Name: "5", Tokens: 900},
	}})
	cv.budget.tokens = 5500
	a.convs.byID[cv.id] = cv
	a.convs.selected.Set(cv.id)
	setCatalogModels(a, func(ms []contract.ModelInfo) []contract.ModelInfo {
		for i := range ms {
			ms[i].WindowTokens = 128000
		}
		return ms
	})
	a.sizes.ceilings.hear(contract.SoftCeilings{Models: []contract.SoftCeiling{{Model: a.picker.model(), Tokens: 96_000, HardTokens: 112_000}}})
	a.room.overviewShown.Set(true)
	a.ToggleContext()
	return a
}

func TestContextWindow(t *testing.T) {
	a := inspectionSample(t)
	tt := ui.NewTester(a.View, 1320, 778)
	settle(tt)
	find := func(label string) ui.Rect {
		t.Helper()
		rect, ok := tt.Find(label)
		if !ok {
			t.Fatalf("no %s in %q", label, tt.Texts())
		}
		return rect
	}
	if left, right := find("Conversation"), find("Segment #3"); left.X >= right.X || left.Y != right.Y {
		t.Fatalf("column heads %v %v", left, right)
	}
	for _, hidden := range []string{"Usage", "Context card", "Send"} {
		if _, ok := tt.Find(hidden); ok {
			t.Errorf("%s still visible", hidden)
		}
	}
	for _, label := range []string{"Soft limit", "Hard limit", "History", "Current", "96k", "Segment budget 4.6k / 5.5k"} {
		find(label)
	}
	if find("Conversation").Y >= find("Tool results").Y || find("Tool results").Y >= find("Tools").Y {
		t.Fatal("breakdown out of order")
	}
	if err := tt.Click("Conversation"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if find("Assistant replies").Y >= find("Your messages").Y {
		t.Fatal("details out of order")
	}
	tt.Resize(590, 800)
	settle(tt)
	if find("Instructions").Y >= find("Segment #3").Y {
		t.Fatal("columns did not stack")
	}
	if err := tt.Click("Collapse to card"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	find("Context card")
}

// How full the window is and the budget of the segments are in the tokens of the
// provider, which the limits of the model are stated in: a request that the
// provider counted at twice its estimate fills twice as much.
func TestTheContextFillsTheWindowAsTheProviderCounts(t *testing.T) {
	a := inspectionSample(t)
	tt := ui.NewTester(a.View, 1320, 778)
	settle(tt)
	cv := a.convs.current()
	h := core.NewHeader("s1", "", 0)
	h.Number = cv.live.Peek().Head() + 1
	cv.drain(&feed{inbox: []core.Event{core.TurnEnded{Header: h, Usage: models.Usage{InputTokens: 2 * 76_800}}}})
	settle(tt)
	for _, shown := range []string{"153.6k", "120%", "0 available", "Segment budget 9.2k / 11k", "80.8k"} {
		if _, ok := tt.Find(shown); !ok {
			t.Errorf("no %q in %q", shown, tt.Texts())
		}
	}
	rows := contextMessageRows(record.Report{Request: models.ModelRequest{SystemInstructions: "12345678"}}, cv.state().Contents().Rate)
	if rows[0].tokens != 4 {
		t.Errorf("8 bytes of the next request are %d tokens beside that, want 4", rows[0].tokens)
	}
}

func TestSnapshotContextWindow(t *testing.T) {
	a := inspectionSample(t)
	snapEach(t, "context-window", image.Pt(1320, 778), a.View, func(tt *ui.Tester) {
		settle(tt)
		if err := tt.Click("Segment #3"); err != nil {
			t.Fatal(err)
		}
	})
}

func TestContextReturnKeepsDraft(t *testing.T) {
	r := newRig(t)
	r.openPriced()
	r.tt.Type("keep this draft")
	r.app.ToggleContext()
	settle(r.tt)
	r.clickMessageControl(messagesTitle)
	r.tt.Key(0, ui.KeyEscape)
	settle(r.tt)
	if !r.shows("Breakdown") {
		t.Fatal("Escape left Context from Preview")
	}
	r.tt.Key(0, ui.KeyEscape)
	settle(r.tt)
	r.tt.Type(" here")
	if got := r.app.draft.Peek(); got != "keep this draft here" {
		t.Fatalf("composer after shrinking: %q", got)
	}
}

func TestSnapshotContextStacked(t *testing.T) {
	a := inspectionSample(t)
	snap(t, "context-stacked", 466, 925, a.View)
}

func TestContextFollowsConversation(t *testing.T) {
	r := newRig(t)
	r.app.ToggleContext()
	r.openPriced()
	if r.app.panes.shown() == paneInspection {
		t.Fatal("empty-window shortcut carried into a new conversation")
	}
	r.app.ToggleContext()
	settle(r.tt)
	r.app.ToggleSettings()
	settle(r.tt)
	if r.shows("Breakdown") || r.app.panes.shown() == paneInspection {
		t.Fatal("Context and Settings shown together")
	}
	r.app.ToggleSettings()
	r.app.ToggleContext()
	settle(r.tt)
	r.app.NewConversation()
	if r.app.panes.now.Peek().target.card != "" {
		t.Fatal("Context still armed after starting a conversation")
	}
}

func TestContextPreviewWaitsForHistory(t *testing.T) {
	r, cv := openMessageInspection(t)
	cv.read.Set(false)
	settle(r.tt)
	r.clickMessageControl(messagesTitle)
	if !r.shows("Loading conversation") {
		t.Fatalf("preview before catch-up: %q", r.tt.Texts())
	}
	cv.read.Set(true)
	r.until("inspection after catch-up", func() bool { return r.inspections() == 1 })
}
