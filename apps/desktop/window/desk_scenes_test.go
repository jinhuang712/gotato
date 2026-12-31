package window

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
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
			d.until("the other files", "const Port = 8090")
		}},
		{"desk-code", wide, func(d *deskRig) {
			d.k.click("Code")
			d.until("the file", "package server")
		}},
		{"desk-beside", wide, func(d *deskRig) {
			d.comments(16, "Say which field is wrong, so that the shop can fix it.")
			d.app.edge.rest(edgeUsual)
		}},
		{"desk-folds", wide, func(d *deskRig) {
			d.routes()
			d.k.click("Show 7 unchanged lines")
		}},
		{"desk-find", wide, func(d *deskRig) {
			d.routes()
			d.finds("invoice")
		}},
		{"desk-markdown", wide, func(d *deskRig) {
			d.shown("GUIDE.md", deskGuide)
			d.until("the page laid out", "How an order travels")
		}},
		{"desk-picture", wide, func(d *deskRig) {
			d.shown("web/chart.png", chartOf(d.t))
			d.until("the picture", "1,200 × 640")
		}},
		// Nothing that is read comes to the window while it is drawn.
		{"desk-waiting", wide, func(d *deskRig) {
			d.app.previewFile(fileAt(filepath.Join(d.root, "go.mod")), lineAt(1))
			d.tt.Advance(2 * nameWait)
		}},
		{"desk-narrow", narrow, func(*deskRig) {}},
		{"desk-narrow-files", narrow, func(d *deskRig) { d.k.click("Toggle files") }},
	}
}

// routes opens a longer file in which the Agent changed two places.
func (d *deskRig) routes() {
	d.t.Helper()
	path := filepath.Join(d.root, "server/routes.go")
	// The light and the dark picture are of the same conversation.
	if _, err := os.Stat(path); err != nil {
		d.changesRoutes()
	}
	d.app.viewChange(path)
	d.until("the changes", "signedIn")
}

func (d *deskRig) changesRoutes() {
	d.t.Helper()
	const (
		oldCrate, newCrate     = `mux.HandleFunc("PUT /crates/{id}", updateCrate)`, `mux.HandleFunc("PATCH /crates/{id}", updateCrate)`
		oldInvoice, newInvoice = `mux.HandleFunc("GET /invoices/{id}", showInvoice)`, `mux.HandleFunc("GET /invoices/{id}", signedIn(showInvoice))`
	)
	var text strings.Builder
	text.WriteString("package server\n\nimport \"net/http\"\n\n// routes are the paths the harbor answers.\nfunc routes() http.Handler {\n\tmux := http.NewServeMux()\n")
	for _, name := range []string{"Berth", "Carrier", "Crane", "Crate", "Dock", "Gate", "Invoice", "Order", "Ship", "Shop"} {
		path := "/" + strings.ToLower(name) + "s"
		for _, does := range [][2]string{{"GET ", "list"}, {"POST ", "create"}, {"GET ", "show"}, {"PUT ", "update"}, {"DELETE ", "delete"}} {
			at, plural := path+"/{id}", ""
			if does[1] == "list" || does[1] == "create" {
				at = path
			}
			if does[1] == "list" {
				plural = "s"
			}
			text.WriteString("\tmux.HandleFunc(\"" + does[0] + at + "\", " + does[1] + name + plural + ")\n")
		}
	}
	text.WriteString("\treturn mux\n}\n")
	path := writeVersion(d.t, d.root, "server/routes.go", strings.NewReplacer(oldCrate, newCrate, oldInvoice, newInvoice).Replace(text.String()))
	for _, edit := range [][2]string{{oldCrate, newCrate}, {oldInvoice, newInvoice}} {
		d.k.changeCall(contract.ToolEdit, contract.EditArgs{Path: path, OldText: edit[0], NewText: edit[1]}, map[string]string{contract.MetaPath: path, contract.MetaAdded: "1", contract.MetaRemoved: "1"})
	}
	d.k.rest()
}

// chartOf is a picture of some bars.
func chartOf(t *testing.T) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1200, 640))
	draw.Draw(img, img.Rect, image.White, image.Point{}, draw.Src)
	for i, tall := range []int{180, 260, 220, 340, 300, 430, 480} {
		left := 120 + i*145
		draw.Draw(img, image.Rect(left, 560-tall, left+90, 560), image.NewUniform(teal), image.Point{}, draw.Src)
	}
	draw.Draw(img, image.Rect(80, 560, 1120, 563), image.Black, image.Point{}, draw.Src)
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

const deskGuide = `# Harbor

Harbor takes the orders of a shop and passes them to the warehouse.

## How an order travels

1. The shop sends it to ` + "`/orders`" + `.
2. The server checks it and answers **201**.
3. The warehouse picks it up within a minute.

| Answer | Meaning |
|---|---|
| 201 | The order was taken |
| 400 | A field is wrong |

> An order that was refused is not kept.
`

// shown writes a file into the folder and opens it.
func (d *deskRig) shown(name, text string) {
	d.app.previewFile(fileAt(writeVersion(d.t, d.root, name, text)), lineRange{})
	d.k.rest()
}

// The page as a person sees it.
func TestSnapshotDesk(t *testing.T) {
	for _, scene := range deskScenes() {
		scene.draw(t)
	}
}

// draw draws the scene in light and dark.
func (scene deskScene) draw(t *testing.T) {
	t.Helper()
	d := newDeskRig(t)
	d.app.opener.open = func(string) {}
	snapEach(t, scene.name, scene.size, func() {
		d.app.panes.showInspection(inspectionTarget{card: cardFiles, item: filepath.Join(d.root, "server/handler.go")})
		d.app.View()
	}, func(tt *ui.Tester) {
		d.tt, d.k.tt = tt, tt
		tt.SetScale(snapScale)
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
