package window

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
)

// shortcutID is an action of the window that has a chord. It is the action's name
// in the preferences and in gotato config.
type shortcutID string

// noShortcut is an action of the menu bar with no chord.
const noShortcut shortcutID = ""

const (
	shortcutSend            shortcutID = "send"
	shortcutNewline         shortcutID = "newline"
	shortcutFollowUp        shortcutID = "follow_up"
	shortcutInterrupt       shortcutID = "interrupt"
	shortcutEscape          shortcutID = "escape"
	shortcutStop            shortcutID = "stop"
	shortcutNewConversation shortcutID = "new_conversation"
	shortcutAttachFiles     shortcutID = "attach_files"
	shortcutSidebar         shortcutID = "sidebar"
	shortcutOverview        shortcutID = "overview"
	shortcutContext         shortcutID = "context"
	shortcutFind            shortcutID = "find"
	shortcutSearch          shortcutID = "search"
	shortcutZoomIn          shortcutID = "zoom_in"
	shortcutZoomOut         shortcutID = "zoom_out"
	shortcutActualSize      shortcutID = "actual_size"
	shortcutJumpToEnd       shortcutID = "jump_to_end"
	shortcutBack            shortcutID = "back"
	shortcutSettings        shortcutID = "settings"
	shortcutShortcuts       shortcutID = "shortcuts"
)

// shortcut is an action with the words the Keymap page writes for it and the chord
// it has until the person gives it another.
type shortcut struct {
	id           shortcutID
	label, chord string
}

// shortcutGroup is a block of the Keymap page.
type shortcutGroup struct {
	name string
	icon *ui.SVG
	// onEnter says that an action of the group may have a bare Enter as its chord.
	onEnter   bool
	shortcuts []shortcut
}

// shortcutGroups are the chords of the window, in the order of the Keymap page.
var shortcutGroups = [...]shortcutGroup{
	{"Composer", icon(`<rect x="2" y="4" width="12" height="8" rx="2.2"/><path d="M5 6.6v2.8"/>`), true, []shortcut{
		{shortcutSend, "Send", "Enter"},
		{shortcutNewline, "New line", "Shift+Enter"},
		{shortcutFollowUp, "Send when the task ends", "CmdOrCtrl+Enter"},
		{shortcutInterrupt, "Interrupt and send", "Alt+."},
	}},
	{"Window", icon(`<rect x="2" y="3" width="12" height="10" rx="2.2"/><path d="M2 6.2h12"/>`), false, []shortcut{
		{shortcutEscape, "Stop, close a panel, or leave Settings", "Escape"},
		{shortcutStop, "Stop the task", "CmdOrCtrl+."},
		{shortcutNewConversation, "New conversation", "CmdOrCtrl+N"},
		{shortcutAttachFiles, "Attach files", "CmdOrCtrl+O"},
		{shortcutSidebar, "Sidebar", "CmdOrCtrl+\\"},
		{shortcutOverview, "Overview", "CmdOrCtrl+I"},
		{shortcutContext, "Context", "CmdOrCtrl+Shift+I"},
		{shortcutFind, "Find in the conversation or the file", "CmdOrCtrl+F"},
		{shortcutSearch, "Search the conversations", "CmdOrCtrl+Shift+F"},
		{shortcutZoomIn, "Zoom in", "CmdOrCtrl+="},
		{shortcutZoomOut, "Zoom out", "CmdOrCtrl+-"},
		{shortcutActualSize, "Actual size", "CmdOrCtrl+0"},
		{shortcutJumpToEnd, "Jump to the end", "CmdOrCtrl+Down"},
		{shortcutBack, "Back from a sub-agent", "CmdOrCtrl+["},
		{shortcutSettings, "Settings", "CmdOrCtrl+,"},
		{shortcutShortcuts, "Keyboard Shortcuts", "CmdOrCtrl+/"},
	}},
}

// A binding keeps the native accelerator beside the key the view receives.
type binding struct {
	ui.KeyShortcut

	name string
}

// activeKeys are the bindings the person's keymap gives, and the defaults of all
// actions when one of its chords is wrong: a keymap applies whole, since a chord
// may be free only because of another.
func (p Prefs) activeKeys() map[shortcutID]binding {
	keys, err := bindings(p.Keymap)
	// [CONTRACT] A broken keymap leaves the default shortcuts usable.
	if err != nil {
		keys, _ = bindings(nil)
	}
	return keys
}

// bindings are the bindings of all actions, with the chords of a keymap in the
// place of the defaults.
func bindings(keymap map[string]string) (map[shortcutID]binding, error) {
	keys := make(map[shortcutID]binding)
	for _, group := range shortcutGroups {
		if err := group.bind(keys, keymap); err != nil {
			return nil, err
		}
	}
	for id := range keymap {
		if _, ok := keys[shortcutID(id)]; !ok {
			return nil, fmt.Errorf("keymap: unknown action %q", id)
		}
	}
	return keys, nil
}

// bind adds the bindings of the group's actions to keys.
func (g shortcutGroup) bind(keys map[shortcutID]binding, keymap map[string]string) error {
	for _, s := range g.shortcuts {
		if chord, ok := keymap[string(s.id)]; ok {
			s.chord = chord
		}
		b, err := g.bindingOf(s)
		if err == nil {
			err = b.free(keys)
		}
		if err != nil {
			return fmt.Errorf("keymap %s: %w", s.id, err)
		}
		keys[s.id] = b
	}
	return nil
}

// free fails when an action of keys has the key of b.
func (b binding) free(keys map[shortcutID]binding) error {
	if b.IsZero() {
		return nil
	}
	// [CONTRACT] Two actions on the same key would dispatch differently by focus.
	for id, other := range keys {
		if other.KeyShortcut == b.KeyShortcut {
			return fmt.Errorf("%s is already assigned to %s", b.name, id)
		}
	}
	return nil
}

// bindingOf is the binding of an action of the group.
func (g shortcutGroup) bindingOf(s shortcut) (binding, error) {
	b, err := parseBinding(s.chord)
	if err != nil {
		return binding{}, err
	}
	bare := b.Mods&^ui.Shift == 0
	// [CONTRACT] Native menu shortcuts take precedence over text entry and panel dismissal.
	if bare && (b.Key == ui.KeyEnter && !g.onEnter || b.Key == ui.KeyEscape && s.id != shortcutEscape) {
		return binding{}, fmt.Errorf("%s is reserved for text input or dismissal", b.name)
	}
	return b, nil
}

// parseBinding reads a chord as Prefs.Keymap holds it, and refuses one that the
// window could not take.
func parseBinding(chord string) (binding, error) {
	if chord == "" {
		return binding{}, nil
	}
	// [WORKAROUND] MyGo has KeyBackslash but its accelerator parser and formatter omit it.
	stem, backslash := strings.CutSuffix(chord, "\\")
	parsed := chord
	if backslash {
		parsed = stem + "/"
	}
	k, err := ui.ParseKeyShortcut(parsed)
	if err != nil {
		return binding{}, err
	}
	// [CONTRACT] A bare character or Shift+character belongs to the focused text field.
	if belongsToField(k) {
		return binding{}, fmt.Errorf("%q needs a modifier", chord)
	}
	name := k.Accelerator()
	// [CONTRACT] MyGo folds repeated modifiers, including aliases for the same key.
	if strings.Count(chord, "+") != strings.Count(name, "+") {
		return binding{}, fmt.Errorf("duplicate modifier in %q", chord)
	}
	if backslash {
		k.Key = ui.KeyBackslash
		name = strings.TrimSuffix(name, "/") + "\\"
	}
	cmd := "Ctrl+"
	if ui.Cmd == ui.Super {
		cmd = "Super+"
	}
	name = strings.Replace(name, cmd, "CmdOrCtrl+", 1)
	// [CONTRACT] The fixed App, Edit and Window menu commands keep their shortcuts.
	if slices.Contains(menuShortcuts, name) {
		return binding{}, fmt.Errorf("%s is a native menu shortcut", name)
	}
	return binding{k, name}, nil
}

// menuShortcuts are the shortcuts of the App, Edit and Window menus.
var menuShortcuts = []string{
	"CmdOrCtrl+A", "CmdOrCtrl+C", "CmdOrCtrl+V", "CmdOrCtrl+X", "CmdOrCtrl+Z",
	"CmdOrCtrl+Shift+Z", "CmdOrCtrl+Alt+Shift+V", "CmdOrCtrl+H", "CmdOrCtrl+Alt+H",
	"CmdOrCtrl+M", "CmdOrCtrl+Q", "CmdOrCtrl+W",
}

// belongsToField reports whether a focused text field takes k for itself, as a
// character or to move the caret: it has no modifier but Shift, and is no
// function key, Enter or Escape.
func belongsToField(k ui.KeyShortcut) bool {
	function := k.Key >= ui.KeyF1 && k.Key <= ui.KeyF12
	return k.Mods&^ui.Shift == 0 && !function && k.Key != ui.KeyEnter && k.Key != ui.KeyEscape
}

// bind has the shortcut run fn while the component that is built shows.
func (b binding) bind(fn func()) {
	if !b.IsZero() {
		ui.Shortcut(b.Mods, b.Key, fn)
	}
}

// matches reports whether a key pressed with mods is the shortcut.
func (b binding) matches(key ui.Key, mods ui.Modifiers) bool {
	return !b.IsZero() && key == b.Key && mods == b.Mods
}

// caps are the keys of the shortcut as they stand on a keyboard, one each.
func (b binding) caps() []string {
	if b.IsZero() {
		return nil
	}
	if ui.Cmd == ui.Ctrl {
		return strings.Split(strings.Replace(b.name, "CmdOrCtrl+", "Ctrl+", 1), "+")
	}
	var caps []string
	for _, m := range []struct {
		mod   ui.Modifiers
		label string
	}{{ui.Ctrl, "⌃"}, {ui.Alt, "⌥"}, {ui.Shift, "⇧"}, {ui.Super, "⌘"}} {
		if b.Mods&m.mod != 0 {
			caps = append(caps, m.label)
		}
	}
	key := ui.ShortcutText(0, b.Key)
	switch b.Key {
	case ui.KeyEscape:
		key = "esc"
	case ui.KeyBackslash:
		key = "\\"
	case ui.KeyMinus:
		key = "−"
	}
	return append(caps, key)
}
