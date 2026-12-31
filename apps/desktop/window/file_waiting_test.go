package window

import (
	"bytes"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// A file that takes a while is sketched as what it is, and one that is read at once
// shows no sketch. The light that passes over a sketch rests for a person who asked for
// less motion.
func TestAFileIsSketchedWhileItIsRead(t *testing.T) {
	for name, text := range map[string]string{
		"main.go": "package main\n", "notes.md": "# Lease\n", "shot.png": string(pngOf(t, 40, 20, teal)), "plan.pdf": "%PDF-1.4\n", "report.docx": "x",
	} {
		t.Run(name, func(t *testing.T) {
			p := newPreviewed(t)
			// Nothing that was read comes to the window before the test asks for it.
			p.app.showFile(&fileTarget{handed: p.file(name, text)})
			p.tt.Advance(nameWait / 2)
			at, ok := p.tt.AccessByRole(ui.RoleStatus, "Opening "+name)
			if !ok {
				t.Fatalf("nothing says that the file is read: %q", p.tt.Texts())
			}
			// The page has round corners, which are no part of the sketch.
			within := ui.Rect{X: at.Bounds.X, Y: at.Bounds.Y, W: at.Bounds.W, H: at.Bounds.H - inspectionPad}
			if inkedIn(p.tt, within) {
				t.Error("the sketch shows at once")
			}
			p.tt.Advance(nameWait)
			if !inkedIn(p.tt, within) {
				t.Fatal("nothing shows while the file is read")
			}
			// moves reports whether the sketch changes while the light passes once.
			moves := func() bool {
				first := p.tt.Image()
				for passed := time.Duration(0); passed < waitPeriod; passed += waitPeriod / 8 {
					p.tt.Advance(waitPeriod / 8)
					if !bytes.Equal(first.Pix, p.tt.Image().Pix) {
						return true
					}
				}
				return false
			}
			if !moves() {
				t.Error("no light passes over the sketch")
			}
			p.tt.SetReduceMotion(true)
			p.tt.Frame()
			if moves() || !inkedIn(p.tt, within) {
				t.Error("with less motion the sketch is gone, or moves")
			}
			p.until("the file", func() bool { _, waits := p.tt.AccessByRole(ui.RoleStatus, "Opening "+name); return !waits })
		})
	}
}

// The changes of a file are sketched while they are worked out, in one column and in
// two.
func TestChangesAreSketchedWhileTheyAreWorkedOut(t *testing.T) {
	d := newDeskRig(t)
	for _, c := range []struct{ way, file, text string }{
		{"Inline", "config.go, changed", "const Port = 8080"},
		{"Side by side", "handler_test.go, new", "func TestInvalidOrder(t *testing.T) {}"},
	} {
		d.k.click(c.way)
		d.k.click(c.file)
		d.tt.Advance(2 * nameWait)
		at, ok := d.tt.AccessByRole(ui.RoleStatus, "Comparing")
		if !ok || !inkedIn(d.tt, at.Bounds) {
			t.Errorf("%s: nothing shows while the changes are worked out: %+v", c.way, at)
		}
		d.until("the changes", c.text)
		if _, ok := d.tt.AccessByRole(ui.RoleStatus, "Comparing"); ok {
			t.Errorf("%s: the sketch stays beside the changes", c.way)
		}
	}
}
