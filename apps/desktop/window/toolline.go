package window

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// The sizes of a tool call's line, in points.
const (
	// toolRow is the height of the line, and toolPad the room inside the
	// block that unfolds under it.
	toolRow = 22
	toolPad = 12
	// toolIconSize is the size of the icon a tool's line starts with.
	toolIconSize = 14
	// toolBodyMax is the tallest the unfolded block gets before it scrolls.
	toolBodyMax = 280
)

// toolLine builds one tool call where it happened, as one line of text:
// what was done, what it was done to, and a fact about how it went. A click
// unfolds what came back. The line has no ground, no mark and no button
// that approves anything.
func (a *App) toolLine(v *streamView, it *timeline.Item) {
	cv := v.cv
	// At the verbose level a call shows unfolded, and a click folds it.
	open := func() bool { return cv.open.Has(it.ID) != (a.detail() == detailVerbose) }
	a.fold(folding{key: it.ID, open: open, cv: cv}, func(*ui.Animated) {
		line := ui.ButtonBase().Key("tool-" + it.ID).Group().Style(s.Height(toolRow))
		line.Children(func() { a.toolWords(v, it.ID, it.Tool, open) })
		a.toolMenu(line, cv, it, open)
		line.OnClick(func() {
			cv.toggle(it.ID)
		})
	}, func() { a.toolBody(cv, it) })
}

// toolWords builds a tool call's line, the item id: the icon of the tool, the
// target in the code font, and the fact at the end when there is one. A tool
// with no icon of its own shows a plug and its name. They follow the call as
// it runs and ends, and the name and the target mark the matches of the find
// field. Nothing of the line pulses, since only the live line of the Run does.
func (a *App) toolWords(v *streamView, id string, t *timeline.ToolCall, open func() bool) {
	cv := v.cv
	state := func() timeline.ToolState {
		cv.state()
		return t.State
	}
	verb := func() string {
		cv.state()
		return toolVerb(t)
	}
	strong, soft := a.toolLook(cv, t, open)
	glyph, known := toolIcons[t.ToolID]
	if !known {
		glyph = iconToolOther
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(gapLoose)).Children(func() {
		a.toolMark(glyph, verb, strong)
		if !known {
			ui.Spans(func() []ui.Span { return a.foundSpans(v.spot.Get(), id, "", verb()) }).Style(s.FontSize(sizeUI), strong, s.SingleLine(true), s.NoShrink(true))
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

// detailLevel is how much of each tool call a conversation shows: at the
// brief level its tool call recap alone, at the default one the recap and
// the target, at the verbose one the recap with the call unfolded as a code
// editor shows a file. It is the index of its value in details.
type detailLevel int

// The detail levels.
const (
	detailBrief detailLevel = iota
	detailDefault
	detailVerbose
)

// detail is the detail level the person chose on the Appearance page.
func (a *App) detail() detailLevel {
	if i := slices.Index(details, a.prefs.Get().Detail); i >= 0 {
		return detailLevel(i)
	}
	return detailDefault
}

// toolMark builds the icon a tool's line starts with, in the verb's color. The
// verb is its tip under the pointer and its label for assistive technology.
func (a *App) toolMark(glyph *ui.SVG, verb func() string, strong s.Attr) {
	size := s.Of(s.Width(toolIconSize), s.Height(toolIconSize), s.NoShrink(true), s.AlignSelf(s.Center))
	ui.Icon(glyph).Label(verb).Tooltip(verb).Style(size, strong)
}

// toolLook is the colors of a tool call's line, of its verb and of the rest
// of it, as toolInks gives them for the call's state and whether it is
// unfolded, and the lit colors while the pointer is on the line.
func (a *App) toolLook(cv *conversation, t *timeline.ToolCall, open func() bool) (verb, rest s.Attr) {
	look := func(pick func(ink, soft s.Color) s.Color) s.Attr {
		return s.Of(
			s.TextColor(func() s.Color {
				cv.state()
				return pick(a.toolInks(t, open()))
			}),
			s.When(func() bool {
				cv.state()
				return !failed(t)
			}, s.GroupHover(s.TextColor(pick(a.toolInks(t, true))))),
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
func (a *App) toolInks(t *timeline.ToolCall, lit bool) (ink, soft s.Color) {
	switch {
	case failed(t):
		return a.look.bad, a.look.bad
	case lit:
		return a.look.text, a.look.text2
	default:
		return a.look.text2, a.look.muted
	}
}
