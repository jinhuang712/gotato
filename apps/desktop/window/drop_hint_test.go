package window

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

const dropWords = "Drop to attach"

// dropRig is a new conversation in a window too low for a scene, so that nothing in
// it moves by itself, and a point that takes files.
func dropRig(t *testing.T) (*App, *ui.Tester, ui.Point) {
	t.Helper()
	a := sampleApp()
	a.room.sidebarHidden.Set(true)
	const height = sceneRoom - 1
	tt := ui.NewTester(a.View, liveWidth, height)
	tt.SetFocused(false)
	tt.SetScale(liveScale)
	settle(tt)
	return a, tt, ui.Point{X: liveWidth / 2, Y: height / 3}
}

// dropped are files on disk to drop.
func dropped(t *testing.T, names ...string) []string {
	t.Helper()
	paths := make([]string, len(names))
	for i, name := range names {
		paths[i] = filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(paths[i], []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return paths
}

// The slot opens the composer as files come over the window, rests there without a
// frame, and leaves nothing behind when they go away again.
func TestTheDropSlotComesAndGoes(t *testing.T) {
	_, tt, over := dropRig(t)
	blank := bytes.Clone(tt.Image().Pix)
	if !tt.DragFiles(over) {
		t.Fatal("the conversation takes no files")
	}
	settle(tt)
	slot, ok := tt.Find(dropWords)
	hint := boxOf(t, tt, "Describe a task")
	if !ok || slot.Y+slot.H > hint.Y {
		t.Errorf("the slot is at %v, want it over the words at %v", slot, hint)
	}
	before := tt.Stats().Frames
	tt.Advance(measureIdle)
	if n := tt.Stats().Frames - before; n != 0 {
		t.Errorf("the resting slot drew %d frames", n)
	}
	tt.DragFilesOut()
	settle(tt)
	if _, still := tt.Find(dropWords); still || !bytes.Equal(blank, tt.Image().Pix) {
		t.Errorf("the slot is still there: %v, or left something behind", still)
	}
}

// The first dropped file takes the place of the slot, and nothing else in the
// composer moves on any frame of the drop: neither without a file before it nor with
// one, which the slot stands after.
func TestDroppedFilesTakeTheSlot(t *testing.T) {
	a, tt, over := dropRig(t)
	paths := dropped(t, "one.txt", "two.txt")
	for _, path := range paths {
		tt.DragFiles(over)
		settle(tt)
		slot, words := boxOf(t, tt, dropWords), boxOf(t, tt, "Describe a task")
		if !tt.DropFiles(over, path) {
			t.Fatal("the conversation took no files")
		}
		for range int(foldTime/filmStep) + 2 {
			if now := boxOf(t, tt, "Describe a task"); now != words {
				t.Fatalf("the words moved from %v to %v as %s dropped", words, now, filepath.Base(path))
			}
			tt.Advance(filmStep)
		}
		settle(tt)
		if _, still := tt.Find(dropWords); still {
			t.Errorf("the slot is still there after %s dropped", filepath.Base(path))
		}
		name := boxOf(t, tt, filepath.Base(path))
		if start := slot.X - name.X; start < 0 || start > tileHeight || name.Center().Y != slot.Center().Y {
			t.Errorf("%s is at %v, want it where the slot was at %v", filepath.Base(path), name, slot)
		}
	}
	if n := len(a.handing.files.Peek()); n != len(paths) {
		t.Errorf("the draft has %d files, want %d", n, len(paths))
	}
}

// A row of files that is too long scrolls to the slot.
func TestTheDropSlotShowsAfterManyFiles(t *testing.T) {
	_, tt, over := dropRig(t)
	names := []string{"first-of-many-files.txt", "second-of-many-files.txt", "third-of-many-files.txt", "fourth-of-many-files.txt", "fifth-of-many-files.txt", "sixth-of-many-files.txt"}
	tt.DragFiles(over)
	tt.DropFiles(over, dropped(t, names...)...)
	settle(tt)
	tt.DragFiles(over)
	settle(tt)
	card := boxOf(t, tt, "Describe a task")
	if slot, ok := tt.Find(dropWords); !ok || slot.X < card.X || slot.X+slot.W > liveWidth-card.X {
		t.Errorf("the slot is at %v, shown: %v, want it inside the composer", slot, ok)
	}
}
