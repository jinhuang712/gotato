package window

import (
	"slices"

	"github.com/egoist/mygo/ui"
)

// cutChip deletes one chip from the draft, and one space with it when it
// stands between two, or at the start before one. It returns how many runes
// it deleted.
func (h *handing) cutChip(c chipAt) int {
	text := []rune(h.a.draft.Peek())
	end := c.end
	if end < len(text) && text[end] == ' ' && (c.start == 0 || isSpace(text[c.start-1])) {
		end++
	}
	h.a.draft.field.ReplaceText(c.start, end, "")
	return end - c.start
}

// chipKey has the caret treat a chip as one character: an arrow passes it,
// and Backspace and Delete take it out. It reports whether it took the key.
func (h *handing) chipKey(k ui.TextKey) bool {
	switch k.Key {
	case ui.KeyBackspace, ui.KeyDelete, ui.KeyLeft, ui.KeyRight:
	default:
		return false
	}
	start, end := h.a.draft.field.TextSelection()
	if start != end || (k.Mods != 0 && k.Mods != ui.Alt) {
		return false
	}
	return slices.ContainsFunc(chipsIn(k.Text(), h.files.Peek()), func(c chipAt) bool { return h.keyAtChip(k.Key, start, c) })
}

// keyAtChip does what key does to the chip c with the caret beside it or in
// it, and reports whether it did anything.
func (h *handing) keyAtChip(key ui.Key, caret int, c chipAt) bool {
	before, after := c.start < caret && caret <= c.end, c.start <= caret && caret < c.end
	switch {
	case before && key == ui.KeyBackspace, after && key == ui.KeyDelete:
		h.cutChip(c)
	case before && key == ui.KeyLeft:
		h.a.draft.field.SetTextSelection(c.start, c.start)
	case after && key == ui.KeyRight:
		h.a.draft.field.SetTextSelection(c.end, c.end)
	default:
		return false
	}
	return true
}
