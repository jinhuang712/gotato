package window

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

// shortcutGroups gives the Keymap page order and the defaults for the
// composer and window. The IDs are the names used in preferences.
var shortcutGroups = [][]struct{ id, action, chord string }{
	{
		{"send", "Send", "Enter"},
		{"newline", "New line", "Shift+Enter"},
		{"follow_up", "Send when the task ends", "CmdOrCtrl+Enter"},
		{"interrupt", "Interrupt and send", "Alt+."},
	},
	{
		{"escape", "Stop, close a panel, or leave Settings", "Escape"},
		{"stop", "Stop the task", "CmdOrCtrl+."},
		{"new_conversation", "New conversation", "CmdOrCtrl+N"},
		{"attach_files", "Attach files", "CmdOrCtrl+O"},
		{"sidebar", "Sidebar", "CmdOrCtrl+\\"},
		{"overview", "Overview", "CmdOrCtrl+I"},
		{"context", "Context", "CmdOrCtrl+Shift+I"},
		{"find", "Find in the conversation", "CmdOrCtrl+F"},
		{"search", "Search the conversations", "CmdOrCtrl+Shift+F"},
		{"zoom_in", "Zoom in", "CmdOrCtrl+="},
		{"zoom_out", "Zoom out", "CmdOrCtrl+-"},
		{"actual_size", "Actual size", "CmdOrCtrl+0"},
		{"jump_to_end", "Jump to the end", "CmdOrCtrl+Down"},
		{"settings", "Settings", "CmdOrCtrl+,"},
		{"shortcuts", "Keyboard Shortcuts", "CmdOrCtrl+/"},
	},
}

// A binding keeps the native accelerator beside the key the view receives.
type binding struct {
	ui.KeyShortcut
	name string
}

func (p Prefs) activeKeys() map[string]binding {
	keys, err := bindings(p.Keymap)
	// [CONTRACT] A broken keymap leaves the default shortcuts usable.
	if err != nil {
		keys, _ = bindings(nil)
	}
	return keys
}

func bindings(overrides map[string]string) (map[string]binding, error) {
	keys := make(map[string]binding)
	used := make(map[ui.KeyShortcut]string)
	for _, group := range shortcutGroups {
		for _, s := range group {
			b, err := actionBinding(s.id, s.chord, overrides, used)
			if err != nil {
				return nil, fmt.Errorf("keymap %s: %w", s.id, err)
			}
			keys[s.id] = b
			used[b.KeyShortcut] = s.id
		}
	}
	for id := range overrides {
		if _, ok := keys[id]; !ok {
			return nil, fmt.Errorf("keymap: unknown action %q", id)
		}
	}
	return keys, nil
}

func actionBinding(id, chord string, overrides map[string]string, used map[ui.KeyShortcut]string) (binding, error) {
	if value, ok := overrides[id]; ok {
		chord = value
	}
	b, err := parseBinding(chord)
	if err != nil {
		return binding{}, err
	}
	// [CONTRACT] Native menu shortcuts take precedence over text entry and panel dismissal.
	if !b.allowedFor(id) {
		return binding{}, fmt.Errorf("%s is reserved for text input or dismissal", b.name)
	}
	// [CONTRACT] Two actions on the same key would dispatch differently by focus.
	if other := used[b.KeyShortcut]; !b.IsZero() && other != "" {
		return binding{}, fmt.Errorf("%s is already assigned to %s", b.name, other)
	}
	return b, nil
}

func (b binding) allowedFor(id string) bool {
	if b.Mods&^ui.Shift != 0 {
		return true
	}
	switch b.Key {
	case ui.KeyEnter:
		return id == "send" || id == "newline" || id == "follow_up" || id == "interrupt"
	case ui.KeyEscape:
		return id == "escape"
	}
	return true
}

func parseBinding(chord string) (binding, error) {
	if chord == "" {
		return binding{}, nil
	}
	// [WORKAROUND] MyGo has KeyBackslash but its accelerator parser and formatter omit it.
	backslash := strings.HasSuffix(chord, "\\")
	if backslash {
		chord = strings.TrimSuffix(chord, "\\") + "/"
	}
	k, err := ui.ParseKeyShortcut(chord)
	if err != nil {
		return binding{}, err
	}
	// [CONTRACT] A bare character or Shift+character belongs to the focused text field.
	if k.Mods&^ui.Shift == 0 && k.Key != ui.KeyEnter && k.Key != ui.KeyEscape && (k.Key < ui.KeyF1 || k.Key > ui.KeyF12) {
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
	switch name {
	case "CmdOrCtrl+A", "CmdOrCtrl+C", "CmdOrCtrl+V", "CmdOrCtrl+X", "CmdOrCtrl+Z",
		"CmdOrCtrl+Shift+Z", "CmdOrCtrl+Alt+Shift+V", "CmdOrCtrl+H", "CmdOrCtrl+Alt+H",
		"CmdOrCtrl+M", "CmdOrCtrl+Q", "CmdOrCtrl+W":
		return binding{}, fmt.Errorf("%s is a native menu shortcut", name)
	}
	return binding{k, name}, nil
}

func (b binding) bind(fn func()) {
	if !b.IsZero() {
		ui.Shortcut(b.Mods, b.Key, fn)
	}
}

func (b binding) matches(key ui.Key, mods ui.Modifiers) bool {
	return !b.IsZero() && key == b.Key && mods == b.Mods
}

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

// popover lets the configured close key dismiss a panel before the window
// can use it to stop a Run.
func (a *App) popover(anchor ui.Element, open *ui.Signal[bool], build func(ui.Element), place ...ui.Placement) {
	ui.PopoverBase(anchor, open, func(panel ui.Element) {
		a.panelEscape(panel, open)
		build(panel)
	}, place...)
}

func (a *App) panelEscape(panel ui.Element, open *ui.Signal[bool]) {
	if b := a.prefs.keys["escape"]; !b.IsZero() && !b.matches(ui.KeyEscape, 0) {
		panel.OverlayShortcut(b.Mods, b.Key, func() { open.Set(false) })
	}
}
