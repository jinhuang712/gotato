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
		a.editorBlock(cv, it)
		return
	}
	a.outputBlock(func() string {
		cv.state()
		return cmp.Or(toolOutput(it), "No output")
	})
	ui.Show(func() bool {
		cv.state()
		return it.Tool.Spilled
	}, func() {
		a.labelOf(func() string {
			cv.state()
			return spillNote(it.Text)
		}).Style(s.Padding(gapTight, toolPad, 0, toolPad))
	})
}

// toolOutput is what a tool call wrote or returned, as its block shows it:
// its live output while it runs, and its result after. Of a result cut for
// being too long it is the part kept.
func toolOutput(it *timeline.Item) string {
	text := it.Text
	if it.Tool.State == timeline.ToolRunning || text == "" {
		text = it.Tool.Output
	}
	if it.Tool.Spilled {
		text, _ = spillCut(text)
	}
	return strings.TrimRight(text, "\n")
}

// spillMark starts the line the runtime ends the kept part of a cut result
// with, for the model: it names the whole size, and how to read the rest.
const spillMark = "[Result cut: "

// spillCut splits a cut result into the part kept and the size of the whole,
// as the runtime writes it ("48 KiB"). A result with no such line is kept
// whole, with no size.
func spillCut(text string) (kept, size string) {
	kept, after, found := strings.CutLast(text, spillMark)
	if !found {
		return text, ""
	}
	size, _, _ = strings.Cut(after, ",")
	return kept, size
}

// spillNote is the quiet line under a result cut for being too long: how
// much the whole result was, when it says.
func spillNote(text string) string {
	if _, size := spillCut(text); size != "" {
		return "Showing the start of " + size
	}
	return "Showing the start of the result"
}
