package window

import (
	"time"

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
func (a *App) draftToggle() ui.Reader[bool] {
	expanded := ui.NewSignal(false)
	manual, hadText := false, false
	ui.Watch(a.composer.TrackLines().Get, func(text, _ ui.TextLines) {
		// [CONTRACT] replacing a selection can empty the draft until the input method commits.
		if a.composer.Composing() {
			return
		}
		filled := a.draft.Peek() != ""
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
		a.focusComposer()
	}
	ui.Show(expanded, func() {
		a.iconButtonOf("collapse-composer", iconCollapse, "Collapse composer", composerRow, iconSize).OnClick(toggle)
	}, func() {
		a.iconButtonOf("expand-composer", iconExpand, "Expand composer", composerRow, iconSize).OnClick(toggle)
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
func (a *App) sizeDraft(dock, card ui.Reader[ui.Size], expanded ui.Reader[bool]) {
	window, field := ui.Current().Size(), a.composer.Size()
	greeting := ui.NewMemo(a.startHeight)
	lines := a.composer.TrackLines()
	open := ui.AnimateTo(func() float32 {
		if expanded.Get() {
			return 1
		}
		return 0
	}, foldMotion)
	a.followDraftCaret(field, lines)
	a.composer.Style(s.Dynamic(func() s.Attr {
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

// [WORKAROUND] MyGo reveals the caret on edits but not when the viewport shrinks.
// Setting the selection splits a typing step, so wait out MyGo's one-second
// undo group. Any further typing has already brought the caret into view.
func (a *App) followDraftCaret(field ui.Reader[ui.Size], lines ui.Reader[ui.TextLines]) {
	clock := ui.Current()
	var typingUntil time.Time
	a.composer.OnChange(func() { typingUntil = clock.Now().Add(time.Second) })
	a.composer.OnFocus(func(bool) { typingUntil = time.Time{} })
	reveal := func() {
		if !a.composer.Focused() || a.composer.Composing() || clock.Now().Before(typingUntil) {
			return
		}
		if start, end := a.composer.TextSelection(); start == end {
			a.composer.SetTextSelection(start, end)
		}
	}
	ui.Watch(field.Get, func(now, before ui.Size) {
		if now.Height >= before.Height || now.Height >= lines.Peek().Height() {
			return
		}
		if wait := typingUntil.Sub(clock.Now()); wait > 0 {
			ui.OnCleanup(clock.After(wait, reveal))
			return
		}
		reveal()
	})
}
