package window

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/jinhuang712/gotato/gotato"

	"github.com/jinhuang712/gotato/apps/desktop/timeline"
)

// The sizes of the conversation's stream, in points.
const (
	// streamPad is the room over the first item and under the last,
	// streamGap the room between two items, and streamGapTight the room
	// between two lines of work that follow each other.
	streamPad      = 20
	streamGap      = 16
	streamGapTight = 2
	// bubblePadY and bubblePadX are the room inside the person's message.
	bubblePadY = 8
	bubblePadX = 14
	// lineHeight is the line height of the conversation's text, as a
	// multiple of its size.
	lineHeight = 1.55
)

// stream builds the conversation: its items from the top down, in the
// reading column, drawn only where they are in view, and under them a line
// that says a Run is going. It follows its end while a reply streams, until
// the person scrolls up.
func (a *App) stream(c *ui.Context, cv *conversation) {
	items, run := cv.state.Items(), cv.state.Run()
	rows := len(items)
	if run.Running {
		rows++
	}
	cv.list.Key = func(i int) any {
		if i == len(items) {
			return "working"
		}
		return items[i].ID
	}
	cv.list.FollowEnd = true
	cv.md.Theme = a.markdownTheme()
	ui.List(c, &cv.list, rows, func(i int) {
		ui.Row(c).Justify(ui.Center).Padding(gapOver(items, i), dockPad, 0, dockPad).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).MaxWidth(columnWidth).Children(func() {
				if i == len(items) {
					a.working(c, run)
					return
				}
				a.item(c, cv, items[i])
			})
		})
	}).Grow(1).MinHeight(0).Padding(streamPad, 0)
	if !cv.list.AtEnd() {
		a.jumpToEnd(c, cv)
	}
}

// gapOver is the room over the row at i: none over the first, little
// between two lines of work, and more around what the person and the model
// said.
func gapOver(items []*timeline.Item, i int) float32 {
	switch {
	case i == 0:
		return 0
	case quiet(items[i-1]) && (i == len(items) || quiet(items[i])):
		return streamGapTight
	default:
		return streamGap
	}
}

// quiet reports whether an item is a line of work: a tool call or the
// model's reasoning.
func quiet(it *timeline.Item) bool {
	return it.Kind == timeline.ItemTool || it.Kind == timeline.ItemThinking
}

// working builds the line under the conversation while a Run goes: a
// spinner, a word, and how long the Run has taken.
func (a *App) working(c *ui.Context, run timeline.Run) {
	c.After(time.Second)
	word := "Working"
	if run.Activity == timeline.ActivityCompacting {
		word = "Compacting"
	}
	ui.Row(c).Height(toolRow).Gap(gapLoose).Children(func() {
		ui.Spinner(c).Size(workingMark, workingMark)
		ui.Text(c, word).FontSize(sizeUI).TextColor(a.look.muted).SingleLine()
		if !run.StartedAt.IsZero() {
			ui.Text(c, seconds(a.cfg.Now().Sub(run.StartedAt))).FontSize(sizeCaption).TextColor(a.look.muted).
				SingleLine().FontFeatures("tnum")
		}
	})
}

// workingMark is the size of the spinner of the line that says a Run goes.
const workingMark = 12

// jumpToEnd builds the pill that shows once the person scrolled up: the
// view stopped following the reply, and one click goes back to its end.
func (a *App) jumpToEnd(c *ui.Context, cv *conversation) {
	ui.Row(c).Shrink(0).Justify(ui.Center).Height(0).Children(func() {
		pill := ui.ButtonBase(c.Key("jump")).Height(controlHeight).PaddingX(padControl+3).Radius(controlHeight/2).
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
		ui.Text(c, it.Text).Selectable().FontSize(sizeBody).LineHeight(lineHeight).
			Padding(bubblePadY, bubblePadX).Radius(radiusBubble).Background(a.look.fill).MaxWidth(bubbleWidth)
	})
}

// thinking builds the model's reasoning as one line that unfolds:
// "Thinking" while it arrives, and how long it took once the reply follows.
func (a *App) thinking(c *ui.Context, cv *conversation, it *timeline.Item) {
	open := cv.open[it.ID]
	ui.Column(c).Gap(gapTight).Children(func() {
		line := ui.ButtonBase(c.Key("fold-" + it.ID)).AlignSelf(ui.Start).Height(toolRow).FontSize(sizeUI).TextColor(a.look.text2)
		if open || line.Hovered() {
			line.TextColor(a.look.text)
		}
		line.Children(func() { ui.Text(c, thoughtLabel(it)).SingleLine() })
		if line.Clicked() {
			cv.open[it.ID] = !open
			cv.list.HoldPlace()
		}
		if open {
			ui.Text(c, it.Text).Selectable().FontSize(sizeUI).LineHeight(lineHeight).TextColor(a.look.text2).
				Padding(gapLoose, toolPad).Radius(radiusControl).Background(a.look.fill)
		}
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
// arrives. A reply cut off by an Interrupt is muted and says so.
func (a *App) reply(c *ui.Context, cv *conversation, it *timeline.Item) {
	ui.Column(c).Gap(gapLoose).Children(func() {
		if it.Streaming {
			markdown.Stream(c, it.Text, &cv.md)
		} else {
			md := markdown.View(c, it.Text, &cv.md)
			if it.CutOff {
				md.Opacity(alphaMuted)
			}
		}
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
	t.FontSize, t.LineHeight = sizeBody, lineHeight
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
