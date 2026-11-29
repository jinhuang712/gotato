package window

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/apps/desktop/timeline"
)

// The sizes of a tool call's card, in points.
const (
	// toolRow is the height of the card's one line, and toolPad the room
	// left and right inside the card.
	toolRow = 34
	toolPad = 12
	// toolBodyMax is the tallest a card's output gets before it scrolls.
	toolBodyMax = 280
)

// toolCard builds one tool call where it happened: one line with its state,
// its name, what it worked on and how long it took, which unfolds to what
// came back. It has no button that approves anything.
func (a *App) toolCard(c *ui.Context, cv *conversation, it *timeline.Item) {
	t := it.Tool
	open := cv.open[it.ID]
	ground, ink, soft := a.look.fill, a.look.text, a.look.muted
	if t.State == timeline.ToolFailed || t.State == timeline.ToolBlocked {
		ground, ink, soft = a.look.badSoft, a.look.bad, a.look.bad
	}
	ui.Column(c).Background(ground).Radius(radiusControl).Clip().Children(func() {
		head := ui.ButtonBase(c.Key("tool-" + it.ID)).Height(toolRow).PaddingX(toolPad)
		head.Children(func() {
			ui.Row(c).FillWidth().Gap(gapLoose + 2).Children(func() {
				a.toolMark(c, t)
				ui.Text(c, t.ToolID).Font("monospace").FontSize(sizeCode).FontWeight(weightMedium).TextColor(ink).SingleLine()
				ui.Text(c, t.Summary).Font("monospace").FontSize(sizeCode).TextColor(soft).SingleLine().Grow(1).MinWidth(0)
				ui.Text(c, toolMeta(t)).Font("monospace").FontSize(sizeCaption).TextColor(soft).SingleLine().FontFeatures("tnum")
				chevron := iconRight
				if open {
					chevron = iconDown
				}
				ui.Icon(c, chevron).Size(iconSize-3, iconSize-3).TextColor(soft)
			})
		})
		if head.Clicked() {
			cv.open[it.ID] = !open
			cv.list.HoldPlace()
		}
		if open {
			a.toolBody(c, it, ink)
		}
	})
}

// toolMark builds the mark of a tool call's state: a spinner while it runs,
// and a dot in the state's color after.
func (a *App) toolMark(c *ui.Context, t *timeline.ToolCall) {
	if t.State == timeline.ToolRunning {
		ui.Spinner(c).Size(dotSize+4, dotSize+4)
		return
	}
	ink := a.look.muted
	switch t.State {
	case timeline.ToolOK:
		ink = a.look.ok
		if code := t.Metadata[contract.MetaExitCode]; code != "" && code != "0" {
			ink = a.look.warn
		}
	case timeline.ToolFailed, timeline.ToolBlocked:
		ink = a.look.bad
	}
	ui.Box(c).Size(dotSize+2, dotSize+2).Margin(0, 1).Radius((dotSize + 2) / 2).Background(ink)
}

// toolMeta is the short fact at the end of a card's line: the lines a change
// added and removed, a command's exit code, or how long the call took.
func toolMeta(t *timeline.ToolCall) string {
	switch t.State {
	case timeline.ToolPending:
		return "waiting"
	case timeline.ToolRunning:
		return "running"
	case timeline.ToolCanceled:
		return "stopped"
	}
	if added, ok := t.Metadata[contract.MetaAdded]; ok {
		return "+" + added + " -" + t.Metadata[contract.MetaRemoved]
	}
	if code := t.Metadata[contract.MetaExitCode]; code != "" && code != "0" {
		return "exit " + code + ", " + seconds(t.Elapsed)
	}
	return seconds(t.Elapsed)
}

// toolBody builds what a tool call wrote or returned, under a line: its
// live output while it runs, and its result after.
func (a *App) toolBody(c *ui.Context, it *timeline.Item, ink ui.Color) {
	text := it.Text
	if it.Tool.State == timeline.ToolRunning || text == "" {
		text = it.Tool.Output
	}
	text = strings.TrimRight(text, "\n")
	if text == "" {
		text = "No output."
	}
	ui.Box(c).Height(1).Background(a.look.line)
	ui.Scroll(c).MaxHeight(toolBodyMax).Children(func() {
		ui.Text(c, text).Selectable().Font("monospace").FontSize(sizeCode).LineHeight(lineHeight).TextColor(ink).
			Padding(gapLoose+2, toolPad)
	})
}
