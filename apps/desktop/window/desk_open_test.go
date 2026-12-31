package window

import (
	"context"
	"image"
	"path/filepath"
	"slices"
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
	d.app.previewFile(fileAt(handler), 21)
	d.until("the line", "Line 21")
	d.until("the tree", "web")
	d.wantWay("a line that was asked for", "Code")
	d.k.click("Inline")
	d.until("the change", "Comment on old line 18")
}

// A file outside the conversation's folder shows alone.
func TestAFileOutsideTheFolder(t *testing.T) {
	d := newDeskRig(t)
	d.app.panes.close()
	d.k.rest()
	other := writeVersion(t, t.TempDir(), "other.go", "package other\n")
	d.app.previewFile(fileAt(other), 0)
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
	d.app.previewFile(fileAt(picture), 0)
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
	d.app.viewCode(picture, 0)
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
