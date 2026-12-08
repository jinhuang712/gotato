package desktop_test

import (
	"bytes"
	"image"
	"image/png"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// handed returns the files of the last message of the person's that the model
// is sent.
func (c modelCall) handed(t *testing.T) []contract.Attachment {
	t.Helper()
	var files []contract.Attachment
	for _, m := range c.Messages {
		if m.Role == models.RoleUser {
			_, files = contract.SplitAttachments(models.TextOf(m))
		}
	}
	return files
}

// views replies with a call of view on path.
func (c modelCall) views(t *testing.T, id, path string) {
	t.Helper()
	c.reply <- testkit.ToolCalls(toolCall(t, id, contract.ToolView, contract.ViewArgs{Path: path}))
}

// A person pastes a screenshot into a sentence and drops a file after it. The
// model is sent both as marks with their paths, and opens the screenshot,
// which the window names as the person does. A fork still has it once the first
// conversation is deleted.
func TestAPersonHandsOverAnImageAndAFile(t *testing.T) {
	d, _ := newDay(t)
	d.write("lease.txt", "The rent is 1,450.")
	var shot bytes.Buffer
	if err := png.Encode(&shot, image.NewRGBA(image.Rect(0, 0, 60, 30))); err != nil {
		t.Fatal(err)
	}
	d.tt.Type("Does ")
	d.tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, shot.Bytes()))))
	if !d.tt.Command("paste") {
		t.Fatal("the composer takes no paste")
	}
	d.tt.Type(" match ")
	lease := filepath.Join(d.workspace, "lease.txt")
	if !d.tt.DropFiles(ui.Point{X: 600, Y: 200}, lease) {
		t.Fatal("the conversation takes no files")
	}
	d.say("?", 0, ui.KeyEnter)

	first := d.asked()
	first.wantHolds(t, "Does [Image #1] match [File #2]?", "PNG image, 60×30 pixels", lease+" (TXT file, 18 bytes)")
	files := first.handed(t)
	if len(files) != 2 {
		t.Fatalf("the model is sent the files %+v", files)
	}
	first.views(t, "c1", files[0].Path)
	second := d.asked()
	second.wantHolds(t, files[0].Path+": PNG, 60×30 pixels")
	second.reply <- testkit.Text("They match.")
	d.until("Viewed", "Image #1", "They match.", "lease.txt")
	d.over()
	if d.shows(files[0].Path) {
		t.Errorf("the window shows where the image is kept: %q", d.tt.Texts())
	}

	d.under("Does ", "Fork from here")
	d.opened("Does Image #1 match File #2? (fork)")
	d.deletes("Does Image #1 match File #2?")
	d.tt.Key(0, ui.KeyEnter)
	third := d.asked()
	again := third.handed(t)
	if len(again) != 2 || again[0].Path != files[0].Path {
		t.Fatalf("the fork's model is sent the files %+v", again)
	}
	third.views(t, "c2", again[0].Path)
	fourth := d.asked()
	fourth.wantHolds(t, files[0].Path+": PNG, 60×30 pixels")
	fourth.reply <- testkit.Text("They still match.")
	d.until("They still match.")
}
