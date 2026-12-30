package window

import (
	"image"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// deskScene is the page after what a person does with it.
type deskScene struct {
	name string
	size image.Point
	does func(d *deskRig)
}

// deskScenes are every way to look at the changes, with comments under their lines and
// beside them, in a wide window and in a narrow one.
func deskScenes() []deskScene {
	wide, narrow := image.Point{X: 1280, Y: 860}, image.Point{X: 900, Y: 700}
	return []deskScene{
		{"desk-inline", wide, func(d *deskRig) {
			d.comments(16, "Say which field is wrong, so that the shop can fix it.")
		}},
		{"desk-margin", wide, func(d *deskRig) {
			d.comments(16, "Say which field is wrong, so that the shop can fix it.")
			d.comments(18, "Log it too.")
			d.k.click("In margin")
		}},
		{"desk-pair", wide, func(d *deskRig) {
			d.k.click("Side by side")
			d.comments(17, "Say which field is wrong.")
			d.comments(21, "Is 201 what the shops expect?")
		}},
		{"desk-all", wide, func(d *deskRig) {
			d.k.click("All files")
			d.k.until("the other files", func() bool { return !d.shows("Comparing…") })
		}},
		{"desk-code", wide, func(d *deskRig) {
			d.k.click("Code")
			d.until("the file", "package server")
		}},
		{"desk-beside", wide, func(d *deskRig) {
			d.comments(16, "Say which field is wrong, so that the shop can fix it.")
			d.app.edge.rest(edgeUsual)
		}},
		{"desk-narrow", narrow, func(*deskRig) {}},
		{"desk-narrow-files", narrow, func(d *deskRig) { d.k.click("Toggle files") }},
	}
}

// The page as a person sees it.
func TestSnapshotDesk(t *testing.T) {
	for _, scene := range deskScenes() {
		d := newDeskRig(t)
		snapEach(t, scene.name, scene.size, func() {
			d.app.panes.showInspection(inspectionTarget{card: cardFiles, item: filepath.Join(d.root, "server/handler.go")})
			d.app.View()
		}, func(tt *ui.Tester) {
			d.tt, d.k.tt = tt, tt
			d.until("the changes", `"invalid order"`)
			d.app.draft.notes.Set(nil)
			d.app.files.look = newDeskLook()
			d.app.panes.close()
			d.k.rest()
			d.app.viewChange(filepath.Join(d.root, "server/handler.go"))
			d.k.rest()
			d.until("the changes", `"invalid order"`)
			scene.does(d)
			d.k.rest()
		})
	}
}
