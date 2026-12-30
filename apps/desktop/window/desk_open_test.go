package window

import (
	"path/filepath"
	"testing"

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
	d.saysAll("Folder")
	d.wantWay("a line that was asked for", "Code")
	d.k.click("Inline")
	d.until("the change", "Comment on old line 18")
}

// A file outside the conversation's folder shows alone, and what is no text opens in
// the app the system picks for it.
func TestAFileOutsideTheFolder(t *testing.T) {
	d := newDeskRig(t)
	d.app.panes.close()
	d.k.rest()
	other := writeVersion(t, t.TempDir(), "other.go", "package other\n")
	d.app.previewFile(fileAt(other), 0)
	d.until("the file", "package other")
	d.saysNone("Folder", "Toggle files")
	var opened []string
	d.app.opener.open = func(path string) { opened = append(opened, path) }
	picture := filepath.Join(d.root, "shot.png")
	d.app.viewChange(picture)
	if len(opened) != 1 || opened[0] != picture {
		t.Errorf("a picture opened %q", opened)
	}
}
