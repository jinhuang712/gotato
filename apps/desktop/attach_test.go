package desktop_test

import (
	"bytes"
	"image"
	"image/png"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
)

// leaseMessage is the message of TestAPersonHandsOverAnImageAndAFile as the model
// reads it, with the paths of its two files.
var leaseMessage = regexp.MustCompile(`^请核对\[Image #1\]和\[File #2\]的金额。\n\n\[Image #1\]: (.+) \(.+\)\n\[File #2\]: (.+) \(.+\)\n?$`)

// composes writes word through an input method that spells it as spelled. Enter
// belongs to the input method until the word stands.
func (d *day) composes(spelled, word string) {
	d.t.Helper()
	client := d.tt.TextInputState().Client
	client.SetMarkedText(nil, spelled, ui.TextInputRange{Start: len(spelled), End: len(spelled)})
	before, _ := client.MarkedRange()
	d.tt.Key(0, ui.KeyEnter)
	d.tt.Frame()
	after, marked := client.MarkedRange()
	if left, _ := client.TextForRange(after); !marked || after != before || left != spelled {
		d.t.Fatalf("Enter left %q marked at %v, want %s at %v", left, after, spelled, before)
	}
	client.ReplaceText(nil, word)
}

// A person pastes a screenshot, drops a file and finishes the sentence
// through an input method. Enter picks a candidate before it sends the
// message. A fork keeps both files after the original conversation is deleted.
func TestAPersonHandsOverAnImageAndAFile(t *testing.T) {
	d, _ := newDay(t)
	d.write("lease.txt", "The rent is 1,450.")
	var shot bytes.Buffer
	if err := png.Encode(&shot, image.NewRGBA(image.Rect(0, 0, 60, 30))); err != nil {
		t.Fatal(err)
	}
	d.tt.Type("请核对")
	d.tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, shot.Bytes()))))
	if !d.tt.Command("paste") {
		t.Fatal("the composer takes no paste")
	}
	d.tt.Type("和")
	lease := filepath.Join(d.workspace, "lease.txt")
	if !d.tt.DropFiles(ui.Point{X: 600, Y: 200}, lease) {
		t.Fatal("the conversation takes no files")
	}
	d.tt.Type("的")
	d.composes("jine", "金额")
	d.say("。", 0, ui.KeyEnter)

	// Ask the same question in both conversations. Read the two files from
	// the paths the model actually received.
	checkLease := func(reply string) string {
		t.Helper()
		call := d.asked()
		text := testkit.UserText(call.ModelRequest)
		read := leaseMessage.FindStringSubmatch(text)
		if len(read) == 0 || read[2] != lease {
			t.Fatalf("the model received %q", text)
		}
		picture := read[1]
		call.wantHolds(t, "PNG image, 60×30 pixels", lease+" (TXT file, 18 bytes)")
		call.reply <- testkit.ToolCalls(
			toolCall(t, "picture", contract.ToolView, contract.ViewArgs{Path: picture}),
			toolCall(t, "lease", contract.ToolRead, contract.ReadArgs{Path: lease}),
		)
		result := d.asked()
		result.wantHolds(t, picture+": PNG, 60×30 pixels", "The rent is 1,450.")
		// Check the labels on the tool rows before the reply folds them away.
		d.until("Viewed\nImage 1", "Read\nFile 2", "Image 1, pasted", "File 2, lease.txt")
		if d.shows(filepath.Base(picture)) {
			t.Errorf("the window shows the stored image name: %q", d.tt.Texts())
		}
		result.reply <- testkit.Text(reply)
		d.until(reply)
		d.over()
		return picture
	}
	picture := checkLease("They match.")

	d.under("lease.txt", "Fork from here")
	const title = "请核对Image 1和File 2的金额。"
	d.opened(title + " (fork)")
	d.deletes(title)
	d.tt.Key(0, ui.KeyEnter)
	if again := checkLease("They still match."); again != picture {
		t.Errorf("the fork got %q instead of %q", again, picture)
	}
}
