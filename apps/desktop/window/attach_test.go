package window

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/models"
)

// pngOf is a PNG of one color.
func pngOf(t *testing.T, width, height int, c color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// The colors of the test images.
var (
	teal = color.RGBA{G: 120, B: 120, A: 255}
	rust = color.RGBA{R: 160, G: 70, A: 255}
)

// paste puts data on the clipboard and pastes it as the Edit menu does.
func (r *rig) paste(data transfer.Data) {
	r.t.Helper()
	r.tt.SetClipboardData(data)
	if !r.tt.Command("paste") {
		r.t.Fatal("the composer takes no paste")
	}
	r.tt.Frame()
}

// pasteImage pastes an image with no text.
func (r *rig) pasteImage(data []byte) {
	r.t.Helper()
	r.paste(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, data))))
}

// wantDraft fails the test when the composer holds another text, as a message
// says it.
func (r *rig) wantDraft(want string) {
	r.t.Helper()
	if got := said(r.app.draft.Peek()); got != want {
		r.t.Fatalf("the composer holds %q, want %q", got, want)
	}
}

// tiles are the labels of the files the composer shows.
func (r *rig) tiles() []string {
	r.t.Helper()
	settle(r.tt)
	var out []string
	for _, f := range namedIn(r.app.draft.Peek(), r.app.handing.files.Peek()) {
		if _, shown := r.tt.AccessNamed("Remove " + f.Plain()); !shown {
			r.t.Errorf("%s is in the text and has no tile", f.Label)
		}
		out = append(out, f.Label)
	}
	return out
}

// carried are the files that a text of the composer carries.
func (r *rig) carried(text string) []contract.Attachment {
	return attachments(namedIn(text, r.app.handing.files.Peek()))
}

// An image pasted into a sentence stands there as its mark, and goes with the
// message. Two images and a file count on from each other.
func TestPastedImagesGoWithTheMessage(t *testing.T) {
	r := newRig(t)
	first, second := pngOf(t, 40, 20, teal), pngOf(t, 20, 40, rust)
	path := filepath.Join(t.TempDir(), "lease.txt")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.tt.Type("Compare")
	r.pasteImage(first)
	r.tt.Type(" with ")
	r.pasteImage(second)
	copied, err := transfer.FileData(path)
	if err != nil {
		t.Fatal(err)
	}
	r.paste(copied)
	r.wantDraft("Compare [Image #1] with [Image #2] [File #3]")
	if got := r.tiles(); !slices.Equal(got, []string{"Image #1", "Image #2", "File #3"}) {
		t.Fatalf("the composer shows %q", got)
	}
	r.tt.Key(0, ui.KeyEnter)
	r.until("the prompt is sent", func() bool { return r.daemon.count(func() int { return len(r.daemon.prompts) }) == 1 })
	if text := r.daemon.prompts[0].Text; text != "Compare [Image #1] with [Image #2] [File #3]" {
		t.Errorf("the message says %q", text)
	}
	files := r.daemon.prompts[0].Attachments
	if len(files) != 3 || !bytes.Equal(files[0].Data, first) || !bytes.Equal(files[1].Data, second) || files[2].Path != path {
		t.Errorf("the message carries %d files: %+v", len(files), files)
	}
	r.until("the sent files are let go", func() bool { return len(r.app.handing.files.Peek()) == 0 })
}

// A chip takes the space it needs among Latin words, and none in Chinese.
func TestAChipTakesTheSpaceItNeeds(t *testing.T) {
	for typed, want := range map[string]string{
		"see|this": "see [Image #1] this", "see |, this": "see [Image #1], this", "(|)": "([Image #1])",
		"看看|这张": "看看[Image #1]这张", "，|": "，[Image #1]", "|": "[Image #1]", "파일|보기": "파일 [Image #1] 보기",
	} {
		r := newRig(t)
		before, after, _ := strings.Cut(typed, "|")
		r.tt.Type(before + after)
		caret := len([]rune(before))
		r.app.draft.field.SetTextSelection(caret, caret)
		r.pasteImage(pngOf(t, 4, 4, teal))
		r.wantDraft(want)
	}
}

// Text that comes with a picture of itself, as a spreadsheet copies it, is
// pasted as text.
func TestTextWithAPictureIsPastedAsText(t *testing.T) {
	r := newRig(t)
	r.paste(transfer.New(transfer.NewItem(transfer.Bytes(transfer.Text, []byte("a cell")), transfer.Bytes(transfer.PNG, pngOf(t, 4, 4, teal)))))
	r.wantDraft("a cell")
}

// The keyboard passes and deletes a chip as one character, undo brings the
// file back, and a mark the person typed is text.
func TestAChipIsOneCharacter(t *testing.T) {
	r := newRig(t)
	r.tt.Type("[Image #7] a ")
	r.pasteImage(pngOf(t, 4, 4, teal))
	r.tt.Type(" b")
	const whole = "[Image #7] a [Image #1] b"
	r.wantDraft(whole)
	caretAt := func(want int) {
		t.Helper()
		if start, end := r.app.draft.field.TextSelection(); start != want || end != want {
			t.Fatalf("the caret is at %d to %d, want %d", start, end, want)
		}
	}
	mark := len([]rune(handed{Label: "Image #1"}.chip()))
	end := len([]rune(r.app.draft.Peek())) - len(" b")
	r.tt.Key(0, ui.KeyLeft)
	r.tt.Key(0, ui.KeyLeft)
	r.tt.Key(0, ui.KeyLeft)
	caretAt(end - mark)
	r.tt.Key(0, ui.KeyRight)
	caretAt(end)
	r.tt.Key(0, ui.KeyBackspace)
	r.wantDraft("[Image #7] a b")
	if got := r.tiles(); len(got) != 0 {
		t.Errorf("the composer still shows %q", got)
	}
	r.tt.Command("undo")
	r.tt.Frame()
	r.wantDraft(whole)
	if got := r.tiles(); !slices.Equal(got, []string{"Image #1"}) {
		t.Errorf("after undo the composer shows %q", got)
	}
	r.app.draft.field.SetTextSelection(0, 0)
	r.tt.Key(0, ui.KeyDelete)
	r.wantDraft(whole[1:])
}

// A digit typed right after a chip is the person's, and not part of its number.
func TestADigitAfterAChipIsText(t *testing.T) {
	r := newRig(t)
	r.pasteImage(pngOf(t, 4, 4, teal))
	r.tt.Type("2")
	r.wantDraft("[Image #1]2")
	if got := r.tiles(); !slices.Equal(got, []string{"Image #1"}) {
		t.Errorf("the composer shows %q", got)
	}
}

// A chip selected without the hair of room at its ends, and pasted, still
// names its file.
func TestAChipWithoutItsEdgesNamesItsFile(t *testing.T) {
	r := newRig(t)
	r.pasteImage(pngOf(t, 4, 4, teal))
	chip := strings.Trim(r.app.draft.Peek(), string(chipEdge))
	r.paste(transfer.New(transfer.NewItem(transfer.Bytes(transfer.Text, []byte(chip)))))
	r.wantDraft("[Image #1][Image #1]")
	if files := r.carried(chip); len(files) != 1 {
		t.Errorf("the pasted chip names %d files", len(files))
	}
}

// The button on a file takes it and its chip out, and leaves the rest of the
// text as it was typed.
func TestRemovingAFileTakesItsChipOut(t *testing.T) {
	r := newRig(t)
	r.tt.Type("see ")
	r.pasteImage(pngOf(t, 4, 4, teal))
	r.tt.Type(" now")
	settle(r.tt)
	if err := r.tt.Click("Remove Image 1"); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	r.wantDraft("see now")
	if !r.typing() {
		t.Error("the composer lost the focus")
	}
	r.tt.Type(" or later")
	r.wantDraft("see now or later")
}

// The pointer on a file lights its chip. A file that slides under a pointer at
// rest, as the one before it is removed, lights nothing until the pointer moves.
func TestOnlyAMovedPointerLightsAChip(t *testing.T) {
	r := newRig(t)
	r.pasteImage(pngOf(t, 4, 4, teal))
	r.pasteImage(pngOf(t, 4, 4, rust))
	settle(r.tt)
	wantLit := func(when, want string) {
		t.Helper()
		r.tt.Frame()
		if got := r.app.handing.lit.Peek(); got != want {
			t.Errorf("%s, %q is lit, want %q", when, got, want)
		}
	}
	button, shown := r.tt.AccessNamed("Remove Image 1")
	if !shown {
		t.Fatal("the file has no button")
	}
	at := ui.Point{X: button.Bounds.X + button.Bounds.W/2, Y: button.Bounds.Y + button.Bounds.H/2}
	r.tt.MoveTo(at)
	wantLit("with the pointer on the first file", "Image #1")
	if err := r.tt.Click("Remove Image 1"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	wantLit("with the second file slid under the pointer", "")
	r.tt.MoveTo(ui.Point{X: at.X - 2, Y: at.Y})
	wantLit("once the pointer moved", "Image #2")
	r.tt.MoveTo(ui.Point{X: rigWidth / 2, Y: rigHeight / 4})
	wantLit("with the pointer away", "")
}

func TestPickedFilesReplaceTheSelection(t *testing.T) {
	r := newRig(t)
	r.tt.Type("核对这两份账单。")
	r.app.draft.field.SetTextSelection(2, 7)
	dir := t.TempDir()
	bill, rent := filepath.Join(dir, "bill.png"), filepath.Join(dir, "rent.txt")
	writePNG(t, bill, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	if err := os.WriteFile(rent, []byte("1,450"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.app.cfg.PickFiles = func(string) []string { return []string{bill, rent} }
	r.app.AttachFiles()
	r.until("the picker returns both files", func() bool { return len(r.app.handing.files.Peek()) == 2 })
	checkTiles := func(want bool) {
		t.Helper()
		settle(r.tt)
		for _, name := range []string{"Image 1, bill.png", "File 2, rent.txt"} {
			if _, shown := r.tt.AccessNamed(name); shown != want {
				t.Errorf("tile %q visible: %v, want %v", name, shown, want)
			}
		}
	}
	r.wantDraft("核对[Image #1] [File #2]。")
	checkTiles(true)
	r.tt.Key(ui.Cmd, ui.KeyZ)
	r.wantDraft("核对这两份账单。")
	checkTiles(false)
}

// Files dropped anywhere on the conversation are handed over, and the
// composer says so while they are over the window.
func TestDroppedFilesAreHandedOver(t *testing.T) {
	r := newRig(t)
	dir := t.TempDir()
	over := ui.Point{X: rigWidth / 2, Y: rigHeight / 4}
	if !r.tt.DragFiles(over) {
		t.Fatal("the conversation takes no files")
	}
	settle(r.tt)
	if !r.shows("Drop to attach") {
		t.Errorf("the window says nothing of the drop: %q", r.tt.Texts())
	}
	r.tt.DropFiles(over, dir, filepath.Join(dir, "photo.HEIC"))
	settle(r.tt)
	r.wantDraft("[Folder #1] [Image #2]")
	if r.shows("Drop to attach") {
		t.Error("the hint stayed after the drop")
	}
}

// A refused message comes back with its files, also when a message that was
// taken in between let them go.
func TestARefusedMessageKeepsItsFiles(t *testing.T) {
	r := newRig(t)
	r.running()
	r.daemon.mu.Lock()
	r.daemon.refuse = errRefused
	r.daemon.mu.Unlock()
	r.pasteImage(pngOf(t, 4, 4, teal))
	r.tt.Key(0, ui.KeyEnter)
	r.until("the message comes back", func() bool { return r.app.draft.Peek() != "" })
	if got := r.tiles(); !slices.Equal(got, []string{"Image #1"}) {
		t.Errorf("the composer shows %q", got)
	}
	text := r.app.draft.Peek()
	files := r.carried(text)
	r.app.draft.empty()
	r.app.handing.dropSent()
	r.app.sent("s1", contract.Prompt{Text: said(text), Attachments: files}, errRefused)
	if got := r.tiles(); !slices.Equal(got, []string{"Image #1"}) {
		t.Errorf("after another message the composer shows %q", got)
	}
}

// A pasted image gets a path as it is sent, and the message shows the picture
// the composer had, with no empty place while it is made again.
func TestASentImageKeepsItsPicture(t *testing.T) {
	r := newRig(t)
	r.running()
	data := pngOf(t, 80, 40, teal)
	r.pasteImage(data)
	pasted := keyOf(contract.Attachment{Data: data})
	r.until("the picture is made", func() bool {
		picture := r.app.thumbs.made[pasted]
		return picture != nil && picture.source.Peek() != nil
	})
	before := r.app.thumbs.made[pasted]
	r.tt.Key(0, ui.KeyEnter)
	r.until("the message is taken", func() bool { return len(r.app.handing.files.Peek()) == 0 })
	path := filepath.Join(t.TempDir(), "pasted.png")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	file := contract.Attachment{Label: "Image #1", Path: path, Note: "PNG image, 80×40 pixels"}
	r.feed(committed("[Image #1]", file))
	settle(r.tt)
	if r.app.thumbs.made[keyOf(file)] != before {
		t.Error("the message made the picture again")
	}
	if n := len(r.app.handing.sent); n != 0 {
		t.Errorf("%d messages still wait to show", n)
	}
}

// messageOf is a message as the harness keeps it.
func messageOf(said wording.Said) models.Message {
	text, metadata := said.Written("", "")
	m := models.UserMessage(text)
	m.Parts[0].Metadata = metadata
	return m
}

// committed is the first message of the person's as the Record holds it, after the
// start of its Run.
func committed(text string, files ...contract.Attachment) core.MessageCommitted {
	head := core.NewHeader("s1", "run-1", 0)
	head.Number = 2
	m := messageOf(wording.Said{Words: text, Files: files})
	m.ID = "m1"
	return core.MessageCommitted{Header: head, Message: m, Source: core.MessageSourcePrompt}
}

// A sent message shows its files over its words, and none of the lines that
// tell the model where they are. Edit brings them back, a file of the draft
// with the same number keeps apart, and a press opens what is safe to open.
func TestASentMessageShowsItsFiles(t *testing.T) {
	r := newRig(t)
	var opened, revealed []string
	r.app.opener.open = func(p string) { opened = append(opened, p) }
	r.app.opener.reveal = func(p string) { revealed = append(revealed, p) }
	r.running()
	dir := t.TempDir()
	shot, script := filepath.Join(dir, "shot.png"), filepath.Join(dir, "run.command")
	for path, data := range map[string][]byte{shot: pngOf(t, 80, 40, teal), script: []byte("#!/bin/sh\n")} {
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r.feed(committed("Does [Image #1] match [File #2]?",
		contract.Attachment{Label: "Image #1", Path: shot, Note: "PNG image, 80×40 pixels"}, contract.Attachment{Label: "File #2", Path: script, Note: "COMMAND file, 10 bytes"}))
	ended := core.NewHeader("s1", "run-1", 0)
	ended.Number = 3
	r.feed(core.RunEnded{Header: ended, Status: core.RunStatusCompleted})
	settle(r.tt)
	if shown := strings.Join(r.tt.Texts(), "\n"); strings.Contains(shown, dir) || !strings.Contains(shown, "run.command") {
		t.Errorf("the window shows %q", shown)
	}
	if err := r.tt.Click("Image 1, shot.png"); err != nil {
		t.Fatal(err)
	}
	r.until("the sent picture opens", func() bool { return r.shows("Actual size") })
	r.tt.Key(0, ui.KeyEscape)
	settle(r.tt)
	if err := r.tt.Click("run.command"); err != nil {
		t.Fatal(err)
	}
	r.until("the script opens as source", func() bool { return r.shows("#!/bin/sh") })
	r.tt.Key(0, ui.KeyEscape)
	settle(r.tt)
	if len(opened) != 0 || len(revealed) != 0 {
		t.Errorf("opened %q and revealed %q", opened, revealed)
	}

	// The draft holds another file under a number the message has, as one
	// brought from another conversation does.
	mine := contract.Attachment{Label: "Image #1", Data: pngOf(t, 4, 4, rust)}
	r.app.handing.files.Set(map[string]handed{mine.Label: {Attachment: mine, key: keyOf(mine)}})
	r.app.draft.write(written("mine [Image #1]", r.app.handing.files.Peek()))
	if err := r.tt.Click("Edit"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	r.wantDraft("Does [Image #3] match [File #2]?")
	if files := r.carried(r.app.draft.Peek()); len(files) != 2 || files[0].Path != shot || files[1].Path != script {
		t.Errorf("the edited message carries %+v", files)
	}
	r.app.draft.stayHere()
	if files := r.carried(r.app.draft.Peek()); len(files) != 1 || files[0].Path != "" {
		t.Errorf("the draft that was put aside carries %+v", files)
	}
}

// A picture is made of what can be drawn, no larger than it shows, and a file
// that claims a huge image is refused before it is decoded.
func TestMakeThumb(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	img, _, err := attachmentThumb.makeThumb(ctx, handed{Data: pngOf(t, 1600, 400, teal)}, nil)
	if err != nil || img.Bounds().Dx() != thumbPixels || img.Bounds().Dy() != thumbPixels/4 {
		t.Errorf("a wide image gives %v, %v", img, err)
	}
	page := image.NewRGBA(image.Rect(0, 0, 10, 14))
	asked := ""
	preview := func(_ context.Context, path string, _ int) (image.Image, error) {
		asked = path
		return page, nil
	}
	pdf := filepath.Join(dir, "a.pdf")
	if img, _, err := attachmentThumb.makeThumb(ctx, handed{Path: pdf}, preview); err != nil || img != image.Image(page) || asked != pdf {
		t.Errorf("a document gives %v, %v", img, err)
	}
	failing := func(context.Context, string, int) (image.Image, error) { return nil, errors.New("no") }
	if _, _, err := attachmentThumb.makeThumb(ctx, handed{Path: pdf}, failing); err == nil {
		t.Error("a document the system cannot draw gave a picture")
	}
	huge := pngOf(t, 1, 1, teal)
	copy(huge[16:24], []byte{0, 1, 0, 0, 0, 1, 0, 0})
	if _, _, err := attachmentThumb.makeThumb(ctx, handed{Data: huge}, nil); err == nil {
		t.Error("an image of 65536 by 65536 was decoded")
	}
}

func TestReplyPictureWithLongestEdgePreview(t *testing.T) {
	f := handed{Path: "log.jpg"}
	for _, width := range []int{720, 1080} {
		preview := func(_ context.Context, _ string, pixels int) (image.Image, error) {
			height := min(pixels, 2400)
			return image.NewRGBA(image.Rect(0, 0, height*width/2400, height)), nil
		}
		img, crop, err := replyThumb.makeThumb(t.Context(), f, preview)
		if err != nil {
			t.Fatal(err)
		}
		if img.Bounds().Dx() != width || crop != 190 {
			t.Errorf("got %v with a %g pt crop, want a %d px wide preview cropped to 190 pt", img.Bounds(), crop, width)
		}
	}
}
