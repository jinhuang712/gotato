package window

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSnapshotHeaderMenu(t *testing.T) {
	a, _ := sampleConversation(t, nil)
	a.cfg.SaveFile = func(string, []byte) {}
	a.moreOpen.Set(true)
	snap(t, "header-menu", snapWidth, snapHeight, a.View)
}

func TestSnapshotRenaming(t *testing.T) {
	a, _ := sampleConversation(t, nil)
	a.startRename("s3", false)
	snap(t, "renaming", snapWidth, snapHeight, a.View)
}

func TestSnapshotFind(t *testing.T) {
	a, _ := sampleConversation(t, nil)
	a.find.open.Set(true)
	a.find.query.Set("chat.go")
	a.find.at.Set(1)
	a.find.moves.Set(1)
	snap(t, "find", snapWidth, snapHeight, a.View)
}

// A selection is copied one paragraph to a line, only the part selected.
func TestSelectedText(t *testing.T) {
	parts := []ui.SelectedText{{Text: "The window now draws.", Start: 4, End: 10}, {Text: "Second", Start: 0, End: 6}}
	if got := selectedText(parts); got != "window\nSecond" {
		t.Errorf("got %q", got)
	}
}
