package window

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/models"
)

// waiting is the Event that says a message of the person waits.
func waiting(head core.Header, id models.MessageID, text string) core.MessageQueued {
	message := models.UserMessage(text)
	message.ID = id
	return core.MessageQueued{Header: head, Message: message, Source: core.MessageSourceFollowUp}
}

// newQueue opens a conversation whose Run goes, with a message queued from
// each source: q1, q2 and so on.
func newQueue(t *testing.T, sources ...core.MessageSource) *talk {
	t.Helper()
	k := newTalk(t)
	k.asks("A task")
	for i, source := range sources {
		id := models.MessageID(fmt.Sprint("q", i+1))
		queued := waiting(k.head(), id, "text of "+string(id))
		queued.Source = source
		k.feed(queued)
	}
	k.rest()
	return k
}

// pressOn clicks the button named label of the queued message id.
func (k *talk) pressOn(id, label string) {
	k.t.Helper()
	line, ok := k.tt.Find("text of " + id)
	if !ok {
		k.t.Fatalf("no line of %s: %q", id, k.tt.Texts())
	}
	k.tt.MoveTo(line.Center())
	k.tt.ClickAt(k.beside(line, label).Bounds.Center())
}

// beside is the button named label on the line of the queue that at stands in.
func (k *talk) beside(at ui.Rect, label string) ui.AccessInfo {
	k.t.Helper()
	for _, info := range k.tt.AccessAll() {
		if info.Name == label && info.Bounds.Y < at.Y+at.H && at.Y < info.Bounds.Y+info.Bounds.H {
			return info
		}
	}
	k.t.Fatalf("the line at %v has no %q", at, label)
	return ui.AccessInfo{}
}

// asked waits until the Daemon was asked to take n messages back, and
// answered.
func (k *talk) asked(n int) []string {
	k.t.Helper()
	var got []string
	k.until("the Daemon is asked", func() bool {
		k.daemon.mu.Lock()
		defer k.daemon.mu.Unlock()
		got = append(got[:0], k.daemon.withdrawn...)
		return len(got) >= n
	})
	return got
}

// Edit takes a queued message back into the composer, over what the person is
// typing, and Remove takes it back for good.
func TestAQueuedMessageIsTakenBack(t *testing.T) {
	k := newQueue(t, core.MessageSourceSteer, core.MessageSourceFollowUp)
	k.tt.Type("more")
	k.pressOn("q2", "Edit")
	k.asked(1)
	k.until("the text is in the composer", func() bool { return k.app.draft.Peek() == "text of q2\n\nmore" })
	k.pressOn("q1", "Remove")
	if got := k.asked(2); got[0] != "q2" || got[1] != "q1" {
		t.Errorf("the Daemon was asked for %q", got)
	}
	k.rest()
	if got := k.app.draft.Peek(); got != "text of q2\n\nmore" {
		t.Errorf("the composer holds %q", got)
	}
}

// A right click on a queued message edits it or removes it, and one on a
// message that interrupts opens no menu.
func TestTheMenuOfAQueuedMessage(t *testing.T) {
	k := newQueue(t, core.MessageSourceSteer, core.MessageSourceFollowUp, core.MessageSourceInterrupt)
	rightClicked(t, k.tt, "text of q2")
	k.tt.Key(0, ui.KeyE)
	k.asked(1)
	k.until("the text is in the composer", func() bool { return k.app.draft.Peek() == "text of q2" })
	rightClicked(t, k.tt, "text of q1")
	k.tt.Key(0, ui.KeyR)
	if got := k.asked(2); got[0] != "q2" || got[1] != "q1" {
		t.Errorf("the Daemon was asked for %q", got)
	}
	rightClicked(t, k.tt, "text of q3")
	if menuOpen(k.tt) {
		t.Error("a message that interrupts has a menu")
	}
}

// Edit brings the files of a message back with its text.
func TestAQueuedMessageComesBackWithItsFiles(t *testing.T) {
	k := newQueue(t, core.MessageSourceSteer)
	file := contract.Attachment{Label: "File #1", Path: "/tmp/a.txt", Note: "text, 1 KB"}
	k.daemon.back = contract.Withdrawn{Text: "read [File #1]", Attachments: []contract.Attachment{file}}
	k.pressOn("q1", "Edit")
	k.until("the file is in the composer", func() bool {
		got := k.carried(k.app.draft.Peek())
		return len(got) == 1 && got[0].Path == file.Path
	})
}

// A message the Agent took first is in the conversation, so nothing is said
// and nothing is put in the composer.
func TestAMessageTakenFirstIsNoProblem(t *testing.T) {
	k := newQueue(t, core.MessageSourceSteer)
	k.daemon.refuse = &client.Error{Code: string(models.CodeInvalidState), Message: "the message does not wait"}
	k.pressOn("q1", "Edit")
	k.asked(1)
	k.rest()
	if cv := k.app.convs.byID["s1"]; cv.problem.Peek() != "" || k.app.draft.Peek() != "" {
		t.Errorf("the window says %q, and the composer holds %q", cv.problem.Peek(), k.app.draft.Peek())
	}
}

// The buttons show with the pointer on their line alone, in the place of the
// note, and a message that interrupts has none.
func TestTheButtonsOfTheQueue(t *testing.T) {
	k := newQueue(t, core.MessageSourceInterrupt, core.MessageSourceFollowUp)
	count := 0
	for _, info := range k.tt.AccessAll() {
		if info.Name == "Remove" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("%d messages can be removed, want the one that waits", count)
	}
	line := place(t, k.tt, "text of q2")
	k.tt.MoveTo(ui.Point{X: rigWidth / 2, Y: line + 1})
	k.rest()
	if got := place(t, k.tt, "text of q2"); got != line {
		t.Errorf("the line moved from %v to %v", line, got)
	}
}

// tipWait is longer than a tooltip takes to show.
const tipWait = 2 * time.Second

// queues adds a message with files to the queue.
func (k *talk) queues(id models.MessageID, source core.MessageSource, text string, files ...contract.Attachment) {
	k.t.Helper()
	message := messageOf(wording.Said{Words: text, Files: files})
	message.ID = id
	k.feed(core.MessageQueued{Header: k.head(), Message: message, Source: source})
	k.rest()
}

// covers writes n images named cover.png, each in a folder of its own, and
// returns them as Image #1 and so on. Odd ones are teal and even ones rust.
func covers(t *testing.T, n int) []contract.Attachment {
	t.Helper()
	dir, files := t.TempDir(), make([]contract.Attachment, n)
	for i := range files {
		path := filepath.Join(dir, fmt.Sprint("draft-", i+1), "cover.png")
		if err := os.Mkdir(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		ink := teal
		if i%2 == 1 {
			ink = rust
		}
		if err := os.WriteFile(path, pngOf(t, 148, 84, ink), 0o600); err != nil {
			t.Fatal(err)
		}
		files[i] = contract.Attachment{Label: contract.LabelOf(contract.AttachedImage, i+1), Path: path}
	}
	return files
}

// drawn waits until the pictures of files are made.
func (k *talk) drawn(files []contract.Attachment) {
	k.t.Helper()
	k.until("the pictures are made", func() bool {
		return !slices.ContainsFunc(files, func(f contract.Attachment) bool {
			made := k.app.thumbs.made[keyOf(f)]
			return made == nil || made.source.Peek() == nil
		})
	})
}

// named is the control or the picture of that name, and fails without it.
func (k *talk) named(name string) ui.AccessInfo {
	k.t.Helper()
	info, ok := k.tt.AccessNamed(name)
	if !ok {
		k.t.Fatalf("nothing is named %q; the window shows %q", name, k.tt.Texts())
	}
	return info
}

// The pictures of a queued message stand before its words in the order of the
// message, and their names tell two files of one name apart.
func TestQueuedPicturesStandBeforeTheWords(t *testing.T) {
	k := newQueue(t)
	files := covers(t, 2)
	k.queues("q1", core.MessageSourceSteer, "[Image #1] [Image #2] Check the date", files...)
	k.drawn(files)

	first, second := k.named("Image 1, draft-1/cover.png").Bounds, k.named("Image 2, draft-2/cover.png").Bounds
	for _, at := range []ui.Rect{first, second} {
		if at.W != 74 || at.H != 42 {
			t.Errorf("a picture stands at %v, want 74 by 42", at)
		}
	}
	if words := findIn(t, k.tt, "Check the date"); second.X != first.X+first.W+8 || second.Y != first.Y || words.X < second.X+second.W {
		t.Errorf("the pictures at %v and %v and the words at %v are out of order", first, second, words)
	}
	img := k.tt.Image()
	scale := float32(img.Bounds().Dx()) / rigWidth
	for at, want := range map[ui.Rect]color.RGBA{first: teal, second: rust} {
		if got := img.RGBAAt(int(at.Center().X*scale), int(at.Center().Y*scale)); got != want {
			t.Errorf("the picture at %v is %v, want %v", at, got, want)
		}
	}
	k.tt.MoveTo(second.Center())
	k.tt.Advance(tipWait)
	k.tt.Frame()
	if !slices.Contains(k.tt.Texts(), "Image 2, draft-2/cover.png") {
		t.Errorf("the second picture has no tooltip: %q", k.tt.Texts())
	}
}

// The marks a queued message starts with give way to their pictures. A file
// keeps its name, and so does a picture that the words speak of.
func TestQueuedPicturesKeepTheWords(t *testing.T) {
	k := newQueue(t)
	k.tt.Resize(rigWidth, rigHeight)
	pictures := covers(t, 2)
	log := contract.Attachment{Label: "File #3", Path: "/tmp/build.log"}
	for i, c := range []struct {
		text, want string
		files      []contract.Attachment
	}{
		{"[Image #1] [Image #2] Check the date", "Check the date", pictures},
		{"[Image #1] [File #3] explains it", "File 3 explains it", []contract.Attachment{pictures[0], log}},
		{"Compare [Image #1] with [Image #2]", "Compare Image 1 with Image 2", pictures},
		{"[Image #1] is old, [Image #2] is new", "Image 1 is old, Image 2 is new", pictures},
		{"[Image #1] and [Image #7]", "and [Image #7]", pictures[:1]},
	} {
		id := models.MessageID(fmt.Sprint("w", i))
		k.queues(id, core.MessageSourceSteer, c.text, c.files...)
		if !slices.Contains(k.tt.Texts(), c.want) {
			t.Errorf("%q does not read %q: %q", c.text, c.want, k.tt.Texts())
		}
		k.feed(core.MessageDropped{Header: k.head(), MessageID: id, Source: core.MessageSourceSteer, Why: core.DropWhyWithdrawn})
	}
	k.queues("alone", core.MessageSourceSteer, "[Image #1] [Image #2]", pictures...)
	if slices.Contains(k.tt.Texts(), "Image 1 Image 2") {
		t.Errorf("a message of pictures alone repeats their names: %q", k.tt.Texts())
	}
}

// A queued message shows three pictures and counts the rest, whose names the
// count tells.
func TestQueuedPicturesAreCounted(t *testing.T) {
	k := newQueue(t)
	k.queues("q1", core.MessageSourceSteer, "[Image #1] [Image #2] [Image #3] [Image #4] [Image #5]", covers(t, 5)...)
	third := k.named("Image 3, draft-3/cover.png").Bounds
	if _, shown := k.tt.AccessNamed("Image 4, draft-4/cover.png"); shown {
		t.Error("a fourth picture shows")
	}
	count := findIn(t, k.tt, "+2")
	if count.X < third.X+third.W {
		t.Errorf("the count at %v covers the picture at %v", count, third)
	}
	k.tt.MoveTo(count.Center())
	k.tt.Advance(tipWait)
	k.tt.Frame()
	if !k.shows("Image 4, draft-4/cover.png") || !k.shows("Image 5, draft-5/cover.png") {
		t.Errorf("the count does not name the rest: %q", k.tt.Texts())
	}
}

// Pictures give way in a narrow column: the buttons, the count and the words
// stay legible, and none covers another.
func TestQueuedPicturesFitANarrowColumn(t *testing.T) {
	const words = "Check the release date on every cover"
	for _, c := range []struct {
		roomCase

		overview bool
	}{
		{roomCases[0], false}, {roomCases[2], false}, {roomCases[3], false}, {roomCases[5], false}, {roomCases[7], false},
		{roomCases[3], true}, {roomCases[5], true}, {roomCases[7], true},
	} {
		for _, source := range []core.MessageSource{core.MessageSourceSteer, core.MessageSourceFollowUp} {
			what := fmt.Sprintf("%s, overview %v, %s", c.name, c.overview, source)
			k := newQueue(t)
			k.room(c.roomCase)
			if c.overview {
				k.app.room.openOverview()
			}
			k.queues("q1", source, "[Image #1] [Image #2] [Image #3] [Image #4] [Image #5] "+words, covers(t, 5)...)
			text := findIn(t, k.tt, words)
			edit, remove := k.beside(text, "Edit"), k.beside(text, "Remove")
			var count ui.Rect
			for _, shown := range k.tt.Texts() {
				if strings.HasPrefix(shown, "+") {
					count = findIn(t, k.tt, shown)
				}
			}
			if count.W < (textWidth("+2", sizeCaption)-1)*c.zoom || text.W < 40*c.zoom {
				t.Errorf("%s: the count at %v or the words at %v are not legible", what, count, text)
			}
			for _, button := range []ui.AccessInfo{edit, remove} {
				if whole := button.UnclippedBounds.W; button.Bounds.W < whole || whole < barHeight*c.zoom {
					t.Errorf("%s: %s shows %v of %v", what, button.Name, button.Bounds, button.UnclippedBounds)
				}
			}
			if !apart(count, text) || !apart(text, edit.Bounds) || !apart(edit.Bounds, remove.Bounds) {
				t.Errorf("%s: the count at %v, the words at %v, Edit at %v and Remove at %v overlap", what, count, text, edit.Bounds, remove.Bounds)
			}
			if note := queueNote(string(source)); note != "" && !c.overview {
				if at := findIn(t, k.tt, note); at.W < (textWidth(note, sizeCaption)-1)*c.zoom {
					t.Errorf("%s: the note at %v is cut although the line has room", what, at)
				}
			}
			shown := 0
			for i := 1; i <= 5; i++ {
				picture, ok := k.tt.AccessNamed(fmt.Sprintf("Image %d, draft-%d/cover.png", i, i))
				if !ok {
					break
				}
				shown++
				if at := picture.Bounds; !apart(at, count) || !apart(at, text) || at.W < 41*c.zoom {
					t.Errorf("%s: picture %d stands at %v, the count at %v and the words at %v", what, i, at, count, text)
				}
			}
			if _, ok := k.tt.Find(fmt.Sprint("+", 5-shown)); !ok {
				t.Errorf("%s: %d pictures show, and the count is not of the others: %q", what, shown, k.tt.Texts())
			}
		}
	}
}

// A queued message of pictures alone is edited and removed as any other, also
// from the menu on a picture, and one that interrupts is not.
func TestQueuedPicturesAreTakenBack(t *testing.T) {
	k := newQueue(t)
	k.tt.Resize(rigWidth, rigHeight)
	files := covers(t, 3)
	k.queues("q1", core.MessageSourceSteer, "[Image #1]", files[0])
	k.queues("q2", core.MessageSourceInterrupt, "[Image #2]", files[1])
	k.queues("q3", core.MessageSourceSteer, "[Image #3]", files[2])
	k.daemon.back = contract.Withdrawn{Text: "[Image #1]", Attachments: files[:1]}
	first := k.named("Image 1, cover.png").Bounds
	k.tt.MoveTo(first.Center())
	k.tt.ClickAt(k.beside(first, "Edit").Bounds.Center())
	k.until("the picture is in the composer", func() bool {
		got := k.carried(k.app.draft.Peek())
		return len(got) == 1 && got[0].Path == files[0].Path
	})
	k.tt.RightClickAt(k.named("Image 2, cover.png").Bounds.Center())
	k.rest()
	if menuOpen(k.tt) {
		t.Error("a message that interrupts has a menu")
	}
	if !k.shows("interrupts") {
		t.Errorf("the message does not say that it interrupts: %q", k.tt.Texts())
	}
	k.tt.RightClickAt(k.named("Image 3, cover.png").Bounds.Center())
	k.rest()
	if !menuOpen(k.tt) {
		t.Fatal("the queue row menu did not open on its picture")
	}
	k.tt.Key(0, ui.KeyR)
	if got := k.asked(2); got[0] != "q1" || got[1] != "q3" {
		t.Errorf("the Daemon was asked for %q", got)
	}
}

func TestQueuedPictureStaysVisibleWithOverview(t *testing.T) {
	k := newQueue(t)
	k.room(roomCases[5])
	k.app.room.openOverview()
	k.queues("single", core.MessageSourceSteer, "[Image #1] Check the date", covers(t, 1)...)
	shot := k.named("Image 1, cover.png")
	if shot.Bounds.W == 0 || k.shows("+1") {
		t.Errorf("only a count in place of the single picture: %v", shot.Bounds)
	}
}

func TestScrollingQueueRemove(t *testing.T) {
	k := newQueue(t)
	k.room(roomCases[7])
	k.queues("q1", core.MessageSourceFollowUp, "[Image #1] Check the date", covers(t, 1)...)
	if shot := k.named("Image 1, cover.png"); shot.Bounds.H < shot.UnclippedBounds.H {
		t.Errorf("at 200%% the picture shows %v of %v", shot.Bounds, shot.UnclippedBounds)
	}
	row := findIn(t, k.tt, "Check the date")
	k.tt.MoveTo(row.Center())
	k.rest()
	k.tt.ClickAt(k.beside(row, "Remove").Bounds.Center())
	if got := k.asked(1); got[0] != "q1" {
		t.Errorf("removed %q", got)
	}
}

func TestQueuedFirstPictureBesideTiming(t *testing.T) {
	k := newQueue(t)
	k.room(roomCase{"narrow", 760, minHeight, 1.25, false})
	k.app.room.openOverview()
	k.queues("q1", core.MessageSourceFollowUp, "[Image #1] [Image #2] Check the date", covers(t, 2)...)
	first := k.named("Image 1, draft-1/cover.png").Bounds
	count := findIn(t, k.tt, "+1")
	if !apart(first, count) || !apart(count, findIn(t, k.tt, "Check the date")) {
		t.Errorf("first picture %v or count %v overlaps its neighbor", first, count)
	}
}
