package window

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/timeline"
)

// The sizes of the Overview pane, in points.
const (
	// overviewPad is the room around the pane's sections, and sectionGap the
	// room between two of them.
	overviewPad = 20
	sectionGap  = 22
	// cardRow is the height of one line of a section.
	cardRow = 22
	// partsHeight is the height of the bar that shows what a request holds.
	partsHeight = 6
	// listMax is the most lines a section lists before it says how many
	// more there are.
	listMax = 6
)

// partShades are the shares of the text color the 5 parts of a request are
// drawn in, from the instruction to the tool results: one ink, no hue.
var partShades = [...]float32{0.85, 0.65, 0.48, 0.32, 0.18}

// overview builds the right pane: what code knows about the open
// conversation, with no token spent on it. A section shows once it has
// something to say, and whitespace alone parts one from the next.
func (a *App) overview(c *ui.Context, cv *conversation) {
	ui.Scroll(c).Width(overviewWidth).Shrink(0).Background(a.look.chrome).Children(func() {
		ui.Column(c).Padding(headerHeight, overviewPad, overviewPad, overviewPad).Gap(sectionGap).Children(func() {
			if cv == nil {
				a.label(c, "Nothing yet")
				return
			}
			ledger := cv.state.Ledger()
			a.contextCard(c, cv)
			a.changedCard(c, cv, ledger.Changed)
			a.listCard(c, "Files", fmt.Sprintf("%d read", len(ledger.Read)), a.relative(cv, ledger.Read))
			a.listCard(c, "Skills", fmt.Sprintf("%d loaded", len(ledger.Skills)), ledger.Skills)
			a.listCard(c, "Background tasks", fmt.Sprintf("%d", len(ledger.Tasks)), taskLines(ledger.Tasks))
		})
	})
}

// card builds one section of the pane: a title, a fact at its end, and its
// lines under them. It has no ground and no edge.
func (a *App) card(c *ui.Context, title, fact string, lines func()) {
	ui.Column(c).Children(func() {
		ui.Row(c).Height(cardRow + 4).Gap(gapLoose).Children(func() {
			ui.Text(c, title).FontSize(sizeUI).SingleLine().Grow(1).MinWidth(0)
			ui.Text(c, fact).FontSize(sizeCaption).TextColor(a.look.muted).SingleLine().FontFeatures("tnum")
		})
		lines()
	})
}

// contextCard builds the card of the model's Context: how full it is, and
// the 5 parts the last request held.
func (a *App) contextCard(c *ui.Context, cv *conversation) {
	ctx := cv.state.Context()
	fact := fmt.Sprintf("%.0f%%", a.contextShare(cv)*percent)
	a.card(c, "Context", fact, func() {
		parts := []int{ctx.SystemTokens, ctx.ToolDefsTokens, ctx.SegmentsTokens, ctx.HistoryTokens, ctx.ToolResultsTokens}
		ui.Row(c).Height(partsHeight).Margin(2, 0, gapTight, 0).Gap(1).Radius(partsHeight / 2).Clip().Children(func() {
			for i, tokens := range parts {
				if tokens > 0 {
					ui.Box(c).FillHeight().Grow(float32(tokens)).Background(a.look.text.Alpha(partShades[i]))
				}
			}
		})
		a.label(c, a.contextLine(ctx))
	})
}

// contextLine says how many tokens the last request held, of how many the
// model takes, and how often the Context was compacted once it was.
func (a *App) contextLine(ctx timeline.Context) string {
	line := thousands(ctx.TotalTokens) + " tokens"
	if window := a.windowTokens(); window > 0 {
		line = thousands(ctx.TotalTokens) + " of " + thousands(window) + " tokens"
	}
	switch ctx.Compactions {
	case 0:
		return line
	case 1:
		return line + ", compacted once"
	default:
		return fmt.Sprintf("%s, compacted %d times", line, ctx.Compactions)
	}
}

// changedCard builds the card of the files the conversation changed, each
// with the lines it added and removed.
func (a *App) changedCard(c *ui.Context, cv *conversation, changed []timeline.FileChange) {
	if len(changed) == 0 {
		return
	}
	added, removed := 0, 0
	for _, f := range changed {
		added, removed = added+f.Added, removed+f.Removed
	}
	total := ""
	if len(changed) > 1 {
		total = fmt.Sprintf("+%d \u2212%d", added, removed)
	}
	a.card(c, "Changed files", total, func() {
		for i, f := range changed {
			if i == listMax {
				a.label(c, fmt.Sprintf("%d more", len(changed)-listMax))
				break
			}
			ui.Row(c).Height(cardRow).Gap(gapLoose).Children(func() {
				a.pathLine(c, a.relative(cv, []string{f.Path})[0])
				ui.Text(c, fmt.Sprintf("+%d \u2212%d", f.Added, f.Removed)).FontSize(sizeCaption).
					TextColor(a.look.muted).SingleLine().FontFeatures("tnum")
			})
		}
	})
}

// listCard builds a card that lists lines of text. It shows nothing when it
// has no line.
func (a *App) listCard(c *ui.Context, title, fact string, lines []string) {
	if len(lines) == 0 {
		return
	}
	a.card(c, title, fact, func() {
		for i, line := range lines {
			if i == listMax {
				a.label(c, fmt.Sprintf("%d more", len(lines)-listMax))
				break
			}
			ui.Row(c).Height(cardRow).Children(func() { a.pathLine(c, line) })
		}
	})
}

// pathLine builds one path or command in the code font, cut in its middle
// when it is too long.
func (a *App) pathLine(c *ui.Context, text string) {
	ui.Text(c, text).Font("monospace").FontSize(sizeCaption).TextColor(a.look.text2).
		SingleLine().TruncateMiddle().Grow(1).MinWidth(0)
}

// relative writes paths relative to the conversation's folder, and one
// outside it with the home directory as "~".
func (a *App) relative(cv *conversation, paths []string) []string {
	root := a.workspaceOf(cv)
	out := make([]string, len(paths))
	for i, p := range paths {
		if rest, ok := strings.CutPrefix(p, root+"/"); ok {
			out[i] = rest
			continue
		}
		out[i] = a.short(p)
	}
	return out
}

// taskLines writes each background task as its command.
func taskLines(tasks []timeline.TaskRef) []string {
	out := make([]string, len(tasks))
	for i, t := range tasks {
		out[i] = t.Command
	}
	return out
}
