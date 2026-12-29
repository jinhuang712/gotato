package window

import (
	"math"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// draft is the message the person writes: its text, the field it is typed in
// and the earlier message it takes the place of. Bumping epoch remounts the
// text field so switching conversations or sending resets MyGo's undo history
// and active IME composition cleanly.
type draft struct {
	// words is the text the field and the draft share. Only the draft writes it.
	words *ui.Signal[string]
	// field is the composer's text area, once the view made it.
	field *ui.TextAreaElement
	// back is the earlier message the next one takes the place of.
	back *ui.Signal[goingBack]
	// epoch increments on load/empty to mount a fresh TextAreaElement with clean
	// undo history; pendingEpoch and wantFocus keep same-batch writes and focus
	// transitions coherent before DynamicOn remounts the field.
	epoch        *ui.Signal[int]
	pendingEpoch bool
	wantFocus    bool
}

func newDraft() *draft {
	return &draft{
		words: ui.NewSignal(""),
		back:  ui.NewSignal(goingBack{}),
		epoch: ui.NewSignal(0),
	}
}

// Get is the text, which a binding that calls it follows, and Peek the text as it
// is now.
func (d *draft) Get() string  { return d.words.Get() }
func (d *draft) Peek() string { return d.words.Peek() }

// focus puts the keyboard in the composer.
func (d *draft) focus() {
	if d.pendingEpoch {
		d.wantFocus = true
		return
	}
	if d.field != nil {
		d.field.Focus()
	}
}

// composing reports whether the person composes a word with an input method.
func (d *draft) composing() bool {
	return d.field != nil && ui.Untrack(d.field.Composing)
}

// write puts text in the composer in place of what it holds, with the caret
// at its end, as one edit that the person can undo.
func (d *draft) write(text string) {
	if d.field == nil || d.pendingEpoch {
		d.words.Set(text)
		return
	}
	// The end is past any text of the field, which the draft may be ahead of.
	d.field.ReplaceText(0, math.MaxInt, text)
}

// writePreservingCaret replaces the draft with text while keeping the user's
// caret/selection shifted intact when text inserts content into or ahead of the
// existing draft (e.g. one or more refused messages returning above typing).
func (d *draft) writePreservingCaret(text string) {
	prev := d.Peek()
	if d.field == nil || d.pendingEpoch || prev == "" {
		d.write(text)
		return
	}
	prevRunes, nextRunes := []rune(prev), []rune(text)
	inserted := len(nextRunes) - len(prevRunes)
	if inserted <= 0 {
		d.write(text)
		return
	}
	suffix := 0
	for suffix < len(prevRunes) && prevRunes[len(prevRunes)-1-suffix] == nextRunes[len(nextRunes)-1-suffix] {
		suffix++
	}
	prefix := 0
	for prefix < len(prevRunes)-suffix && prevRunes[prefix] == nextRunes[prefix] {
		prefix++
	}
	if prefix+suffix != len(prevRunes) {
		d.write(text)
		return
	}
	start, end := d.field.TextSelection()
	d.write(text)
	if start >= prefix {
		start += inserted
	}
	if end >= prefix {
		end += inserted
	}
	d.field.SetTextSelection(start, end)
}

// empty leaves the composer blank once its text is taken for a message. It is no
// edit of the person's, so nothing brings a message back that was sent.
func (d *draft) empty() { d.resetText("") }

// load switches the composer to another conversation's draft and clears the
// previous conversation's undo history and active IME composition.
func (d *draft) load(text string, back goingBack) {
	d.back.Set(back)
	d.resetText(text)
}

func (d *draft) resetText(text string) {
	if d.field != nil {
		if !d.pendingEpoch {
			d.wantFocus = d.field.Focused()
		}
		d.pendingEpoch = true
	}
	d.words.Set(text)
	if d.field != nil {
		bump(d.epoch)
	}
}

// bindField completes mounting a TextAreaElement for the current epoch,
// restoring caret-at-end and focus without stealing focus from other panes.
func (d *draft) bindField(field *ui.TextAreaElement, epoch int) {
	d.field = field
	d.pendingEpoch = false
	if n := utf8.RuneCountInString(d.Peek()); n > 0 {
		field.SetTextSelection(n, n)
	}
	if epoch == 0 {
		field.AutoFocus()
	} else if d.wantFocus {
		field.Focus()
	}
	d.wantFocus = false
}

// insert puts words in place of the selection as one undoable edit. words is
// given the text on both sides of it.
func (d *draft) insert(words func(before, after []rune) string) {
	text := []rune(d.Peek())
	if d.field == nil || d.pendingEpoch {
		d.words.Set(words(text, nil))
		return
	}
	start, end := d.field.TextSelection()
	start, end = min(start, len(text)), min(end, len(text))
	d.field.ReplaceText(start, end, words(text[:start], text[end:]))
}

// rewindTo picks an earlier message as the point to go back to: the next
// message takes its place, and the composer stays as it is.
func (d *draft) rewindTo(it *timeline.Item) {
	d.focus()
	d.stayHere()
	d.back.Set(goingBack{key: it.ID, before: it.Message})
}

// edit picks an earlier message as the point to go back to, with what text gives
// in the composer to be changed. The text is asked for once the composer holds
// again what it held before an earlier pick.
func (d *draft) edit(it *timeline.Item, text func() string) {
	d.focus()
	if back := d.back.Peek(); back.key == it.ID && back.edits {
		return
	}
	d.stayHere()
	d.back.Set(goingBack{key: it.ID, before: it.Message, edits: true, kept: d.Peek()})
	d.write(text())
}

// pickAgain puts back a pick and its text that were on their way and were refused.
func (d *draft) pickAgain(back goingBack, text string) {
	d.write(text)
	d.back.Set(back)
}

// stayHere takes the pick back, and gives the composer what it held.
func (d *draft) stayHere() {
	back := d.back.Peek()
	d.back.Set(goingBack{})
	if back.edits {
		d.write(back.kept)
	}
}

// goesBack says the next message takes the place of an earlier one. A
// binding that calls it follows the pick.
func (d *draft) goesBack() bool { return d.back.Get().key != "" }

// followCaret keeps the caret in view as the field, whose size is given, gets
// lower.
//
// [WORKAROUND] MyGo reveals the caret on edits but not when the viewport shrinks, and this can go once it does.
//
// Setting the selection splits a typing step, so wait out MyGo's one-second
// undo group. Any further typing has already brought the caret into view.
func (d *draft) followCaret(size ui.Reader[ui.Size], lines ui.Reader[ui.TextLines]) {
	clock := ui.Current()
	var typingUntil time.Time
	d.field.OnChange(func() { typingUntil = clock.Now().Add(time.Second) })
	d.field.OnFocus(func(bool) { typingUntil = time.Time{} })
	reveal := func() {
		if !d.field.Focused() || d.field.Composing() || clock.Now().Before(typingUntil) {
			return
		}
		if start, end := d.field.TextSelection(); start == end {
			d.field.SetTextSelection(start, end)
		}
	}
	ui.Watch(size.Get, func(now, before ui.Size) {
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
