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
	// toolIconSize is the size of the mark beside a line, and of a small icon.
	toolIconSize = 14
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
// and the fact at the end when there is one. They follow the call as it runs and
// ends, and mark the matches of the find field. While the mark at is the one that
// moves, it hangs beside the line, which stays as it is.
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
		// The target gives way first: what leads the line says what the call is for.
		lead := s.Of(s.FontSize(sizeUI), strong, s.SingleLine(true), s.NoShrink(true))
		verb := func() string {
			cv.state()
			return toolVerb(t)
		}
		ui.Show(func() bool { return text().word != "" }, func() {
			ui.Spans(func() []ui.Span { return foundSpans(v.spot.Get(), id, "", text().word) }).Label(verb).Style(lead)
		})
		ui.Show(func() bool { return recap != "" }, func() {
			line := ui.Spans(func() []ui.Span { return foundSpans(v.spot.Get(), id, text().beforeRecap(), recap) }).Style(lead)
			if known {
				// The line leaves out what the tool did.
				line.Label(func() string { return verb() + " " + recap }).Tooltip(verb)
			}
		})
		// A tool with no target draws none: an empty one would still count
		// as an item of the row and double the gap before the fact.
		ui.Show(func() bool { return text().target != "" }, func() { a.toolTarget(v, id, t, text, soft) })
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
