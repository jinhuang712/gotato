package window

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// listedRig is a rig that lists the conversation "s1", titled "A task",
// which runs while running is true.
func listedRig(t *testing.T, running bool) *rig {
	t.Helper()
	r := newRig(t)
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task", Running: running}})
	r.tt.Frame()
	return r
}

// The letter of an entry of the header's menu runs it, and the menu closes.
func TestALetterRunsAnEntryOfTheHeaderMenu(t *testing.T) {
	r := sampledRig(t)
	if err := r.tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	if !r.app.moreOpen.Peek() || !menuOpen(r.tt) {
		t.Fatal("the menu does not show")
	}
	r.tt.Key(0, ui.KeyM)
	r.tt.Frame()
	if got := r.tt.Clipboard(); !strings.HasPrefix(got, "> Split") {
		t.Errorf("the clipboard holds %q", got)
	}
	if menuOpen(r.tt) || r.app.moreOpen.Peek() {
		t.Error("the menu is still open")
	}
}

// Rename by its letter ends with the focus in its field, as a click does.
func TestRenameByItsLetterEndsInItsField(t *testing.T) {
	r := listedRig(t, false)
	rightClicked(t, r.tt, "A task")
	r.tt.Key(0, ui.KeyR)
	r.tt.Frame()
	if r.app.rename.target.Peek().id != "s1" || menuOpen(r.tt) {
		t.Fatalf("no field shows: %q", r.tt.Texts())
	}
	r.tt.Key(ui.Cmd, ui.KeyA)
	r.tt.Type("Login bug")
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	r.until("the title reaches the Daemon", func() bool { return r.daemon.count(func() int { return len(r.daemon.renamed) }) == 1 })
	if got := r.daemon.renamed[0]; got != "s1: Login bug" {
		t.Errorf("the Daemon was told %q", got)
	}
}

// Quote by its letter ends with the focus in the composer.
func TestQuoteByItsLetterEndsInTheComposer(t *testing.T) {
	r := sampledRig(t)
	rightClicked(t, r.tt, "The window now only draws. Session state moved to session.go, and chat.go went from 310 lines to 192.")
	r.tt.Key(0, ui.KeyQ)
	r.tt.Frame()
	if !strings.HasPrefix(r.app.draft.Peek(), "> The window now only draws.") || !r.typing() || menuOpen(r.tt) {
		t.Errorf("the draft is %q, typing %v, menu %v", r.app.draft.Peek(), r.typing(), menuOpen(r.tt))
	}
}

// The letter of an entry that cannot be chosen does nothing, and the menu
// stays open.
func TestTheLetterOfADisabledEntryDoesNothing(t *testing.T) {
	r := listedRig(t, true)
	rightClicked(t, r.tt, "A task")
	r.tt.Key(0, ui.KeyD)
	r.tt.Advance(snapSettle)
	if !menuOpen(r.tt) || r.daemon.count(func() int { return r.daemon.deleted }) != 0 {
		t.Errorf("the menu shows %v, and the Daemon deleted %d", menuOpen(r.tt), r.daemon.deleted)
	}
}

// A letter that no entry has does nothing, and does not move the highlight to
// the entry whose label starts with it.
func TestALetterNoEntryHasMovesNothing(t *testing.T) {
	r, _ := sideRig(t)
	r.app.opener.reveal = func(string) {}
	rightClicked(t, r.tt, "alpha")
	r.tt.Key(0, ui.KeyDown)
	r.tt.Key(0, ui.KeyR)
	r.tt.Key(0, ui.Key7)
	if !menuOpen(r.tt) || !r.tt.Focused("New conversation here") {
		t.Errorf("the menu shows %v, and the focus is not on its first entry", menuOpen(r.tt))
	}
}

// Command, Control and Option with a letter do nothing to the entries, and
// Shift is ignored.
func TestModifiersWithALetter(t *testing.T) {
	r := listedRig(t, false)
	rightClicked(t, r.tt, "A task")
	for _, mods := range []ui.Modifiers{ui.Cmd, ui.Ctrl, ui.Alt, ui.Cmd | ui.Shift} {
		r.tt.Key(mods, ui.KeyR)
		if r.app.rename.target.Peek().id != "" {
			t.Fatalf("modifiers %v ran Rename", mods)
		}
	}
	r.tt.Key(ui.Shift, ui.KeyR)
	if r.app.rename.target.Peek().id != "s1" {
		t.Error("Shift with the letter did not run Rename")
	}
}

// A key held down runs nothing a second time, and takes the key from the
// toolkit's jump to a label.
func TestAHeldKeyRunsNothing(t *testing.T) {
	ran := 0
	m := &letterMenu{}
	m.Item("Rename", ui.KeyR).OnClick(func() { ran++ })
	if !m.key(ui.KeyEvent{Key: ui.KeyR, Repeat: true}) || ran != 0 {
		t.Errorf("a repeat of the key ran the entry %d times", ran)
	}
	if m.key(ui.KeyEvent{Key: ui.KeyEnter, Repeat: true}) || m.key(ui.KeyEvent{Key: ui.KeyR, Mods: ui.Cmd}) {
		t.Error("a key that is no letter, or has Command, was taken")
	}
}

// The repeats of the letter that ran Rename do not type over the title in its
// field, and the same letter pressed anew does. The tester sends no repeat, so
// the first half asks the window's root itself, and the second shows that the
// root hears the keys of a focused field.
func TestTheLetterHeldAfterRenameDoesNotType(t *testing.T) {
	r := listedRig(t, false)
	rightClicked(t, r.tt, "A task")
	r.tt.Key(0, ui.KeyR)
	r.tt.Frame()
	held := ui.KeyEvent{Key: ui.KeyR, Repeat: true}
	for range 2 {
		if !r.app.popups.heldKey(held) {
			t.Error("a repeat of the letter reaches the field")
		}
	}
	if r.app.popups.heldKey(ui.KeyEvent{Key: ui.KeyX, Repeat: true}) {
		t.Error("a repeat of another key was taken")
	}
	r.tt.Key(0, ui.KeyR)
	if r.app.popups.ranKey != ui.KeyUnknown || r.app.popups.heldKey(held) {
		t.Error("the letter pressed anew is still kept from the field")
	}
}

// The arrows, Home, End and Enter choose an entry, and Escape or a press
// outside closes the menu.
func TestTheArrowsEnterEscapeAndAPressOutside(t *testing.T) {
	r := listedRig(t, false)
	rightClicked(t, r.tt, "A task")
	r.tt.Key(0, ui.KeyDown)
	r.tt.Key(0, ui.KeyDown)
	r.tt.Key(0, ui.KeyDown)
	r.tt.Key(0, ui.KeyDown)
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	if got := r.tt.Clipboard(); got != "s1" || menuOpen(r.tt) {
		t.Errorf("Enter on the fourth entry left the clipboard %q, menu %v", got, menuOpen(r.tt))
	}
	rightClicked(t, r.tt, "A task")
	r.tt.Key(0, ui.KeyEnd)
	if !r.tt.Focused("Delete") {
		t.Error("End did not reach the last entry")
	}
	r.tt.Key(0, ui.KeyHome)
	if !r.tt.Focused("Rename") {
		t.Error("Home did not reach the first entry")
	}
	r.tt.Key(0, ui.KeyEscape)
	if menuOpen(r.tt) {
		t.Error("Escape left the menu open")
	}
	rightClicked(t, r.tt, "A task")
	r.tt.ClickAt(ui.Point{X: rigWidth - 20, Y: rigHeight - 20})
	r.tt.Frame()
	if menuOpen(r.tt) {
		t.Error("a press outside left the menu open")
	}
}

// A menu with no entry does not show, the menu key opens one that has, and a
// right press, a move and a release on an entry choose it.
func TestMenusOfABareWindow(t *testing.T) {
	ran := ""
	over := &popups{prefs: &preferences{}}
	tt := ui.NewTester(func() {
		ui.Column().Children(func() {
			over.contextMenu(ui.ButtonBase().Children(func() { ui.Text("Empty") }), func(*letterMenu) {})
			over.contextMenu(ui.ButtonBase().Children(func() { ui.Text("Full") }), func(m *letterMenu) {
				m.Item("First", ui.KeyF).OnClick(func() { ran = "first" })
				m.Item("Second", ui.KeyS).OnClick(func() { ran = "second" })
			})
		})
	}, 300, 300)
	rightClicked(t, tt, "Empty")
	if menuOpen(tt) {
		t.Fatal("a menu with no entry shows")
	}
	if err := tt.Focus("Full"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyContextMenu)
	if !menuOpen(tt) {
		t.Fatal("the menu key opens no menu")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	box, _ := tt.Find("Full")
	tt.PressButton(box.Center(), 1, 1)
	tt.Frame()
	second, _ := tt.Find("Second")
	tt.MoveTo(second.Center())
	tt.ReleaseButton(second.Center(), 1)
	tt.Frame()
	if ran != "second" || menuOpen(tt) {
		t.Errorf("a release on an entry ran %q, menu %v", ran, menuOpen(tt))
	}
}

// The More button stays filled while its menu shows, and the menu lines up with
// the button's end.
func TestTheMoreMenuLinesUpWithItsButton(t *testing.T) {
	r := sampledRig(t)
	if err := r.tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	var button, panel float32
	for _, node := range r.tt.AccessAll() {
		end := node.UnclippedBounds.X + node.UnclippedBounds.W
		switch {
		case node.Role == ui.RoleMenu:
			panel = end
		case node.Name == "More":
			button = end
		}
	}
	if button == 0 || panel != button {
		t.Errorf("the menu ends at %v, the button at %v", panel, button)
	}
}
