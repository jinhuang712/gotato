package window

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// The sizes of a tool call's line, in points.
const (
	// toolRow is the height of the line.
	toolRow = 22
	// toolIconSize is the size of the icon a tool's line starts with.
	toolIconSize = 14
)

// toolLine builds one tool call where it happened, as one line of text:
// what was done, what it was done to, and a fact about how it went. A click
// unfolds what came back. The line has no ground, no mark and no button
// that approves anything. at is the place of its icon.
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

// toolWords builds a tool call's line, the item id: the icon of the tool, its
// recap when the model gave one, the target in the code font, and the fact at
// the end when there is one. A tool
// with no icon of its own shows a plug and its name. They follow the call as
// it runs and ends, and the name and the target mark the matches of the find
// field. Nothing but the icon moves, and only while the mark at is the one that
// does.
func (a *App) toolWords(v *streamView, id string, t *timeline.ToolCall, open func() bool, at markAt) {
	cv := v.cv
	state := func() timeline.ToolState {
		cv.state()
		return t.State
	}
	verb := func() string {
		cv.state()
		return toolVerb(t)
	}
	strong, soft := toolLook(cv, t, open)
	kind, known := toolKindOf(t.ToolID)
	ui.Row().Style(s.Width(s.Fill), s.Gap(gapLoose)).Children(func() {
		toolMark(v, kind, at, verb, strong)
		if !known {
			ui.Spans(func() []ui.Span { return foundSpans(v.spot.Get(), id, "", verb()) }).Style(s.FontSize(sizeUI), strong, s.SingleLine(true), s.NoShrink(true))
		}
		recap := func() string {
			cv.state()
			return t.Recap()
		}
		ui.Show(func() bool { return recap() != "" }, func() {
			// The target gives way first: the recap says what the call is for.
			ui.Text(recap).Style(s.FontSize(sizeUI), strong, s.SingleLine(true), s.NoShrink(true))
		})
		// A tool with no target draws none: an empty one would still count
		// as an item of the row and double the gap before the fact. At the
		// brief level the tool call recap stands for the target.
		ui.Show(func() bool {
			cv.state()
			return t.Summary != "" && (recap() == "" || a.detail() == detailDefault)
		}, func() { a.toolTarget(v, id, t, soft) })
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

// toolMark builds the icon a tool's line starts with, in the verb's color. The
// verb is its tip under the pointer and its label for assistive technology. While
// the mark at is the one that moves, the motion of the tool stands in for the
// glyph in the same element, so that the tip and the label stay.
func toolMark(v *streamView, kind toolKind, at markAt, verb func() string, strong s.Attr) {
	size := s.Of(s.Width(toolIconSize), s.Height(toolIconSize), s.NoShrink(true), s.AlignSelf(s.Center))
	ui.Icon(func() *ui.SVG {
		if v.moves(at) {
			return iconBlank
		}
		return kind.mark
	}).Label(verb).Tooltip(verb).Style(size, strong).DrawOver(func(p *ui.Painter, r ui.Rect) {
		if ui.Untrack(func() bool { return v.moves(at) }) {
			kind.motion.draw(p, r)
		}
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

// toolInks are the colors of a line's verb and of the rest of it: muted,
// one step stronger under the pointer or unfolded, and red for a call that
// failed.
func toolInks(t *timeline.ToolCall, lit bool) (ink, soft s.Color) {
	switch {
	case failed(t):
		return colors.bad, colors.bad
	case lit:
		return colors.text, colors.text2
	default:
		return colors.text2, colors.muted
	}
}
