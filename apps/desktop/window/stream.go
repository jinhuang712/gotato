package window

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/jinhuang712/gotato/gotato"

	"github.com/jinhuang712/gotato/apps/desktop/timeline"
)

// The sizes of the conversation's stream, in points.
const (
	// streamPad is the room over the first row and under the last, and
	// streamGap the room between two rows.
	streamPad = 20
	streamGap = 18
	// bubblePadY and bubblePadX are the room inside the person's message.
	bubblePadY = 8
	bubblePadX = 14
	// lineHeight is the line height of the conversation's text, as a
	// multiple of its size.
	lineHeight = 1.66
)

// stream builds the conversation from the top down, in the reading column,
// drawn only where it is in view: what the person and the model said, and
// between them the work, which folds to one line once it is over. It follows
// its end while a reply streams, until the person scrolls up.
func (a *App) stream(c *ui.Context, cv *conversation) {
	rows := streamRows(cv.state.Items(), cv.state.Run())
	cv.list.Key = func(i int) any { return rows[i].key() }
	cv.list.FollowEnd = true
	cv.list.FollowAnimation = &ui.Smooth
	cv.md.Theme = a.markdownTheme()
	cv.md.WrapCode = a.prefs.WrapCode
	cv.md.Reveal = &shownAsItComes
	cv.md.ShareSelection = true
	var hits []findHit
	if a.find.open {
		hits = findHits(rows, a.find.query)
	}
	mark := a.findRow(cv, hits)
	list := ui.List(c, &cv.list, len(rows), func(i int) {
		over := float32(streamGap)
		if i == 0 {
			over = 0
		}
		ui.Row(c).Justify(ui.Center).Padding(over, dockPad, 0, dockPad).Children(func() {
			col := ui.Column(c).Grow(1).MinWidth(0).MaxWidth(columnWidth)
			if i == mark {
				a.findMark(col)
			}
			col.Children(func() {
				if rows[i].item != nil {
					a.item(c, cv, rows[i].item)
					return
				}
				a.work(c, cv, rows[i])
			})
		})
	}).Grow(1).MinHeight(0).Padding(streamPad, 0)
	fadeEdges(list)
	a.jumpToEnd(c, cv)
	a.findBar(c, len(hits))
}

// shownAsItComes shows a reply's text the moment it arrives, with no pace
// and no fade that would lag behind the stream.
var shownAsItComes = markdown.Reveal{Unit: markdown.AtOnce, Fade: -1}

// edgeFade is how far, in points, the text fades as it scrolls under the
// header and behind the dock.
const edgeFade = 16

// fadeEdges fades a list's text out over edgeFade at its top and bottom
// edges, so that nothing is cut by a hard line.
func fadeEdges(list ui.Element) {
	h := list.Bounds().H
	if h <= 2*edgeFade {
		return
	}
	solid := ui.RGB(0, 0, 0)
	at := float32(edgeFade) / h
	list.MaskLinearGradient(ui.LinearGradient{Angle: straightDown, Stops: []ui.GradientStop{
		{Color: ui.Transparent}, {Color: solid, At: at}, {Color: solid, At: 1 - at}, {Color: ui.Transparent, At: 1},
	}})
}

// straightDown is the angle of a gradient from top to bottom, in degrees.
const straightDown = 180

// jumpToEnd builds the pill that shows once the person scrolled up: the
// view stopped following the reply, and one click goes back to its end.
func (a *App) jumpToEnd(c *ui.Context, cv *conversation) {
	ui.Row(c.Key("jump-row")).Shrink(0).Justify(ui.Center).Height(0).Children(func() {
		// [IMPORTANT] a list not yet laid out is not at its end either; the
		// pill would flash as a conversation opens.
		if first, last := cv.list.Visible(); last < first || cv.list.AtEnd() {
			return
		}
		pill := ui.ButtonBase(c.Key("jump")).Transition(pillMotion).Height(controlHeight).PaddingX(padControl+3).Radius(controlHeight/2).
			Margin(-(controlHeight + gapLoose), 0, 0, 0).FontSize(sizeCaption).TextColor(a.look.text2).Gap(gapTight)
		a.floating(pill, controlHeight/2)
		pill.Children(func() {
			ui.Icon(c, iconDown).Size(iconSize-3, iconSize-3)
			ui.Text(c, "Jump to latest").SingleLine()
		})
		if pill.Clicked() {
			cv.list.ScrollToEnd()
		}
	})
}

// pillMotion is how the "Jump to latest" pill comes and goes: it fades,
// rising a little as it comes.
var pillMotion = ui.ElementTransition{
	Duration: foldTime,
	Enter:    &ui.Motion{Y: pillRise},
	Exit:     &ui.Motion{Y: pillRise},
}

// pillRise is how far the pill rises as it comes, in points.
const pillRise = 6

// item builds one item of the conversation by its kind.
func (a *App) item(c *ui.Context, cv *conversation, it *timeline.Item) {
	switch it.Kind {
	case timeline.ItemUser:
		a.userBubble(c, it)
	case timeline.ItemThinking:
		a.thinking(c, cv, it)
	case timeline.ItemReply:
		a.reply(c, cv, it)
	case timeline.ItemTool:
		a.toolLine(c, cv, it)
	case timeline.ItemNotice:
		a.notice(c, it.Text)
	case timeline.ItemCompaction:
		a.rule(c, compactionText(it.Compaction))
	case timeline.ItemRunEnd:
		a.runEnd(c, it)
	}
}

// userBubble builds the person's message: right-aligned, filled, and no
// wider than bubbleWidth.
func (a *App) userBubble(c *ui.Context, it *timeline.Item) {
	ui.Row(c).Children(func() {
		ui.Spacer(c)
		bubble := ui.Text(c, it.Text).Selectable().FontSize(a.bodySize()).LineHeight(lineHeight).
			Padding(bubblePadY, bubblePadX).Radius(radiusBubble).Background(a.look.fill2).MaxWidth(bubbleWidth)
		a.userMenu(c, bubble, it)
	})
}

// thinking builds the model's reasoning as one line that unfolds:
// "Thinking" while it arrives, and how long it took once the reply follows.
func (a *App) thinking(c *ui.Context, cv *conversation, it *timeline.Item) {
	open := cv.open[it.ID]
	a.fold(c, folding{key: it.ID, open: open, cv: cv}, func(float32) {
		line := ui.ButtonBase(c.Key("fold-" + it.ID)).AlignSelf(ui.Start).Height(toolRow).FontSize(sizeUI).TextColor(a.look.text2)
		if open || line.Hovered() {
			line.TextColor(a.look.text)
		}
		line.Children(func() { ui.Text(c, thoughtLabel(it)).SingleLine() })
		if line.Clicked() {
			cv.toggle(it.ID)
		}
	}, func() {
		ui.Text(c, it.Text).Selectable().FontSize(sizeUI).LineHeight(lineHeight).TextColor(a.look.text2).
			Padding(gapLoose, toolPad).Radius(radiusControl).Background(a.look.fill)
	})
}

// thoughtLabel is the line of the model's reasoning.
func thoughtLabel(it *timeline.Item) string {
	if it.Streaming {
		return "Thinking"
	}
	if took := seconds(it.Elapsed); took != "" {
		return "Thought for " + took
	}
	return "Thought"
}

// reply builds the model's reply as Markdown, which streams while the reply
// arrives. A reply cut off by an Interrupt is muted and says so. Its text
// is selected as one, and its menu copies and quotes it. Its tables fit the
// column, their cells wrapped: the Markdown is keyed by the widest a column
// may grow, since the toolkit lays a table out again only as a new view.
func (a *App) reply(c *ui.Context, cv *conversation, it *timeline.Item) {
	col := ui.Column(c).Gap(gapLoose).Selectable()
	a.replyMenu(c, col, it)
	shared := cv.md.Theme
	fitted := *shared
	widest := a.fitTables(c, col, it.Text, &fitted)
	cv.md.Theme = &fitted
	defer func() { cv.md.Theme = shared }()
	col.Children(func() {
		ui.Column(c).Key(widest).Children(func() {
			if it.Streaming {
				markdown.Stream(c, it.Text, &cv.md)
				return
			}
			if md := markdown.View(c, it.Text, &cv.md); it.CutOff {
				md.Opacity(alphaMuted)
			}
		})
		if it.CutOff {
			a.rule(c, "Interrupted")
		}
	})
}

// notice builds a centered pill: something the conversation was told that
// nobody typed.
func (a *App) notice(c *ui.Context, text string) {
	ui.Row(c).Justify(ui.Center).Children(func() {
		ui.Text(c, text).FontSize(sizeCaption).TextColor(a.look.text2).SingleLine().
			Padding(gapTight-2, bubblePadX).Radius(radiusBlock).Background(a.look.fill)
	})
}

// rule builds a line across the column with a caption in its middle.
func (a *App) rule(c *ui.Context, text string) {
	ui.Row(c).Gap(gapLoose + gapTight).Children(func() {
		ui.Box(c).Height(1).Grow(1).Background(a.look.line)
		a.label(c, text)
		ui.Box(c).Height(1).Grow(1).Background(a.look.line)
	})
}

// runEnd builds what is said when a Run did not complete: a quiet line for
// a Run the person stopped, and a red block for one that failed.
func (a *App) runEnd(c *ui.Context, it *timeline.Item) {
	if it.Status == gotato.RunStatusCanceled {
		a.rule(c, "Stopped")
		return
	}
	text := "Failed"
	if it.Status == gotato.RunStatusDeadlineExceeded {
		text = "Ran out of time"
	}
	if it.Cause != "" {
		text += ": " + string(it.Cause)
	}
	ui.Text(c, text).Selectable().FontSize(sizeUI).TextColor(a.look.bad).
		Padding(gapLoose, bubblePadX).Radius(radiusControl).Background(a.look.badSoft)
}

// compactionText says what a compaction did to the Context.
func compactionText(k *gotato.Compaction) string {
	if k == nil {
		return "Context compacted"
	}
	return fmt.Sprintf("Context compacted, %s to %s tokens", thousands(k.TokensBefore), thousands(k.TokensAfter))
}

// noBorder is a border that draws nothing. It is not the zero color, which
// the Markdown theme reads as "use the default border".
var noBorder = ui.RGBA(1, 1, 1, 0)

// markdownTheme is the look of a reply's Markdown.
func (a *App) markdownTheme() *markdown.Theme {
	t := markdown.DefaultTheme(a.look.theme())
	t.FontSize, t.LineHeight = a.bodySize(), lineHeight
	t.Text, t.Muted, t.Link, t.Strong = a.look.text, a.look.muted, a.look.text, a.look.text
	t.CodeFont, t.Code, t.CodeBackground = "monospace", a.look.text, a.look.fill
	t.CodeBlockBackground, t.CodeBlockBorder, t.CodeBlockRadius = a.look.fill, noBorder, radiusControl
	t.Rule, t.QuoteBar, t.QuoteText = a.look.line, a.look.line2, a.look.text2
	t.TableBorder, t.TableHeader = a.look.line, a.look.fill
	t.CodeColors = a.codeColors()
	return t
}

// codeColors colors code in one ink: a keyword is heavier, a string and a
// number lighter, a comment lightest. No hue tells one kind from another.
func (a *App) codeColors() *editor.Theme {
	t := editor.DefaultTheme(a.look.theme())
	for kind := range t.Tokens {
		t.Tokens[kind] = editor.TokenStyle{Color: a.look.text}
	}
	t.Tokens[editor.TokenKeyword] = editor.TokenStyle{Color: a.look.text, Bold: true}
	for _, kind := range []editor.TokenKind{editor.TokenString, editor.TokenNumber, editor.TokenConstant, editor.TokenEscape, editor.TokenRegexp} {
		t.Tokens[kind] = editor.TokenStyle{Color: a.look.text2}
	}
	for _, kind := range []editor.TokenKind{editor.TokenComment, editor.TokenPunctuation, editor.TokenMeta} {
		t.Tokens[kind] = editor.TokenStyle{Color: a.look.muted}
	}
	t.Tokens[editor.TokenInserted] = editor.TokenStyle{Color: a.look.ok}
	t.Tokens[editor.TokenDeleted] = editor.TokenStyle{Color: a.look.bad}
	return t
}
