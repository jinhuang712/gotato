package window

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
)

// A model can take a while to write a tool call. From its first piece the
// text before it is done, and the conversation says that the Run goes on.
func TestAToolCallBeingWrittenShowsAsWork(t *testing.T) {
	r := newRig(t)
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task"}})
	r.app.open("s1")
	started := core.NewHeader("s1", "run-1", 1)
	started.Number = 1
	r.feed(core.RunStarted{Header: started})
	r.feed(core.TextDelta{Header: started, MessageID: "m1", Text: "I write the page."})
	r.until("the text shows alone", func() bool { return r.past("I write the page.") && !r.past("Working") })
	r.feed(core.ToolCallOpened{Header: started, MessageID: "m1", CallID: "c1", ToolID: contract.ToolWrite})
	r.until("the Run shows as going on", func() bool { return r.past("Working") })
}

// While a Run goes, the line that says so stands at the top of its work, over
// every call, or at the brief level over the newest call alone; once the Run
// ends the same line says how long it worked, and the work folds under it at
// every detail level, verbose too.
func TestTheWorkSitsUnderWorkingAndFoldsToWorked(t *testing.T) {
	for _, detail := range []string{detailBrief, detailDefault, detailVerbose} {
		a, _ := conversationOf(sampleEventsOf(t, recapScripts(t), longReadTools()), lastToolResult)
		setDetail(a, detail)
		// The sidebar says Working too, of the conversation that runs.
		a.room.sidebarHidden.Set(true)
		tt := ui.NewTester(a.View, snapWidth, sheetHeight)
		settle(tt)
		working, live := tt.Find("Working")
		call, shown := tt.Find(sampleRecaps["c2"])
		if detail == detailBrief {
			_, older := tt.Find(sampleRecaps["c2"])
			call, shown = tt.Find(sampleRecaps["c6"])
			if older {
				t.Errorf("brief level: live work shows an older call than the newest: %q", tt.Texts())
			}
		}
		if !live || !shown || working.Y >= call.Y {
			t.Errorf("level %s: Working at %v (%v) is not over the call at %v (%v)", detail, working, live, call, shown)
		}
		// A single hairline spans the reading column, including in Brief
		// where the clickable heading is only as wide as its text.
		frame := tt.Image()
		left := int(working.X) + 2
		right := left + columnWidth - 5
		lines := 0
		for y := int(working.Y + working.H); y < int(call.Y); y++ {
			if c := frame.RGBAAt(left, y); c != frame.RGBAAt(left, int(working.Y)-1) && c == frame.RGBAAt(right, y) {
				lines++
			}
		}
		if lines != 1 {
			t.Errorf("%s: %d rows of ink under Working, want one", detail, lines)
		}
		a, _ = conversationOf(sampleEventsOf(t, recapScripts(t), longReadTools()), nil)
		setDetail(a, detail)
		tt = ui.NewTester(a.View, snapWidth, sheetHeight)
		settle(tt)
		if _, shown := tt.Find(sampleRecaps["c2"]); shown || !slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.HasPrefix(s, "Worked") }) {
			t.Errorf("level %s: the ended work did not fold to Worked: %q", detail, tt.Texts())
		}
	}
}

// The header starts at the column edge. Only its elapsed time needs to change.
func TestLiveWorkingTime(t *testing.T) {
	start := time.Unix(60, 0)
	a := App{now: func() time.Time { return ui.Current().Now() }}
	cv := newConversation("s1", func() {})
	head := core.Header{Time: start, RunID: "run"}
	cv.state().Apply(core.RunStarted{Header: head})
	tt := ui.NewTesterWith(func() {
		ui.Current().SetThemes(lightTheme, darkTheme)
		a.working(cv, func() streamRow { return streamRow{} })
	}, 320, toolRow, ui.TesterOptions{Now: start})
	tt.Frame()
	label := boxOf(t, tt, "Working")
	if label.X != 0 || !tt.HasExactText("for 0s") {
		t.Errorf("at start: Working at %v, text %q", label, tt.Texts())
	}
	before := tt.Stats()
	tt.Advance(94 * time.Second)
	elapsed := boxOf(t, tt, "for 1m 34s")
	if elapsed.X < label.X+label.W || elapsed.Y != label.Y || elapsed.H != label.H {
		t.Errorf("Working at %v and the time at %v should read as one line", label, elapsed)
	}
	tt.Advance(time.Second)
	if !tt.HasExactText("for 1m 35s") || tt.Stats().Made != before.Made {
		t.Errorf("time should tick in place: %q", tt.Texts())
	}

	// A retry changes the status but the time still measures the whole Run.
	cv.state().Apply(core.ModelRetried{RunID: head.RunID, Attempt: 1, WaitMS: 43_000})
	cv.live.Notify()
	tt.Frame()
	if !tt.HasExactText(wordWaiting) || !tt.HasExactText("· 1m 35s") {
		t.Errorf("waiting for a retry: %q", tt.Texts())
	}
}
