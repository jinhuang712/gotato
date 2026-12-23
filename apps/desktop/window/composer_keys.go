package window

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// composerKey handles the configured keys before the text area, including
// Option chords that OnTextKey leaves to the input method.
func (c *composerView) composerKey(k ui.KeyEvent) bool {
	// [CONTRACT] Leave candidate selection to the IME and block the window's interrupt shortcut.
	if c.a.composer.Composing() {
		return c.a.prefs.keys["interrupt"].matches(k.Key, k.Mods)
	}
	enter := k.Key == ui.KeyEnter && k.Mods&^ui.Shift == 0
	kind := ""
	switch {
	case c.a.prefs.keys["send"].matches(k.Key, k.Mods):
		kind = contract.MessageSteer
	case c.a.prefs.keys["follow_up"].matches(k.Key, k.Mods):
		kind = contract.MessageFollowUp
	case c.a.prefs.keys["interrupt"].matches(k.Key, k.Mods) && c.a.stoppable():
		kind = contract.MessageInterrupt
	case c.a.prefs.keys["newline"].matches(k.Key, k.Mods):
		if enter {
			return false // The text area inserts a line break itself.
		}
		start, end := c.a.composer.TextSelection()
		c.a.composer.ReplaceText(start, end, "\n")
		return true
	case c.a.prefs.keys["jump_to_end"].matches(k.Key, k.Mods):
		if cv := c.a.convs.current(); cv != nil {
			cv.scrollToEnd()
		}
		return false
	default:
		// [CONTRACT] The text area must not add a newline for an unbound Enter or Shift+Enter.
		return enter
	}
	if strings.TrimSpace(c.a.draft.Peek()) != "" {
		c.a.send(kind)
	}
	return true
}
