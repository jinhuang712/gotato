package window

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/internal/testkit"
)

// deskRig is a conversation in a folder on disk, in which the Agent changed two files,
// made one and read two, with the page of the files open.
type deskRig struct {
	*cardRig

	k    *talk
	root string
}

const (
	deskBefore = `package server

import (
	"encoding/json"
	"net/http"
)

// Order is one order of a shop.
type Order struct {
	ID    string
	Items []string
}

func handleOrder(w http.ResponseWriter, r *http.Request) {
	var order Order
	json.NewDecoder(r.Body).Decode(&order)
	save(order)
	w.WriteHeader(http.StatusOK)
}

func handleHealth(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
}
`
	deskOld = `	json.NewDecoder(r.Body).Decode(&order)
	save(order)
	w.WriteHeader(http.StatusOK)
`
	deskNew = `	if err := json.NewDecoder(r.Body).Decode(&order); err != nil {
		http.Error(w, "invalid order", http.StatusBadRequest)
		return
	}
	save(order)
	w.WriteHeader(http.StatusCreated)
`
)

func newDeskRig(t *testing.T) *deskRig {
	t.Helper()
	root := filepath.Join(t.TempDir(), "harbor")
	put := func(name, text string) string {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	handler := put("server/handler.go", strings.Replace(deskBefore, deskOld, deskNew, 1))
	config := put("config.go", "package harbor\n\n// Port is where the server listens.\nconst Port = 8090\n")
	made := put("server/handler_test.go", "package server\n\nimport \"testing\"\n\nfunc TestInvalidOrder(t *testing.T) {}\n")
	readme := put("README.md", "# Harbor\n\nTakes the orders of a shop.\n")
	put("go.mod", "module harbor\n")
	put("web/index.html", "<h1>Harbor</h1>\n")

	r, k := filesRig(t)
	k.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "Reject orders that do not parse", Workspace: root}})
	k.changeCall(contract.ToolRead, contract.ReadArgs{Path: readme}, map[string]string{contract.MetaPath: readme})
	k.changeCall(contract.ToolEdit, contract.EditArgs{Path: handler, OldText: deskOld, NewText: deskNew}, map[string]string{contract.MetaPath: handler, contract.MetaAdded: "5", contract.MetaRemoved: "2"})
	k.changeCall(contract.ToolWrite, contract.WriteArgs{Path: made, Content: "package server\n\nimport \"testing\"\n\nfunc TestInvalidOrder(t *testing.T) {}\n"}, map[string]string{contract.MetaPath: made, contract.MetaAdded: "5", contract.MetaCreated: "true"})
	k.changeCall(contract.ToolEdit, contract.EditArgs{Path: config, OldText: "8080", NewText: "8090"}, map[string]string{contract.MetaPath: config, contract.MetaAdded: "1", contract.MetaRemoved: "1"})
	k.rest()
	d := &deskRig{r, k, root}
	k.app.viewChange(handler)
	k.rest()
	d.until("the changes", `"invalid order"`)
	d.until("the folder", "web")
	k.until("the folder of the open file", func() bool {
		_, shown := d.tt.Find("handler.go, file")
		return shown
	})
	return d
}

// until waits for a text of the page that is read away from the UI thread.
func (d *deskRig) until(what, text string) {
	d.t.Helper()
	d.k.until(what, func() bool { return strings.Contains(strings.Join(d.tt.Texts(), "\n"), text) })
}

// comments writes a comment on a line of the new side, by its number, and adds it.
func (d *deskRig) comments(line int, text string) {
	d.t.Helper()
	name := "Comment on line " + strconv.Itoa(line)
	d.tt.MoveTo(d.mustFind(name).Center())
	d.k.rest()
	d.k.click(name)
	d.tt.Type(text)
	d.tt.Key(0, ui.KeyEnter)
	d.k.rest()
}

// The page shows what the Agent did to a file as it goes on, in the rows its calls
// recorded where the file cannot be read, and says so for a deletion, of which nothing
// was recorded.
func TestTheChangesOfAFileThatIsNotThere(t *testing.T) {
	const first, second = workFolder + "/main.go", workFolder + "/doc.go"
	r, k := filesRig(t, timeline.FileChange{Path: workFolder + "/old.go", Deleted: true})
	d := &deskRig{r, k, workFolder}
	edit := func(before, after string) {
		k.changeCall(contract.ToolEdit, contract.EditArgs{Path: first, OldText: before, NewText: after},
			map[string]string{contract.MetaPath: first, contract.MetaAdded: "1", contract.MetaRemoved: "1"})
	}
	k.changeCall(contract.ToolWrite, contract.WriteArgs{Path: workFolder + "/config", Content: "whole file"}, map[string]string{contract.MetaPath: workFolder + "/config", contract.MetaAdded: "1"})
	edit("old text", "new text")
	k.changeCall(contract.ToolWrite, contract.WriteArgs{Path: second, Content: "package doc\n"}, map[string]string{contract.MetaPath: second, contract.MetaAdded: "1", contract.MetaCreated: "true"})
	k.rest()
	r.putFiles(placeSidebar, cardSmall)
	k.click("Files card")
	d.until("the first file with a recorded edit", "new text")
	r.saysAll("old text")
	r.saysNone("package doc")
	edit("new text", "final text")
	k.rest()
	d.until("the next edit", "final text")
	r.saysAll("old text")
	k.click("doc.go, new")
	d.until("the new file", "package doc")
	r.saysNone("final text")
	k.click("old.go, deleted")
	d.until("the deletion", noRecordedText)
	r.saysNone("package doc")
	r.tt.Key(0, ui.KeyEscape)
	k.rest()
	r.saysNone("Collapse to card")
}

// Compare with HEAD shows what stands in the working tree, also what the conversation
// did not do, and says so where there is no HEAD.
func TestCompareWithHEAD(t *testing.T) {
	d := newDeskRig(t)
	d.k.click("Compare with HEAD")
	d.until("a folder with no revision", "No local HEAD comparison available")
	d.k.click("Session edits")
	d.until("the session's edits", `"invalid order"`)

	git := testGit(t, d.root)
	git("init", "-q")
	git("add", ".")
	git("-c", "user.name=Test", "-c", "user.email=test@example.org", "commit", "-qm", "base")
	writeVersion(t, d.root, "go.mod", "module port\n")
	d.k.click("go.mod, file")
	d.until("the file", "module port")
	d.saysNone("module harbor")
	d.k.click("Compare with HEAD")
	d.until("the revision", "module harbor")
	d.saysAll("module port")
	d.k.click("Session edits")
	d.until("the file", "module port")
	d.k.until("the comparison goes", func() bool { return !d.shows("module harbor") })

	// The answer of a comparison that nobody looks at any more changes nothing.
	d.k.click("handler.go, changed")
	d.until("the session's edits", `"invalid order"`)
	for len(d.k.posts) > 0 {
		(<-d.k.posts)()
	}
	d.k.click("Compare with HEAD")
	d.k.click("Session edits")
	testkit.Eventually(t, "both answers", func() bool { return len(d.k.posts) >= 2 })
	d.k.until("both are taken", func() bool { return len(d.k.posts) == 0 })
	d.saysAll("Comment on old line 18")
}

// The page of a conversation with no files opens empty, and takes the first change.
func TestTheFirstChangeWhileThePageIsOpen(t *testing.T) {
	r, k := filesRig(t)
	d := &deskRig{r, k, workFolder}
	r.app.panes.showInspection(inspectionTarget{card: cardFiles})
	k.rest()
	r.saysAll("Pick a file to read it")
	const path = workFolder + "/hello.txt"
	k.changeCall(contract.ToolWrite, contract.WriteArgs{Path: path, Content: "hello"}, map[string]string{contract.MetaPath: path, contract.MetaAdded: "1", contract.MetaCreated: "true"})
	k.rest()
	d.until("the first change", "New file")
	r.saysAll("hello")
	r.saysNone("Pick a file to read it")
}

// chosen is the choice of a control that shows as on.
func (d *deskRig) chosen(names ...string) string {
	d.t.Helper()
	for _, name := range names {
		if info, ok := d.tt.AccessNamed(name); ok && info.Checked {
			return name
		}
	}
	return ""
}

// wantWay fails unless the control says that the file shows in a way.
func (d *deskRig) wantWay(when, way string) {
	d.t.Helper()
	if got := d.chosen("Preview", "Code", "Inline", "Side by side"); got != way {
		d.t.Errorf("%s the file shows as %q, want %q", when, got, way)
	}
}

// The way the person picks holds for the next file and the next page. A file that did
// not change has its code alone, and gives the way back with the next one that did.
func TestTheWaysToLookAtAFile(t *testing.T) {
	d := newDeskRig(t)
	d.wantWay("at first", "Inline")
	d.saysNone("package server")
	d.k.click("Side by side")
	d.wantWay("after a click", "Side by side")
	d.k.click("go.mod, file")
	d.until("the code", "module harbor")
	d.wantWay("with nothing to compare", "Code")
	d.k.click("config.go, changed")
	d.until("the change", "const Port = 8080")
	d.wantWay("for the next changed file", "Side by side")
	d.k.click("Code")
	d.until("the whole file", "// Port is where the server listens.")
	d.k.until("the change goes", func() bool { return !d.shows("const Port = 8080") })
	d.tt.Key(0, ui.KeyEscape)
	d.k.rest()
	d.app.viewChange(filepath.Join(d.root, "server/handler.go"))
	d.until("the whole file", "package server")
	d.wantWay("on the next page", "Code")
}

// All files shows every change in one list, and a click on a file goes to it. A file
// that did not change shows alone.
func TestAllFilesInOneList(t *testing.T) {
	d := newDeskRig(t)
	d.tt.Resize(1280, 1000)
	d.k.click("All files")
	d.k.until("every file", func() bool { return d.shows("const Port = 8080") && d.shows("func TestInvalidOrder(t *testing.T) {}") })
	d.saysAll("Files", "save(order)", "func TestInvalidOrder(t *testing.T) {}")
	d.tt.Resize(1280, 420)
	d.k.rest()
	d.saysNone("const Port = 8080")
	d.k.click("config.go, changed")
	d.saysAll("const Port = 8080")
	d.k.click("README.md, read")
	d.until("the file alone", "Takes the orders of a shop.")
	d.saysNone("const Port = 8080")
	d.saysNone("One file", "All files")
	d.k.click("config.go, changed")
	d.until("every file again", "func TestInvalidOrder(t *testing.T) {}")
	d.saysAll("const Port = 8080")
}

// Two columns and the margin need room: a narrow page takes neither, and gives both
// back with the room. The files take the place of the open one there. Where comments
// stand is a question once there is one.
func TestAPageWithLittleRoom(t *testing.T) {
	d := newDeskRig(t)
	d.tt.Resize(1400, 860)
	d.k.rest()
	d.saysNone("In margin")
	d.comments(16, "Say which field is wrong.")
	d.k.click("Side by side")
	d.k.click("In margin")
	d.tt.Resize(600, 640)
	d.k.rest()
	d.wantWay("in a narrow page", "Inline")
	if got := d.chosen("Below line", "In margin"); got != "Below line" {
		t.Errorf("in a narrow page comments stand %q", got)
	}
	d.saysNone("Changed")
	d.k.click("Toggle files")
	d.saysAll("Changed", "web")
	d.saysNone(`"invalid order"`)
	d.tt.Key(0, ui.KeyEscape)
	d.k.rest()
	d.saysNone("Changed")
	d.saysAll("Collapse to card")
	d.k.click("Toggle files")
	d.k.click("config.go, changed")
	d.until("the picked file", "const Port = 8080")
	d.saysNone("Changed")
	d.tt.Resize(1400, 860)
	d.k.rest()
	d.wantWay("with the room back", "Side by side")
	if got := d.chosen("Below line", "In margin"); got != "In margin" {
		t.Errorf("with the room back comments stand %q", got)
	}
}

// A change that comes while a file shows as its code marks the new lines.
func TestTheCodeFollowsTheConversation(t *testing.T) {
	d := newDeskRig(t)
	path := filepath.Join(d.root, "config.go")
	d.app.viewCode(path, lineRange{})
	d.until("the code", "const Port = 8090")
	writeVersion(t, d.root, "config.go", "package harbor\n\n// Port is where the server listens.\nconst Port = 9000\n")
	d.k.changeCall(contract.ToolEdit, contract.EditArgs{Path: path, OldText: "8090", NewText: "9000"}, map[string]string{contract.MetaPath: path, contract.MetaAdded: "1", contract.MetaRemoved: "1"})
	d.k.rest()
	d.until("the new code", "const Port = 9000")
	d.saysNone("const Port = 8090")
	d.wantWay("a file asked for as code", "Code")
}
