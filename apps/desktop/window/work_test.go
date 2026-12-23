package window

import (
	"slices"
	"strings"
	"testing"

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
	for _, detail := range []detailLevel{detailBrief, detailDefault, detailVerbose} {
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
			t.Errorf("level %d: Working at %v (%v) is not over the call at %v (%v)", detail, working, live, call, shown)
		}
		a, _ = conversationOf(sampleEventsOf(t, recapScripts(t), longReadTools()), nil)
		setDetail(a, detail)
		tt = ui.NewTester(a.View, snapWidth, sheetHeight)
		settle(tt)
		if _, shown := tt.Find(sampleRecaps["c2"]); shown || !slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.HasPrefix(s, "Worked") }) {
			t.Errorf("level %d: the ended work did not fold to Worked: %q", detail, tt.Texts())
		}
	}
}
