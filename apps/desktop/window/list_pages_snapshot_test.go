package window

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// pageSnapshot and narrowSnapshot are the windows a page is drawn in, in
// points.
var (
	pageSnapshot   = image.Pt(1300, 900)
	narrowSnapshot = image.Pt(760, 650)
)

// snapPage draws the page of a card in a window of the given size.
func snapPage(t *testing.T, a *App, name, card string, size image.Point) {
	t.Helper()
	snapEach(t, name, size, func() {
		a.panes.showInspection(inspectionTarget{card: card})
		a.View()
	}, func(tt *ui.Tester) { settle(tt) })
}

func TestSnapshotListPages(t *testing.T) {
	a, _ := usageApp(t)
	snapPage(t, a, "page-sources", cardSources, pageSnapshot)
	snapPage(t, a, "page-extensions", cardExtensions, pageSnapshot)
	snapPage(t, longSources(t, 40).app, "page-sources-long", cardSources, pageSnapshot)
}

func TestSnapshotFilesPage(t *testing.T) {
	r, k := filesRig(t)
	k.reads("README.md", "docs/layout.go", "look.go", "data/invoice.csv", "draft_test.go", "chat.go")
	snapPage(t, r.app, "page-files-reads", cardFiles, pageSnapshot)
	const (
		before = "func (c *chat) leave() {\n\tc.text = \"\"\n\tc.files = nil\n}"
		after  = "func (c *chat) leave() {\n\tc.drafts[c.id] = draft{c.text, c.files}\n\tc.text, c.files = \"\", nil\n}"
	)
	k.changeCall(contract.ToolEdit, contract.EditArgs{Path: workFolder + "/chat.go", OldText: before, NewText: after},
		map[string]string{contract.MetaPath: workFolder + "/chat.go", contract.MetaAdded: "2", contract.MetaRemoved: "2"})
	k.changeCall(contract.ToolWrite, contract.WriteArgs{Path: workFolder + "/draft.go", Content: "package window\n"},
		map[string]string{contract.MetaPath: workFolder + "/draft.go", contract.MetaAdded: "1", contract.MetaCreated: "true"})
	k.changeCall(contract.ToolEdit, contract.EditArgs{Path: workFolder + "/composer.go", OldText: "old", NewText: "new"},
		map[string]string{contract.MetaPath: workFolder + "/composer.go", contract.MetaAdded: "1", contract.MetaRemoved: "1"})
	k.rest()
	snapPage(t, r.app, "page-files", cardFiles, pageSnapshot)
	snapPage(t, r.app, "page-files-narrow", cardFiles, narrowSnapshot)
}
