package window

import (
	"image/color"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// Every notice and tip icon parses cleanly with nothing MyGo leaves out, and
// centered notice pills pick the clock only for time-away notices.
func TestNoticeIconsParseAndChoose(t *testing.T) {
	icons := map[string]*ui.SVG{
		"reconnect":  iconReconnect,
		"dropped":    iconDropped,
		"queue":      iconQueue,
		"compaction": iconCompaction,
		"alert":      iconAlert,
		"key":        iconKey,
		"about":      iconAbout,
		"clock":      iconClock,
	}
	for name, svg := range icons {
		if svg == nil {
			t.Fatalf("%s icon is nil", name)
		}
		if w, h := svg.Size(); w <= 0 || h <= 0 {
			t.Errorf("%s icon size = %vx%v, want positive", name, w, h)
		}
		if u := svg.Unsupported(); len(u) > 0 {
			t.Errorf("%s icon has unsupported SVG elements: %v", name, u)
		}
		if img := svg.Image(16, 16, color.Black); img == nil {
			t.Errorf("%s icon drew no image", name)
		}
	}
	if got := noticeIcon(core.NoticeTimeAway); got != iconClock {
		t.Errorf("noticeIcon(%q) != iconClock", core.NoticeTimeAway)
	}
	for _, kind := range []string{"sub_agent", core.NoticeContinue, ""} {
		if got := noticeIcon(kind); got != iconAbout {
			t.Errorf("noticeIcon(%q) != iconAbout", kind)
		}
	}
}

// noticeDemoEvents builds one short conversation covering pills, a compaction
// divider with its recap text, a dropped queued message, and a failed Run.
func noticeDemoEvents(id string) []core.Event {
	var n uint64
	head := func() core.Header {
		n++
		h := core.NewHeader(models.SessionID(id), "run-1", 1)
		h.Number = n
		h.Time = fixedNow.Add(time.Duration(n) * time.Second)
		return h
	}
	stoppedHead := func() core.Header {
		n++
		h := core.NewHeader(models.SessionID(id), "run-0", 1)
		h.Number = n
		h.Time = fixedNow.Add(time.Duration(n) * time.Second)
		return h
	}
	away := models.Message{ID: "n1", Role: models.RoleNotice, Notice: &models.NoticeInfo{Kind: core.NoticeTimeAway},
		Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "You were away for 2 hours."}}}
	sub := models.Message{ID: "n2", Role: models.RoleNotice, Notice: &models.NoticeInfo{Kind: "sub_agent"},
		Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "Sub-agent finished: check-links"}}}
	return []core.Event{
		core.RunStarted{Header: stoppedHead()},
		core.MessageCommitted{Header: stoppedHead(), Message: models.UserMessage("Check the build first."), Source: "prompt"},
		core.RunEnded{Header: stoppedHead(), Status: core.RunStatusCanceled},
		core.RunStarted{Header: head()},
		core.MessageCommitted{Header: head(), Message: models.UserMessage("Check again and summarize."), Source: "prompt"},
		core.NoticeCommitted{Header: head(), Message: away},
		core.NoticeCommitted{Header: head(), Message: sub},
		core.SegmentClosed{Header: head(), Segment: core.Segment{
			Number: 1, Recap: "Compacted earlier test output.",
			Messages: []models.Message{models.UserMessage("<recap n=\"1\">\nCompacted earlier test output.\n</recap>")},
		}},
		core.CompactionEnded{Header: head(), Why: core.CompactionWhyPastCeiling, Compaction: &core.Compaction{Segment: 1, TokensBefore: 312_000, TokensAfter: 48_000}},
		waiting(head(), "d1", "Check dark mode contrast too"),
		core.MessageDropped{Header: head(), MessageID: "d1", Source: core.MessageSourceSteer, Why: "run_ended"},
		core.RunEnded{Header: head(), Status: core.RunStatusFailed, Cause: models.CodeModelFailure, Error: "rate_limit_exceeded: try again in 12s"},
	}
}

// All four tip and notice surfaces render offscreen with their icons intact
// across unconnected, reconnecting, failed, compaction, and queued states.
func TestTipsAndNoticesRenderWithIcons(t *testing.T) {
	a := sampleApp()
	cv := newConversation("s1", func() {})
	state := cv.live.Peek()
	for _, e := range noticeDemoEvents("s1") {
		state.Apply(e)
	}
	a.convs.byID["s1"] = cv
	a.convs.selected.Set("s1")
	a.sizes.ceilings.hear(suggestedFor("anthropic/claude-sonnet-5-5"))
	a.link.Set(linkUp)
	a.catalog.learn(func(c contract.Catalog) contract.Catalog {
		c.KeySet = false
		return c
	})

	tt := ui.NewTester(a.View, snapWidth, snapHeight)
	settle(tt)
	for _, want := range []string{
		lineNoModel,
		"Stopped",
		"You were away for 2 hours.",
		"Sub-agent finished: check-links",
		"Context compacted, 312k to 48k tokens",
		"A queued message was not sent: the task ended first.",
		"Compact Sonnet 5.5 at 300k instead of 400k?",
		"The model could not answer.\nrate_limit_exceeded: try again in 12s",
	} {
		if !slices.Contains(tt.Texts(), want) && !strings.Contains(strings.Join(tt.Texts(), "\n"), want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}

	// Clicking the compaction rule unfolds its recap block.
	if err := tt.Click("Context compacted, 312k to 48k tokens"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "Compacted earlier test output.") {
		t.Errorf("compaction recap did not unfold: %q", tt.Texts())
	}

	// Reconnecting state and error banner state both render cleanly.
	a.link.Set(linkRetrying)
	tt.Frame()
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "Reconnecting. Your draft is kept.") {
		t.Errorf("reconnect banner missing: %q", tt.Texts())
	}
	cv.problem.Set("The API key for Anthropic was rejected (HTTP 401).")
	tt.Frame()
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "HTTP 401") {
		t.Errorf("error banner missing: %q", tt.Texts())
	}

	// Active Run shows Stopped rule and Queued header with its icon.
	head := core.NewHeader("s1", "run-2", 0)
	head.Number = state.Head() + 1
	state.Apply(core.RunStarted{Header: head})
	head.Number++
	state.Apply(waiting(head, "q1", "Also verify dark theme spacing"))
	cv.live.Notify()
	tt.Frame()
	texts := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(texts, "Queued") || !strings.Contains(texts, "Also verify dark theme spacing") {
		t.Errorf("queue block missing: %q", tt.Texts())
	}
}

// A reply cut off by an interrupt keeps what it said under a single
// "Interrupted" rule before the interrupting message, hiding the raw
// model-facing reply_cut_off notice pill from the conversation stream.
func TestACutOffReplyShowsOneConsolidatedCue(t *testing.T) {
	const said, why = "I will split the file", "The reply above was cut off here due to user interrupt."
	build := func(extra ...core.Event) *ui.Tester {
		t.Helper()
		a := sampleApp()
		cv := newConversation("s1", func() {})
		var n uint64
		head := func() core.Header {
			n++
			h := core.NewHeader("s1", "run-1", 1)
			h.Number, h.Time = n, fixedNow.Add(time.Duration(n)*time.Second)
			return h
		}
		text := func(s string) []models.ContentPart {
			return []models.ContentPart{{Kind: models.ContentKindText, Text: s}}
		}
		events := []core.Event{
			core.RunStarted{Header: head()},
			core.MessageCommitted{Header: head(), Message: models.UserMessage("Split it"), Source: core.MessageSourcePrompt},
			core.ReplyStarted{Header: head(), MessageID: "a1"},
			core.ReplyCutOff{Header: head(), Message: models.Message{ID: "a1", Role: models.RoleAssistant, Parts: text(said)}},
			core.NoticeCommitted{Header: head(), Message: models.Message{ID: "n1", Role: models.RoleNotice, Notice: &models.NoticeInfo{Kind: core.NoticeReplyCutOff}, Parts: text(why)}},
		}
		events = append(events, extra...)
		for _, e := range events {
			cv.live.Peek().Apply(e)
		}
		a.convs.byID["s1"] = cv
		a.convs.selected.Set("s1")
		tt := ui.NewTester(a.View, snapWidth, snapHeight)
		settle(tt)
		return tt
	}

	t.Run("mid-run interrupt shows Interrupted only", func(t *testing.T) {
		h := core.NewHeader("s1", "run-1", 1)
		h.Number, h.Time = 6, fixedNow.Add(6*time.Second)
		tt := build(core.MessageCommitted{Header: h, Message: models.UserMessage("Stop, rename it"), Source: core.MessageSourceInterrupt})
		texts := tt.Texts()
		if slices.Contains(texts, why) {
			t.Fatalf("raw model-facing cut-off notice leaked into stream: %q", texts)
		}
		at := -1
		for _, want := range []string{said, "Interrupted", "Stop, rename it"} {
			next := slices.Index(texts, want)
			if next <= at {
				t.Fatalf("%q does not follow what comes before it: %q", want, texts)
			}
			at = next
		}
	})

	t.Run("stopped run shows Stopped only without duplicate Interrupted", func(t *testing.T) {
		h := core.NewHeader("s1", "run-1", 1)
		h.Number, h.Time = 6, fixedNow.Add(6*time.Second)
		tt := build(core.RunEnded{Header: h, Status: core.RunStatusCanceled})
		texts := tt.Texts()
		if slices.Contains(texts, why) || slices.Contains(texts, "Interrupted") {
			t.Fatalf("expected single Stopped cue without Interrupted or raw notice: %q", texts)
		}
		at := -1
		for _, want := range []string{said, "Stopped"} {
			next := slices.Index(texts, want)
			if next <= at {
				t.Fatalf("%q does not follow what comes before it: %q", want, texts)
			}
			at = next
		}
	})

	t.Run("stopped run with cut-off commentary and final reply hides duplicate Interrupted", func(t *testing.T) {
		rows := streamRows([]*timeline.Item{
			{ID: "u1", Kind: timeline.ItemUser, Text: "Do work"},
			{ID: "note-1", Kind: timeline.ItemReply, CutOff: true, Text: "checking"},
			{ID: "tool-1", Kind: timeline.ItemTool},
			{ID: "final-1", Kind: timeline.ItemReply, CutOff: true, Text: "partial answer"},
			{ID: "end-1", Kind: timeline.ItemRunEnd},
		}, timeline.Run{}, nil)
		ix := indexRows(rows)
		if !cutOffFollowedByRunEnd(ix, "note-1") || !cutOffFollowedByRunEnd(ix, "final-1") {
			t.Fatalf("expected both commentary inside work and final cut-off reply before RunEnd to suppress Interrupted (rows=%d)", len(rows))
		}
	})

	t.Run("failed stream shows failure block without duplicate Interrupted", func(t *testing.T) {
		h := core.NewHeader("s1", "run-1", 1)
		h.Number, h.Time = 6, fixedNow.Add(6*time.Second)
		tt := build(core.RunEnded{Header: h, Status: core.RunStatusFailed, Cause: models.CodeModelFailure, Error: "stream dropped"})
		texts := tt.Texts()
		if slices.Contains(texts, why) || slices.Contains(texts, "Interrupted") {
			t.Fatalf("expected failure card alone without Interrupted or raw notice: %q", texts)
		}
		if !strings.Contains(strings.Join(texts, "\n"), "stream dropped") {
			t.Fatalf("missing failure detail: %q", texts)
		}
	})
}

// Snapshots the four notice and tip surfaces in light and dark appearance.
func TestSnapshotNoticeIcons(t *testing.T) {
	a := sampleApp()
	cv := newConversation("s1", func() {})
	state := cv.live.Peek()
	for _, e := range noticeDemoEvents("s1") {
		state.Apply(e)
	}
	a.convs.byID["s1"] = cv
	a.convs.selected.Set("s1")
	cv.problem.Set("The API key for Anthropic was rejected (HTTP 401).")
	a.sizes.ceilings.hear(suggestedFor("anthropic/claude-sonnet-5-5"))
	snap(t, "notice-icons", snapWidth, snapHeight, a.View)
}
