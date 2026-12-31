package window

import (
	"context"
	"image"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// Every way in opens the page at the file: a tool call that changed it at the change,
// one that read it at the first line it read, a row of the card and a name in a reply.
func TestEveryWayToAFile(t *testing.T) {
	d := newDeskRig(t)
	handler, readme := filepath.Join(d.root, "server/handler.go"), filepath.Join(d.root, "README.md")
	calls := d.app.convs.currentPeek().live.Peek().Items()
	open := func(tool, path, lines string) {
		t.Helper()
		for _, it := range calls {
			if it.Tool != nil && it.Tool.ToolID == tool && it.Tool.Metadata[contract.MetaPath] == path {
				call := *it.Tool
				call.Metadata = map[string]string{contract.MetaPath: path, contract.MetaLines: lines}
				d.app.viewToolFile(d.app.convs.currentPeek(), &call)
				d.k.rest()
				return
			}
		}
		t.Fatalf("no call of %s on %s", tool, path)
	}
	open(contract.ToolEdit, handler, "")
	d.until("the change", "Comment on old line 18")
	open(contract.ToolRead, readme, "3-3")
	d.until("the lines read", "Takes the orders of a shop.")
	if _, ok := d.tt.AccessNamed("Line 3"); !ok {
		t.Error("the first line read has no mark")
	}
	open(contract.ToolRead, readme, "1-3")
	d.until("the lines read", "Takes the orders of a shop.")
	if _, ok := d.tt.AccessNamed("Line 1"); ok {
		t.Error("the first line of a file is marked")
	}
	d.app.previewFile(fileAt(handler), lineAt(21))
	d.until("the line", "Line 21")
	d.until("the tree", "web")
	d.wantWay("a line that was asked for", "Code")
	d.k.click("Inline")
	d.until("the change", "Comment on old line 18")
}

// A press on a file that a reply names opens the page at the file, and at the line it
// names. Escape gives the conversation back where it was, and with the page drawn aside
// the next press changes the file in its place. A name with no file is no link.
func TestTheFilesThatAReplyNames(t *testing.T) {
	d := newDeskRig(t)
	d.app.panes.close()
	filler := strings.Repeat("A sentence that fills the reply.\n\n", 24)
	writeVersion(t, d.root, "server/routes.go", "package server\n\n"+strings.Repeat("// A line of the routes.\n", 180))
	d.k.answers(filler + "The check is in `server/handler.go:17`, the routes end at server/routes.go:150-152, and server/gone.go was removed.\n\n" + filler)
	d.k.rest()
	link := func(name string) ui.Rect {
		at, _ := d.tt.AccessByRole(ui.RoleLink, name)
		return at.Bounds
	}
	// The middle of the window is clear of what floats over the conversation.
	toMiddle := func(name string) ui.Rect {
		for range 80 {
			at := link(name)
			if !at.Empty() && at.Y >= 200 && at.Y < 400 {
				break
			}
			step := float32(40)
			if !at.Empty() && at.Y < 200 {
				step = -step
			}
			d.tt.Scroll(ui.Point{X: 400, Y: 300}, 0, step)
			d.k.rest()
		}
		return link(name)
	}
	before := toMiddle("handler.go" + chipGlue + lineMark + "17")
	if before.Empty() || !link("gone.go").Empty() {
		t.Fatalf("the links are %v and %v", before, link("gone.go"))
	}
	d.tt.ClickAt(before.Center())
	d.until("the file", `"invalid order"`)
	d.until("the line", "Line 17")
	d.wantWay("a line that a reply names", "Code")
	d.tt.Key(0, ui.KeyEscape)
	settle(d.tt)
	if got := link("handler.go" + chipGlue + lineMark + "17"); d.app.panes.shown() != paneBody || got != before {
		t.Errorf("after Escape the link is at %v, want %v", got, before)
	}
	d.app.edge.rest(edgeUsual)
	d.tt.ClickAt(toMiddle("handler.go" + chipGlue + lineMark + "17").Center())
	d.until("the file", `"invalid order"`)
	d.k.rest()
	d.tt.ClickAt(toMiddle("routes.go" + chipGlue + lineMark + "150" + lineTo + "152").Center())
	d.until("the next file", "A line of the routes.")
	for _, line := range []string{"Line 150", "Line 151", "Line 152"} {
		d.until("its lines", line)
	}
	if _, ok := d.tt.AccessNamed("Line 153"); ok {
		t.Error("a line that the reply does not name is marked")
	}
	if link("handler.go" + chipGlue + lineMark + "17").Empty() {
		t.Error("the conversation is gone beside the page")
	}
}

// A file that the Agent changed and a reply names without a line opens at what changed,
// the way the person looks at changes. One that the Agent made has nothing before it to
// compare with and shows as it reads, and one that did not change shows as code.
func TestAChangedFileThatAReplyNames(t *testing.T) {
	d := newDeskRig(t)
	guide := writeVersion(t, d.root, "GUIDE.md", deskGuide)
	d.k.changeCall(contract.ToolWrite, contract.WriteArgs{Path: guide, Content: deskGuide}, map[string]string{contract.MetaPath: guide, contract.MetaAdded: "17", contract.MetaCreated: "true"})
	d.k.answers("I changed server/handler.go, added server/handler_test.go and GUIDE.md, and left go.mod alone.")
	for _, c := range []struct{ name, shows, way string }{
		{"handler.go", "Comment on old line 18", "Inline"},
		{"handler_test.go", "func TestInvalidOrder(t *testing.T) {}", "Code"},
		{"GUIDE.md", "How an order travels", "Preview"},
		{"go.mod", "module harbor", "Code"},
	} {
		d.app.panes.close()
		d.k.rest()
		at, ok := d.tt.AccessByRole(ui.RoleLink, c.name)
		if !ok {
			t.Fatalf("%s is no link: %q", c.name, d.tt.Texts())
		}
		d.tt.ClickAt(at.Bounds.Center())
		d.until("the file", c.shows)
		d.wantWay(c.name, c.way)
	}
	d.app.panes.close()
	d.app.files.look.way.Set(wayCode)
	d.app.previewFile(fileAt(filepath.Join(d.root, "server/handler.go")), lineRange{})
	d.until("the file", `"invalid order"`)
	d.wantWay("for a person who picked Code", "Code")
}

// A file outside the conversation's folder shows alone.
func TestAFileOutsideTheFolder(t *testing.T) {
	d := newDeskRig(t)
	d.app.panes.close()
	d.k.rest()
	other := writeVersion(t, t.TempDir(), "other.go", "package other\n")
	d.app.previewFile(fileAt(other), lineRange{})
	d.until("the file", "package other")
	d.saysNone("web", "Toggle files")
}

// A picture shows on the page with its size, and none of the controls over a text. An
// office document opens in its app from a card, and from the tree the system draws its
// first page.
func TestFilesThatAreNoText(t *testing.T) {
	d := newDeskRig(t)
	var opened []string
	d.app.opener.open = func(path string) { opened = append(opened, path) }
	d.app.cfg.Preview = func(context.Context, string, int) (image.Image, error) {
		return image.NewRGBA(image.Rect(0, 0, 60, 80)), nil
	}
	d.app.thumbs.preview = d.app.cfg.Preview
	texts := []string{"Code", "Inline", "All files", "Compare with HEAD"}
	picture := writeVersion(t, d.root, "shot.png", string(pngOf(t, 1200, 300, teal)))
	d.app.previewFile(fileAt(picture), lineRange{})
	d.until("the size of the picture", "1,200 × 300")
	d.until("the tree", "shot.png, file")
	d.saysAll("Toggle files", "web", "Actual size")
	d.saysNone(texts...)
	report := writeVersion(t, d.root, "report.docx", "x")
	d.app.viewChange(report)
	d.until("the picture stays", "1,200 × 300")
	if !slices.Equal(opened, []string{report}) {
		t.Errorf("the system opened %q", opened)
	}
	d.app.panes.close()
	d.app.viewCode(picture, lineRange{})
	d.until("the new file in the tree", "report.docx, file")
	d.k.click("report.docx, file")
	d.until("the first page", "First page")
	d.saysNone(texts...)
	d.k.click("Open in default app")
	d.k.until("the app", func() bool { return len(opened) == 2 })
	d.k.click("handler.go, changed")
	d.until("the change", "Comment on old line 18")
	d.saysAll(texts...)
	d.saysNone("First page", "Open in default app")
}

// A tip says what the page does not show: the path of a file from the home folder, the
// name of a choice that has its icon alone, and why one is not to be had.
func TestTipsOfTheFilesPage(t *testing.T) {
	d := newDeskRig(t)
	d.app.cfg.Home = filepath.Dir(d.root)
	d.app.panes.close()
	d.k.rest()
	d.app.viewChange(filepath.Join(d.root, "server/handler.go"))
	d.until("the change", "Comment on old line 18")
	for on, want := range map[string]string{"config.go, changed": "~/harbor/config.go", "Inline": "", "All files": "All files"} {
		if says, _ := tipOn(t, d.tt, on); says != want {
			t.Errorf("the tip of %q says %q, want %q", on, says, want)
		}
	}
	d.app.edge.rest(edgeUsual)
	for _, c := range []struct {
		width    float32
		on, want string
	}{{1100, "Side by side", offNarrow}, {900, "Inline", "Inline"}} {
		d.tt.Resize(c.width, 860)
		d.tt.MoveTo(ui.Point{X: 1, Y: 1})
		d.k.rest()
		if says, _ := tipOn(t, d.tt, c.on); says != c.want {
			t.Errorf("in a window %v wide the tip of %q says %q, want %q", c.width, c.on, says, c.want)
		}
	}
}
