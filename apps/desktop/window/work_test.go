package window

import (
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
)

// A model can take a while to write a tool call. From its first piece the
// text before it is done, and the conversation says that the Run goes on.
func TestAToolCallBeingWrittenShowsAsWork(t *testing.T) {
	r := newRig(t)
	r.app.sessions.Set([]contract.SessionInfo{{ID: "s1", Title: "A task"}})
	r.app.open("s1")
	started := core.NewHeader("s1", "run-1", 1)
	started.Number = 1
	r.feed(core.RunStarted{Header: started})
	r.feed(core.TextDelta{Header: started, MessageID: "m1", Text: "I write the page."})
	r.until("the text shows alone", func() bool { return r.shows("I write the page.") && !r.shows("Working") })
	r.feed(core.ToolCallOpened{Header: started, MessageID: "m1", CallID: "c1", ToolID: contract.ToolWrite})
	r.until("the Run shows as going on", func() bool { return r.shows("Working") })
}
