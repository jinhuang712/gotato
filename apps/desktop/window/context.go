package window

import (
	"fmt"

	s "github.com/egoist/mygo/style"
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
// a conversation is open. A binding that calls it follows both.
func (a *App) showsContext() bool { return a.contextShown.Get() && a.conv() != nil }

// ToggleContext shows the Context view of the open conversation, or goes
// back to the conversation. It is what the menu's Context does.
func (a *App) ToggleContext() {
	showing := a.contextShown.Peek() && a.convs[a.selected.Peek()] != nil
	shown := !showing
	a.contextShown.Set(shown)
	a.ringOpen.Set(false)
	if shown {
		a.settingsShown.Set(false)
	}
}

// contextKeys takes the keys of the Context view: Shift+Command+I opens and
// closes it, and Escape closes it while it shows.
func (a *App) contextKeys() {
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyI, a.ToggleContext)
	ui.Show(a.showsContext, func() {
		ui.Shortcut(0, ui.KeyEscape, func() { a.contextShown.Set(false) })
	})
}

// contextOf is the Context of the conversation's last request. What reads
// it runs again only when the Context changes, not on every Event.
func contextOf(cv *conversation) *ui.Memo[timeline.Context] {
	return ui.NewMemo(func() timeline.Context { return cv.state().Context() })
}

// contextView builds the Context view in the conversation's place: how full
// the window is, what the request holds, what each request used, and the
// compactions so far.
func (a *App) contextView(cv *conversation) {
	if cv == nil {
		return
	}
	ctx, turns := contextOf(cv), turnsOf(cv)
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(columnWidth), s.Margin(0, s.AutoMargin), s.Padding(gapLoose, contextPad, contextPad, contextPad), s.Gap(contextGap)).Children(func() {
			a.contextTop(cv, ctx, turns)
			a.contextParts(ctx)
			a.usageSection(turns)
			a.compactionsSection(cv)
		})
	})
}

// contextTop builds the head of the view: the tokens of the window and the
// close button, the facts of the Context, and the actions.
func (a *App) contextTop(cv *conversation, ctx ui.Reader[timeline.Context], turns ui.Reader[[]timeline.TurnUsage]) {
	ui.Column().Style(s.Gap(gapTight)).Children(func() {
		ui.Row().Style(s.Gap(gapLoose), s.Align(s.Start)).Children(func() {
			ui.Text(func() string { return a.windowFigure(ctx.Get()) }).Style(s.FontSize(contextFigure), s.FontFeatures("tnum"), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
			a.iconButton("close-context", iconClose, "Close").OnClick(func() {
				a.contextShown.Set(false)
			})
		})
		a.factLine(func() string { return a.compactedLine(ctx.Get()) })
		a.factLine(func() string { return reuseLine(turns.Get()) })
		a.contextActions(cv)
	})
}

// factLine builds one line of the facts of the Context, which shows while
// text says something.
func (a *App) factLine(text func() string) {
	line := ui.NewMemo(text)
	ui.Show(func() bool { return line.Get() != "" }, func() {
		ui.Text(line).Style(s.FontSize(sizeUI), s.TextColor(a.look.text2), s.SingleLine(true))
	})
}

// contextActions builds the actions of the view: Copy as JSON, and Compact
// now while no Run goes.
func (a *App) contextActions(cv *conversation) {
	c := ui.Current()
	ui.Row().Style(s.Margin(gapTight, 0, 0, -padControl), s.Gap(gapTight)).Children(func() {
		a.textButton("copy-context", "Copy as JSON", nil, nil).OnClick(func() {
			c.WriteClipboard(a.contextJSON(cv))
		})
		ui.Show(func() bool { return !cv.state().Run().Running }, func() {
			a.textButton("compact-context", "Compact now", nil, nil).OnClick(func() {
				a.compact(cv)
			})
		})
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

// contextParts builds the section of what the request holds, once the
// request holds anything: the bar of the 5 parts, and under it one row per
// part with its tokens and share. It is made anew as the Context changes.
func (a *App) contextParts(ctx ui.Reader[timeline.Context]) {
	ui.Show(func() bool { return ctx.Get().TotalTokens > 0 }, func() {
		a.card("What the request holds", "", func() {
			ui.DynamicOn(ctx.Get, func(c timeline.Context) {
				a.partsBar(c, contextBar).Style(s.Margin(gapTight, 0, gapLoose, 0))
				for i, tokens := range partTokens(c) {
					if tokens > 0 {
						a.partRow(i, tokens, c.TotalTokens)
					}
				}
			})
		})
	})
}

// partRow builds the row of part i of a request: its mark, its name, its
// tokens and its share of total.
func (a *App) partRow(i, tokens, total int) {
	ui.Row().Style(s.Height(cardRow+2), s.Gap(gapLoose)).Children(func() {
		ui.Box().Style(s.Width(swatchSize), s.Height(swatchSize), s.Radius(2), s.Background(a.partShade(i)))
		ui.Text(partNames[i]).Style(s.FontSize(sizeUI), s.TextColor(a.look.text2), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		a.cell(thousands(tokens), partTokensWidth, a.look.text2)
		a.cell(shareText(float64(tokens)/float64(total)), partShareWidth, a.look.muted)
	})
}

// cell builds one right-aligned number of a fixed width.
func (a *App) cell(text string, width float32, color s.Color) ui.Element {
	return ui.Text(text).Style(s.Width(width), s.NoShrink(true), s.TextAlign(s.End), s.FontSize(sizeUI), s.FontFeatures("tnum"), s.TextColor(color), s.SingleLine(true))
}
