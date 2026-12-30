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
	if c.a.draft.field.Composing() {
		return c.a.prefs.keys[shortcutInterrupt].matches(k.Key, k.Mods)
	}
	enter := k.Key == ui.KeyEnter && k.Mods&^ui.Shift == 0
	kind := c.sendsAs(k)
	switch {
	case k.Key == ui.KeyZ && k.Mods == ui.Cmd && c.a.draft.tray.Peek().removed != "":
		c.a.draft.undoRemoval()
		return true
	case kind != "":
		if strings.TrimSpace(c.a.draft.Peek()) != "" {
			c.a.send(kind)
		}
		return true
	case c.a.prefs.keys[shortcutNewline].matches(k.Key, k.Mods):
		if !enter {
			c.a.draft.insert(func(_, _ []rune) string { return "\n" })
		}
		return !enter // On Enter the text area inserts a line break itself.
	case c.a.prefs.keys[shortcutJumpToEnd].matches(k.Key, k.Mods):
		c.a.jumpToEnd()
		return false
	}
	// [CONTRACT] The text area must not add a newline for an unbound Enter or Shift+Enter.
	return enter
}

// sendsAs is the way to send that the key k is set to, or "".
func (c *composerView) sendsAs(k ui.KeyEvent) string {
	keys := c.a.prefs.keys
	switch {
	case keys[shortcutSend].matches(k.Key, k.Mods):
		return contract.MessageSteer
	case keys[shortcutFollowUp].matches(k.Key, k.Mods):
		return contract.MessageFollowUp
	case keys[shortcutInterrupt].matches(k.Key, k.Mods) && c.a.stoppable():
		return contract.MessageInterrupt
	}
	return ""
}

// jumpToEnd shows the end of the open conversation, if there is one.
func (a *App) jumpToEnd() {
	if cv := a.convs.currentPeek(); cv != nil {
		cv.scrollToEnd()
	}
}
