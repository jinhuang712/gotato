package window

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

func TestKeymapFromPrefs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window.json")
	err := Configure(path, map[string]string{
		"keymap.new_conversation": "CmdOrCtrl+K", "keymap.context": "CmdOrCtrl+J", "keymap.escape": "CmdOrCtrl+G", "keymap.search": "",
	})
	if err != nil {
		t.Fatal(err)
	}
	a := New(Config{PrefsPath: path})
	t.Cleanup(a.Close)
	a.convs.byID["s1"] = newConversation("s1", func() {})
	a.convs.selected.Set("s1")
	menu := map[string]string{}
	tt := ui.NewTester(func() {
		a.View()
		for _, section := range a.MenuBar() {
			for _, item := range section.Submenu {
				menu[item.Label] = item.Accelerator
			}
		}
	}, rigWidth, rigHeight)
	tt.Frame()
	for action, want := range map[string]string{"New Conversation": "CmdOrCtrl+K", "Context": "CmdOrCtrl+J", "Search": "", "Toggle Sidebar": "CmdOrCtrl+\\"} {
		if got, ok := menu[action]; !ok || got != want {
			t.Errorf("%s = %q, want %q", action, got, want)
		}
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyI)
	if a.panes.shown() == paneInspection {
		t.Fatal("old shortcut opened context")
	}
	tt.Key(ui.Cmd, ui.KeyJ)
	settle(tt)
	if a.panes.shown() != paneInspection {
		t.Fatal("remapped shortcut did not open context")
	}
	a.panes.showPage(a.panes.page)
	a.openSettings(pageKeymap)
	settle(tt)
	if !slices.Contains(tt.Texts(), "K") || slices.Contains(tt.Texts(), "N") {
		t.Fatalf("wrong keycaps: %v", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyG)
	settle(tt)
	if a.panes.shown() == paneSettings {
		t.Fatal("remapped escape did not leave settings")
	}
}

func TestKeymap(t *testing.T) {
	keys, err := bindings(map[string]string{"send": "cmdorctrl+enter", "follow_up": "", "newline": "Enter"})
	if err != nil || len(keys) != 19 || keys[shortcutSend].name != "CmdOrCtrl+Enter" || keys[shortcutFollowUp].name != "" || keys[shortcutNewline].name != "Enter" {
		t.Fatalf("effective bindings: %v, %v", keys, err)
	}
	for _, overrides := range []map[string]string{
		{"send": "", "jump_to_end": "Enter"}, {"escape": "", "search": "Escape"},
		{"no_action": ""}, {"send": "Meta+NoSuchKey"}, {"stop": "S"},
		{"send": "CmdOrCtrl+C"}, {"send": "CmdOrCtrl+CmdOrCtrl+K"}, {"search": "cmdorctrl+f"},
	} {
		if _, err := bindings(overrides); err == nil {
			t.Errorf("accepted %v", overrides)
		}
	}
}

// A chord that is refused is named as the person wrote it.
func TestARefusedChordIsNamedAsWritten(t *testing.T) {
	_, err := bindings(map[string]string{"sidebar": "\\"})
	if err == nil || !strings.Contains(err.Error(), `"\\"`) {
		t.Errorf("refused with %v", err)
	}
}

func keymapRig(t *testing.T, overrides map[string]string) *rig {
	t.Helper()
	keys, err := bindings(overrides)
	if err != nil {
		t.Fatal(err)
	}
	return newRigView(t, nil, nil, func(a *App) {
		a.prefs.keys = keys
		a.View()
	})
}

func TestComposerKeymap(t *testing.T) {
	r := keymapRig(t, map[string]string{"send": "CmdOrCtrl+Enter", "newline": "CmdOrCtrl+J", "follow_up": "Alt+Enter", "interrupt": "Alt+K"})
	r.running()
	r.tt.Type("one")
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Key(ui.Shift, ui.KeyEnter)
	r.wantDraft("one")
	r.tt.Key(ui.Cmd, ui.KeyJ)
	r.tt.Type("two")
	r.wantDraft("one\ntwo")
	r.tt.Key(ui.Cmd, ui.KeyEnter)
	r.tt.Type("later")
	r.tt.Key(ui.Alt, ui.KeyEnter)
	r.tt.Type("now")
	r.tt.Key(ui.Alt, ui.KeyK)
	r.until("three messages", func() bool { return r.sentSoFar() == 3 })
	for i, want := range []contract.Message{
		{Kind: contract.MessageSteer, Text: "one\ntwo"},
		{Kind: contract.MessageFollowUp, Text: "later"},
		{Kind: contract.MessageInterrupt, Text: "now"},
	} {
		if got := r.daemon.messages[i]; got.Kind != want.Kind || got.Text != want.Text {
			t.Errorf("sent %+v, want %+v", got, want)
		}
	}
}

func TestBrokenKeymapKeepsDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window.json")
	if err := savePrefs(path, Prefs{Keymap: map[string]string{"send": "Shift+Enter"}}); err != nil {
		t.Fatal(err)
	}
	a := New(Config{PrefsPath: path})
	t.Cleanup(a.Close)
	if got := a.prefs.keys[shortcutSend].name; got != "Enter" {
		t.Errorf("fallback send key = %q", got)
	}
}

func TestKeymapClosesPanelBeforeStoppingRun(t *testing.T) {
	r := keymapRig(t, map[string]string{"escape": "CmdOrCtrl+G", "interrupt": "CmdOrCtrl+K"})
	r.running()
	r.openModels()
	r.tt.Key(ui.Cmd, ui.KeyG)
	settle(r.tt)
	if r.app.picker.modelOpen.Peek() || r.daemon.count(func() int { return r.daemon.aborts }) != 0 {
		t.Fatal("remapped escape should only close the model panel")
	}
	r.tt.Type("text")
	r.tt.Compose("ni", 2)
	r.tt.Key(ui.Cmd, ui.KeyK)
	r.wantDraft("text")
	r.tt.Compose("", 0)
	r.tt.Key(ui.Cmd, ui.KeyG)
	r.until("stop reaches Daemon", func() bool { return r.daemon.count(func() int { return r.daemon.aborts }) == 1 })
}
