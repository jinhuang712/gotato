package window

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/timeline"
	"github.com/jinhuang712/gotato/harness/contract"
)

// The sizes of a tool call's line, in points.
const (
	// toolRow is the height of the line, and toolPad the room inside the
	// block that unfolds under it.
	toolRow = 22
	toolPad = 12
	// toolBodyMax is the tallest the unfolded block gets before it scrolls.
	toolBodyMax = 280
)

// toolLine builds one tool call where it happened, as one line of text:
// what was done, what it was done to, and a fact about how it went. A click
// unfolds what came back. The line has no ground, no mark and no button
// that approves anything.
func (a *App) toolLine(c *ui.Context, cv *conversation, it *timeline.Item) {
	t := it.Tool
	open := cv.open[it.ID]
	a.fold(c, folding{key: it.ID, open: open, cv: cv}, func(float32) {
		line := ui.ButtonBase(c.Key("tool-" + it.ID)).Height(toolRow)
		ink, soft := a.toolInks(t, open || line.Hovered())
		line.Children(func() { a.toolWords(c, t, ink, soft) })
		a.toolMenu(c, line, it)
		if line.Clicked() {
			cv.toggle(it.ID)
		}
	}, func() { a.toolBody(c, it) })
}

// toolWords builds the words of a tool call's line: the verb, which pulses
// while the call runs, the target in the code font, and the fact at the end
// when there is one.
func (a *App) toolWords(c *ui.Context, t *timeline.ToolCall, ink, soft ui.Color) {
	ui.Row(c).FillWidth().Gap(gapLoose).Children(func() {
		if t.State == timeline.ToolRunning {
			a.liveWord(c, toolVerb(t), sizeUI, ink)
		} else {
			ui.Text(c, toolVerb(t)).FontSize(sizeUI).TextColor(ink).SingleLine().Shrink(0)
		}
		ui.Text(c, t.Summary).Font("monospace").FontSize(sizeCode).TextColor(soft).SingleLine().Shrink(1).MinWidth(0)
		if meta := a.toolMeta(c, t); meta != "" {
			ui.Text(c, meta).FontSize(sizeCaption).TextColor(soft).SingleLine().Shrink(0).FontFeatures("tnum")
		}
	})
}

// toolInks are the colors of a line's verb and of the rest of it: muted,
// one step stronger under the pointer or unfolded, and red for a call that
// failed.
func (a *App) toolInks(t *timeline.ToolCall, lit bool) (ink, soft ui.Color) {
	switch {
	case t.State == timeline.ToolFailed || t.State == timeline.ToolBlocked:
		return a.look.bad, a.look.bad
	case lit:
		return a.look.text, a.look.text2
	default:
		return a.look.text2, a.look.muted
	}
}

// toolVerbs are the words for what each tool did and, while it runs, does.
// A tool with no entry is named by its ID.
var toolVerbs = map[string][2]string{
	contract.ToolRead:      {"Read", "Reading"},
	contract.ToolWrite:     {"Wrote", "Writing"},
	contract.ToolEdit:      {"Edited", "Editing"},
	contract.ToolBash:      {"Ran", "Running"},
	contract.ToolLoadSkill: {"Loaded skill", "Loading skill"},
}

// toolVerb is the word a tool call's line starts with.
func toolVerb(t *timeline.ToolCall) string {
	verbs, ok := toolVerbs[t.ToolID]
	if !ok {
		return t.ToolID
	}
	if t.State == timeline.ToolPending || t.State == timeline.ToolRunning {
		return verbs[1]
	}
	return verbs[0]
}

// toolMeta is the short fact at the end of a line: how a call that did not
// complete ended, the lines a change added and removed, a command's exit
// code, or how long a slow call took. A call that went well and fast says
// nothing.
func (a *App) toolMeta(c *ui.Context, t *timeline.ToolCall) string {
	switch t.State {
	case timeline.ToolPending:
		return ""
	case timeline.ToolRunning:
		if t.Started.IsZero() {
			return ""
		}
		return a.ticking(c, t.Started)
	case timeline.ToolCanceled:
		return "stopped"
	case timeline.ToolFailed:
		if t.Interrupted {
			return "interrupted"
		}
		return "failed"
	case timeline.ToolBlocked:
		return "blocked"
	}
	if added, ok := t.Metadata[contract.MetaAdded]; ok {
		return "+" + added + " −" + t.Metadata[contract.MetaRemoved]
	}
	if code := t.Metadata[contract.MetaExitCode]; code != "" && code != "0" {
		return "exit " + code
	}
	if n := changedCount(t.Metadata); n > 0 {
		return fmt.Sprintf("%d changed", n)
	}
	return seconds(t.Elapsed)
}

// changedCount is how many files a command's result says it changed.
func changedCount(meta map[string]string) int {
	var files []contract.ChangedFile
	_ = json.Unmarshal([]byte(meta[contract.MetaChanged]), &files)
	more, _ := strconv.Atoi(meta[contract.MetaChangedMore])
	return len(files) + more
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

// toolBody builds what a tool call wrote or returned, in a block under its
// line: its live output while it runs, and its result after. A result too
// long to keep whole ends with a quiet line that says how much it was.
func (a *App) toolBody(c *ui.Context, it *timeline.Item) {
	text := toolOutput(it)
	if text == "" {
		text = "No output"
	}
	ui.Scroll(c).MaxHeight(toolBodyMax).Radius(radiusControl).Background(a.look.fill).Children(func() {
		ui.Text(c, text).Selectable().Font("monospace").FontSize(sizeCode).LineHeight(lineHeight).TextColor(a.look.text2).
			Padding(gapLoose+2, toolPad)
	})
	if !it.Tool.Spilled {
		return
	}
	note := "Showing the start of the result"
	if _, size := spillCut(it.Text); size != "" {
		note = "Showing the start of " + size
	}
	a.label(c, note).Padding(gapTight, toolPad, 0, toolPad)
}
