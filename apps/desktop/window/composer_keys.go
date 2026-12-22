package window

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// composerKey handles the configured keys before the text area, including
// Option chords that OnTextKey leaves to the input method.
func (a *App) composerKey(k ui.KeyEvent) bool {
	// [CONTRACT] Leave candidate selection to the IME and block the window's interrupt shortcut.
	if a.composer.Composing() {
		return a.keys["interrupt"].matches(k.Key, k.Mods)
	}
	enter := k.Key == ui.KeyEnter && k.Mods&^ui.Shift == 0
	kind := ""
	switch {
	case a.keys["send"].matches(k.Key, k.Mods):
		kind = contract.MessageSteer
	case a.keys["follow_up"].matches(k.Key, k.Mods):
		kind = contract.MessageFollowUp
	case a.keys["interrupt"].matches(k.Key, k.Mods) && a.stoppable():
		kind = contract.MessageInterrupt
	case a.keys["newline"].matches(k.Key, k.Mods):
		if enter {
			return false // The text area inserts a line break itself.
		}
		start, end := a.composer.TextSelection()
		a.composer.ReplaceText(start, end, "\n")
		return true
	case a.keys["jump_to_end"].matches(k.Key, k.Mods):
		if cv := a.conv(); cv != nil {
			cv.scrollToEnd()
		}
		return false
	default:
		// [CONTRACT] The text area must not add a newline for an unbound Enter or Shift+Enter.
		return enter
	}
	if strings.TrimSpace(a.draft.Peek()) != "" {
		a.send(kind)
	}
	return true
}
