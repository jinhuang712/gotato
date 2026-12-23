package window

import (
	"image"
	"image/draw"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

func TestSnapshotHeaderMenu(t *testing.T) {
	a, _ := sampleConversation(t, nil)
	a.cfg.SaveFile = func(string, []byte) {}
	a.moreOpen.Set(true)
	snap(t, "header-menu", snapWidth, snapHeight, a.View)
}

func TestSnapshotRenaming(t *testing.T) {
	a, _ := sampleConversation(t, nil)
	a.rename.start(renameTarget{id: "s3"})
	snap(t, "renaming", snapWidth, snapHeight, a.View)
}

func TestSnapshotFind(t *testing.T) {
	a, _ := sampleConversation(t, nil)
	a.find.open.Set(true)
	a.find.query.Set("chat.go")
	a.find.at.Set(1)
	a.find.moves.Set(1)
	snap(t, "find", snapWidth, snapHeight, a.View)
	a, _ = sampleConversation(t, nil)
	a.find.open.Set(true)
	a.find.query.Set("chat.go")
	a.find.moves.Set(1)
	snap(t, "find-message", snapWidth, snapHeight, a.View)
}

func TestSnapshotAttached(t *testing.T) {
	a := sampleApp()
	a.cfg.PickFiles = func(string) []string { return nil }
	picture := image.NewRGBA(image.Rect(0, 0, 16, 10))
	draw.Draw(picture, picture.Bounds(), image.NewUniform(teal), image.Point{}, draw.Src)
	a.thumbs.made["shot"] = ui.NewSignalFunc(ui.ImageSource(ui.NewBitmap(picture)), nil)
	a.handing.files.Set(map[string]handed{
		"Image #1":  {Attachment: contract.Attachment{Label: "Image #1"}, key: "shot"},
		"File #2":   {Attachment: contract.Attachment{Label: "File #2", Path: "/Users/sam/rent-notes.md"}, key: "notes"},
		"Folder #3": {Attachment: contract.Attachment{Label: "Folder #3", Path: "/Users/sam/Receipts"}, key: "receipts"},
	})
	a.handing.lit.Set("File #2")
	a.draft.write(written("Does [Image #1] match my [File #2]? The rest is in [Folder #3].", a.handing.files.Peek()))
	snap(t, "attached", snapWidth, snapHeight, a.View)
}

// A selection is copied one paragraph to a line, only the part selected.
func TestSelectedText(t *testing.T) {
	parts := []ui.SelectedText{{Text: "The window now draws.", Start: 4, End: 10}, {Text: "Second", Start: 0, End: 6}}
	if got := selectedText(parts); got != "window\nSecond" {
		t.Errorf("got %q", got)
	}
}
