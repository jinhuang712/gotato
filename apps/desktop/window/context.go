package window

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/timeline"
)

// The sizes of the Context view, in points.
const (
	// contextPad is the room around the view's column, and contextGap the
	// room between two of its sections.
	contextPad = 28
	contextGap = 34
	// contextFigure is the size of the count of tokens the view opens with.
	contextFigure = 22
	// contextBar is the height of the bar of the parts of a request, and
	// swatchSize the size of the mark of a part in its row.
	contextBar = 8
	swatchSize = 8
	// partTokensWidth and partShareWidth are the widths of a part's tokens
	// and share.
	partTokensWidth = 72
	partShareWidth  = 48
)

// showsContext reports whether the Context view shows: it was asked for and
// a conversation is open.
func (a *App) showsContext() bool { return a.contextShown && a.conv() != nil }

// ToggleContext shows the Context view of the open conversation, or goes
// back to the conversation. It is what the menu's Context does.
func (a *App) ToggleContext() {
	a.contextShown = !a.showsContext()
	a.ringOpen = false
	if a.contextShown {
		a.settingsShown = false
	}
}

// contextKeys takes the keys of the Context view: Shift+Command+I opens and
// closes it, and Escape closes it.
func (a *App) contextKeys(c *ui.Context) {
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyI) {
		a.ToggleContext()
		return
	}
	if a.showsContext() && c.Shortcut(0, ui.KeyEscape) {
		a.contextShown = false
	}
}

// contextView builds the Context view in the conversation's place: how full
// the window is, what the request holds, what each request used, and the
// compactions so far.
func (a *App) contextView(c *ui.Context, cv *conversation) {
	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(columnWidth).Margin(0, ui.Auto).Padding(gapLoose, contextPad, contextPad, contextPad).
			Gap(contextGap).Children(func() {
			a.contextTop(c, cv)
			a.contextParts(c, cv.state.Context())
			a.usageSection(c, cv)
			a.compactionsSection(c, cv)
		})
	})
}

// contextTop builds the head of the view: the tokens of the window and the
// close button, the facts of the Context, and the actions.
func (a *App) contextTop(c *ui.Context, cv *conversation) {
	ctx := cv.state.Context()
	ui.Column(c).Gap(gapTight).Children(func() {
		ui.Row(c).Gap(gapLoose).AlignItems(ui.Start).Children(func() {
			ui.Text(c, a.windowFigure(ctx)).FontSize(contextFigure).FontFeatures("tnum").SingleLine().Grow(1).MinWidth(0)
			if a.iconButton(c, "close-context", iconClose, "Close").Clicked() {
				a.contextShown = false
			}
		})
		for _, line := range []string{a.compactedLine(ctx), prefixLine(ctx, len(cv.state.Turns()))} {
			if line != "" {
				ui.Text(c, line).FontSize(sizeUI).TextColor(a.look.text2).SingleLine()
			}
		}
		a.contextActions(c, cv)
	})
}

// contextActions builds the actions of the view: Copy as JSON, and Compact
// now while no Run goes.
func (a *App) contextActions(c *ui.Context, cv *conversation) {
	ui.Row(c).Margin(gapTight, 0, 0, -padControl).Gap(gapTight).Children(func() {
		if a.textButton(c, "copy-context", "Copy as JSON", nil, nil).Clicked() {
			c.WriteClipboard(a.contextJSON(cv))
		}
		if cv.state.Run().Running {
			return
		}
		if a.textButton(c, "compact-context", "Compact now", nil, nil).Clicked() {
			a.compact(cv)
		}
	})
}

// windowFigure says how many tokens the last request held, of how many the
// model takes, and the share.
func (a *App) windowFigure(ctx timeline.Context) string {
	window := a.windowTokens()
	if window == 0 {
		return thousands(ctx.TotalTokens) + " tokens"
	}
	share := float64(ctx.TotalTokens) / float64(window)
	return fmt.Sprintf("%s of %s tokens, %s", thousands(ctx.TotalTokens), thousands(window), shareText(share))
}

// compactedLine says how often the Context was compacted, once it was.
func (a *App) compactedLine(ctx timeline.Context) string {
	switch ctx.Compactions {
	case 0:
		return ""
	case 1:
		return "Compacted once"
	default:
		return fmt.Sprintf("Compacted %d times", ctx.Compactions)
	}
}

// contextParts builds the section of what the request holds: the bar of the
// 5 parts, and under it one row per part with its tokens and share.
func (a *App) contextParts(c *ui.Context, ctx timeline.Context) {
	if ctx.TotalTokens == 0 {
		return
	}
	a.card(c, "What the request holds", "", func() {
		a.partsBar(c, ctx, contextBar).Margin(gapTight, 0, gapLoose, 0)
		for i, tokens := range partTokens(ctx) {
			if tokens == 0 {
				continue
			}
			ui.Row(c).Height(cardRow + 2).Gap(gapLoose).Children(func() {
				ui.Box(c).Size(swatchSize, swatchSize).Radius(2).Background(a.partShade(i))
				ui.Text(c, partNames[i]).FontSize(sizeUI).TextColor(a.look.text2).SingleLine().Grow(1).MinWidth(0)
				a.cell(c, thousands(tokens), partTokensWidth, a.look.text2)
				a.cell(c, shareText(float64(tokens)/float64(ctx.TotalTokens)), partShareWidth, a.look.muted)
			})
		}
	})
}

// cell builds one right-aligned number of a fixed width.
func (a *App) cell(c *ui.Context, text string, width float32, color ui.Color) ui.Element {
	return ui.Text(c, text).Width(width).Shrink(0).TextAlign(ui.End).FontSize(sizeUI).FontFeatures("tnum").
		TextColor(color).SingleLine()
}
