package window

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// The sizes of a tool call's line, in points.
const (
	// toolRow is the height of the line.
	toolRow = 22
	// toolIconSize is the size of the mark beside a line, and of a small icon.
	toolIconSize = 14
	// A long target gives up space before the recap.
	targetYields = 8
)

// toolLine builds one tool call where it happened, as one line of text:
// what was done, what it was done to, and a fact about how it went. A click
// unfolds what came back. The line has no ground, no icon and no button
// that approves anything. at is the place of its mark.
func (a *App) toolLine(v *streamView, it *timeline.Item, at markAt) {
	cv := v.cv
	// At the verbose level a call shows unfolded, and a click folds it.
	open := func() bool { return cv.open.Has(it.ID) != (a.detail() == detailVerbose) }
	cv.fold(it.ID, open, func(*ui.Animated) {
		line := ui.ButtonBase().Key("tool-" + it.ID).Group().Style(s.Height(toolRow))
		line.Children(func() { a.toolWords(v, it.ID, it.Tool, open, at) })
		a.toolMenu(line, cv, it, open)
		line.OnClick(func() {
			cv.toggle(it.ID)
		})
	}, func() { a.toolBody(cv, it) })
}

// toolWords builds a tool call's line, the item id, as toolTextOf has it: the
// recap the model gave, or the word for the tool, the target in the code font,
// and the fact at the end of the column when there is one. They follow the call as
// it runs and ends, and mark the matches of the find field. While the mark at is
// the one that moves, it hangs beside the line, which stays as it is.
func (a *App) toolWords(v *streamView, id string, t *timeline.ToolCall, open func() bool, at markAt) {
	cv := v.cv
	state := func() timeline.ToolState {
		cv.state()
		return t.State
	}
	recap := toolRecap(t)
	text := func() toolText { return toolTextOf(t, recap, a.detail()) }
	strong, soft := toolLook(cv, t, open)
	kind, known := toolKindOf(t.ToolID)
	ui.Row().Style(s.Width(s.Fill), s.Height(toolRow), s.Gap(gapLoose)).Children(func() {
		besideLine(v, at, kind.motion)
		// The words take the space left by the result or timer, which so ends
		// at one edge on every line.
		words := ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(gapLoose))
		line := toolLineText{row: words, view: v, id: id, call: t, known: known}
		words.Children(func() {
			line.purpose(ui.Untrack(text), strong)
			ui.Show(func() bool { return text().target != "" }, func() { a.toolTarget(line, ui.Untrack(text), soft) })
		})
		meta := s.Of(s.FontSize(sizeCaption), soft, s.SingleLine(true), s.NoShrink(true), s.FontFeatures("tnum"))
		ui.Show(func() bool { return state() == timeline.ToolRunning && !t.Started.IsZero() }, func() {
			ui.Text(a.now.ticking(func() time.Time { return t.Started })).Style(meta)
		}, func() {
			fact := func() string {
				cv.state()
				return toolMeta(t)
			}
			ui.Text(fact).Hidden(func() bool { return fact() == "" }).Style(meta)
		})
	})
}

// toolLineText is the part of a tool line that shares space and Find matches.
type toolLineText struct {
	row   ui.Element
	view  *streamView
	id    string
	call  *timeline.ToolCall
	known bool
}

// spans marks the matches in one part after the words before it.
func (l toolLineText) spans(before, part string) ui.Element {
	return ui.Spans(func() []ui.Span { return foundSpans(l.view.spot.Get(), l.id, before, part) })
}

// space keeps a short part whole. When both parts are long, each keeps
// enough room to recognize it and, for a path, to click it.
func (l toolLineText) space(text string, font s.Attr, shrink float32) s.Attr {
	const share = 40 // percent of the space left by the result
	width := ui.ShapeText(text, font, 0).Width
	size := l.row.Size()
	return s.Dynamic(func() s.Attr {
		available := size.Get().Width
		if available == 0 {
			// A new line can use the existing reading column until its own
			// first layout. Keep the same insets as streamRow.
			column := min(columnWidth, l.view.list.Size().Get().Width-2*dockPad)
			available = column - gapLoose - textWidth(toolMeta(l.call), sizeCaption)
		}
		if available <= 0 {
			// When the conversation itself is new, let both parts shrink.
			first := min(share, percent*width/columnWidth)
			return s.Of(s.Shrink(shrink), s.MinWidth(s.Percent(first)))
		}
		if width <= available*share/percent {
			return s.NoShrink(true)
		}
		return s.Of(s.Shrink(shrink), s.MinWidth(s.Percent(share)))
	})
}

// toolTipIfCut shows the full text only when some of it is missing.
func toolTipIfCut(el ui.Element, text string) {
	cut := el.Truncated()
	el.Tooltip(func() string {
		if cut.Get() {
			return text
		}
		return ""
	})
}

// wordWidth is the width that the short words share when they stand with no recap,
// so that the targets beside them start at one edge.
func wordWidth() float32 { return textWidth(toolKinds[contract.ToolWebSearch].word, sizeUI) }

// action draws the word for the tool. With no recap a short one takes the shared
// width, and a longer name what it needs.
func (l toolLineText) action(text toolText, verb func() string, look s.Attr) {
	word := l.spans("", text.word).Label(verb).Style(look)
	switch shared := wordWidth(); {
	case text.recap == "" && textWidth(text.word, sizeUI) <= shared:
		word.Style(s.NoShrink(true), s.MinWidth(shared))
	case l.known:
		word.Style(l.space(text.word, s.FontSize(sizeUI), 1))
	default:
		if text.recap != "" {
			word.Style(l.space(text.word, s.FontSize(sizeUI), targetYields))
		}
		toolTipIfCut(word.TruncateMiddle(), text.word)
	}
}

// purpose draws the word and recap. Both stay the same at every detail
// level. Keep their full text available when a narrow line cuts them.
func (l toolLineText) purpose(text toolText, ink s.Attr) {
	lead := s.Of(s.FontSize(sizeUI), ink, s.SingleLine(true))
	verb := func() string {
		l.view.cv.state()
		return toolVerb(l.call)
	}
	if text.word != "" {
		l.action(text, verb, lead)
	}
	if text.recap == "" {
		return
	}
	line := l.spans(text.beforeRecap(), text.recap).Style(lead)
	line.Style(l.space(text.recap, s.FontSize(sizeUI), 1))
	if !l.known {
		toolTipIfCut(line, text.recap)
		return
	}
	label := func() string { return verb() + " " + text.recap }
	cut := line.Truncated()
	line.Label(label).Tooltip(func() string {
		if cut.Get() {
			return label()
		}
		return verb()
	})
}

// toolLook is the colors of a tool call's line, of its verb and of the rest
// of it, as toolInks gives them for the call's state and whether it is
// unfolded, and the lit colors while the pointer is on the line.
func toolLook(cv *conversation, t *timeline.ToolCall, open func() bool) (verb, rest s.Attr) {
	look := func(pick func(ink, soft s.Color) s.Color) s.Attr {
		return s.Of(
			s.TextColor(func() s.Color {
				cv.state()
				return pick(toolInks(t, open()))
			}),
			s.When(func() bool {
				cv.state()
				return !failed(t)
			}, s.GroupHover(s.TextColor(pick(toolInks(t, true))))),
		)
	}
	return look(func(ink, _ s.Color) s.Color { return ink }), look(func(_, soft s.Color) s.Color { return soft })
}

// failed reports whether a tool call failed or was blocked, which its line
// shows in red.
func failed(t *timeline.ToolCall) bool {
	return t.State == timeline.ToolFailed || t.State == timeline.ToolBlocked
}

// toolInks keeps the action stronger than the target and result. They
// brighten together under the pointer or unfolded. A failure stays red.
func toolInks(t *timeline.ToolCall, lit bool) (ink, soft s.Color) {
	switch {
	case failed(t):
		return colors.bad, colors.bad
	case lit:
		return colors.text, colors.text.Alpha(alphaSecondDark)
	default:
		// Keep small paths legible on white as well as in the dark.
		return colors.text.Alpha(alphaSecondDark), colors.text.Alpha(alphaMutedDark)
	}
}
