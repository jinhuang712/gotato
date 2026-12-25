package window

import (
	"cmp"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// toolBody builds what a tool call wrote or returned, in a block under its
// line: its live output while it runs, and its result after. A result too
// long to keep whole ends with a quiet line that says how much it was. It
// follows the call as it runs and ends.
func (a *App) toolBody(cv *conversation, it *timeline.Item) {
	if a.detail() == detailVerbose {
		editorBlock(cv, it)
		return
	}
	outputBlock(func() string {
		cv.state()
		return cmp.Or(toolOutput(it), "No output")
	})
	ui.Show(func() bool {
		cv.state()
		return it.Tool.Whole > 0
	}, func() {
		labelOf(func() string {
			cv.state()
			return "Showing the start of " + lengthText(it.Tool.Whole)
		}).Style(s.Padding(gapTight, toolPad, 0, toolPad))
	})
}

// toolOutput is what a tool call wrote or returned, as its block shows it:
// its live output while it runs, and its result after. Of a result that is too
// long to keep it is the start.
func toolOutput(it *timeline.Item) string {
	text := it.Text
	if it.Tool.State == timeline.ToolRunning || text == "" {
		text = it.Tool.Output
	}
	return strings.TrimRight(text, "\n")
}
