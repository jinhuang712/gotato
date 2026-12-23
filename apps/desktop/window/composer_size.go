package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	// A long draft opens past eight rows. Leave it open until four to
	// avoid moving the conversation back and forth as a word wraps.
	composerLines = 8
	collapseLines = 4
	composerShare = 0.6
	// composerLine is the height of a line to its text: it holds the box of a
	// file's mark.
	composerLine = 1.45
	composerRow  = sizeBody * composerLine
)

// draftToggle follows the rows in the editor until the person chooses
// the size for this message with the arrows in its top corner.
func (c *composerView) draftToggle() ui.Reader[bool] {
	expanded := ui.NewSignal(false)
	manual, hadText := false, false
	ui.Watch(c.a.draft.field.TrackLines().Get, func(text, _ ui.TextLines) {
		// [CONTRACT] replacing a selection can empty the draft until the input method commits.
		if c.a.draft.field.Composing() {
			return
		}
		filled := c.a.draft.Peek() != ""
		if hadText && !filled {
			manual = false
		}
		hadText = filled
		if manual {
			return
		}
		rows := draftRows(text)
		if rows > composerLines || rows <= collapseLines {
			expanded.Set(rows > composerLines)
		}
	})
	toggle := func() {
		manual = true
		expanded.Set(!expanded.Peek())
		c.a.draft.focus()
	}
	ui.Show(expanded, func() {
		c.a.iconButtonOf("collapse-composer", iconCollapse, "Collapse composer", composerRow, iconSize).OnClick(toggle)
	}, func() {
		c.a.iconButtonOf("expand-composer", iconExpand, "Expand composer", composerRow, iconSize).OnClick(toggle)
	})
	return expanded
}

// draftRows counts wrapped rows, stopping once a paragraph takes the
// draft past the limit. Fallback fonts can make equally long rows taller.
func draftRows(text ui.TextLines) int {
	n := text.Count()
	var scratch [composerLines]int
	for i := 0; i < text.Count() && n <= composerLines; i++ {
		n += len(text.AppendRows(scratch[:0], i)) - 1
	}
	return n
}

// sizeDraft leaves room for the greeting, queued messages, attachments and
// controls. Subtract the field from both measured boxes so its own growth
// never changes the room available to it.
func (c *composerView) sizeDraft(dock, card ui.Reader[ui.Size], expanded ui.Reader[bool]) {
	window, field := ui.Current().Size(), c.a.draft.field.Size()
	greeting := ui.NewMemo(c.a.startHeight)
	lines := c.a.draft.field.TrackLines()
	open := ui.AnimateTo(func() float32 {
		if expanded.Get() {
			return 1
		}
		return 0
	}, foldMotion)
	c.a.draft.followCaret(field, lines)
	c.a.draft.field.Style(s.Dynamic(func() s.Attr {
		pane := window.Get().Height - headerHeight
		other := dock.Get().Height - field.Get().Height
		available := max(composerRow, pane-greeting.Get()-other)
		at := open.Get()
		if at == 0 {
			return s.MaxHeight(available)
		}
		controls := card.Get().Height - field.Get().Height
		target := max((composerLines+1)*composerRow, pane*composerShare-controls)
		if at < 1 {
			compact := min(lines.Get().Height(), composerLines*composerRow)
			target = mix(compact, target, at)
		}
		return s.Of(s.MaxHeight(available), s.MinHeight(min(available, target)))
	}))
}
