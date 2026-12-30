package window

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The files beside the open one are those that changed, those only read, and the tree
// of the folder, each with what a click and its menu do.
func TestTheFilesBesideTheOpenOne(t *testing.T) {
	d := newDeskRig(t)
	d.saysAll("Changed", "3", "+11", "\u22123", "Read", "1", "Folder", "harbor")
	order := []string{"handler.go, changed", "handler_test.go, new", "config.go, changed", "README.md, read", "server", "handler.go, file", "handler_test.go, file", "web", "config.go, file", "go.mod, file", "README.md, file"}
	at := float32(0)
	for _, name := range order {
		box := d.mustFind(name)
		if box.Y <= at || box.H != fileLineTall {
			t.Errorf("%s stands at %v, under %v", name, box, at)
		}
		at = box.Y
	}
	if err := d.tt.RightClick("README.md, read"); err != nil {
		t.Fatal(err)
	}
	d.k.rest()
	d.saysAll("Copy path")
	d.saysNone("View diff", "Medium")
	d.k.click("Copy path")
	if got, want := d.tt.Clipboard(), filepath.Join(d.root, "README.md"); got != want {
		t.Errorf("copied %q, want %q", got, want)
	}
}

// A folder of the tree opens and closes with a click, and a file in it shows its code.
func TestAFileOfTheTree(t *testing.T) {
	d := newDeskRig(t)
	d.saysNone("index.html")
	d.k.click("web")
	d.k.until("the folder", func() bool { return d.shows("index.html") })
	d.k.click("index.html, file")
	d.until("its code", "<h1>Harbor</h1>")
	d.wantWay("a file that did not change", "Code")
	d.k.click("web")
	d.saysNone("index.html, file")
}

// Two files of one name show their folders, and one that is alone does not.
func TestFilesOfOneNameShowTheirFolders(t *testing.T) {
	d := newDeskRig(t)
	add := func(name string) {
		path := filepath.Join(d.root, name)
		d.k.changeCall(contract.ToolWrite, contract.WriteArgs{Path: path, Content: "package web\n"}, map[string]string{contract.MetaPath: path, contract.MetaAdded: "1", contract.MetaCreated: "true"})
		d.k.rest()
	}
	add("web/page.go")
	d.saysAll("page.go, new")
	d.saysNone("harbor/web")
	add("web/config.go")
	d.saysAll("config.go, new", "harbor/web")
}

// The files give their room to the open one, and stay away on the next page.
func TestTheFilesHide(t *testing.T) {
	d := newDeskRig(t)
	before := d.mustFind("Comment on line 17").X
	d.k.click("Toggle files")
	d.saysNone("Changed", "Folder")
	if after := d.mustFind("Comment on line 17").X; after >= before {
		t.Errorf("the code starts at %v, and at %v beside the files", after, before)
	}
	d.tt.Key(0, ui.KeyEscape)
	d.k.rest()
	d.app.viewChange(filepath.Join(d.root, "config.go"))
	d.until("the next page", "const Port = 8080")
	d.saysNone("Changed")
}

// A page of Markdown shows laid out, and as it is written with Code and at
// a line.
func TestMarkdownOnThePage(t *testing.T) {
	d := newDeskRig(t)
	written, laidOut := func() bool { return d.shows("# Harbor") }, func() bool { return !d.shows("# Harbor") && d.shows("Takes the orders of a shop.") }
	d.k.click("README.md, read")
	d.k.until("the page laid out", laidOut)
	d.wantWay("a page of Markdown", "Preview")
	d.k.click("Code")
	d.k.until("the source", written)
	d.wantWay("its source", "Code")
	d.k.click("Preview")
	d.k.until("the page laid out again", laidOut)
	d.k.click("go.mod, file")
	d.until("the next file", "module harbor")
	d.saysNone("Preview")
	d.app.viewCode(filepath.Join(d.root, "README.md"), 3)
	d.k.until("the line in the source", written)
	d.saysAll("Line 3")
	notes := filepath.Join(d.root, "NOTES.md")
	d.k.changeCall(contract.ToolWrite, contract.WriteArgs{Path: notes, Content: "# Notes\n"}, map[string]string{contract.MetaPath: writeVersion(t, d.root, "NOTES.md", "# Notes\n"), contract.MetaAdded: "1", contract.MetaCreated: "true"})
	d.k.rest()
	d.k.click("NOTES.md, new")
	d.until("what changed", "# Notes")
	d.wantWay("a page that changed, after the source of another", "Inline")
	d.k.click("Preview")
	d.k.until("the changed page laid out", func() bool { return !d.shows("# Notes") && d.shows("Notes") })
	d.wantWay("a changed page as it reads", "Preview")
	d.k.click("Code")
	d.until("its source", "# Notes")
	d.wantWay("the source of a changed page", "Code")
}
