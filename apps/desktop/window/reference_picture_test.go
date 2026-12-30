package window

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// A reply reads a picture on its own only when it is an image of the folder, or
// was handed over.
func TestThePicturesAReplyShows(t *testing.T) {
	dir, out := referenceFolder(t, "in.png", "sub/deep.jpg", "note.md"), referenceFolder(t, "secret.png")
	secret := filepath.Join(out, "secret.png")
	for link, to := range map[string]string{"away.png": secret, "sub/up": out, "near.png": filepath.Join(dir, "in.png")} {
		if err := os.Symlink(to, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "folder.png"), 0o700); err != nil {
		t.Fatal(err)
	}
	k := known{folder: dir}
	for name, want := range map[string]bool{
		"in.png": true, "sub/deep.jpg": true, "near.png": true, "away.png": false, "sub/up/secret.png": false, "note.md": false, "folder.png": false, "none.png": false,
	} {
		if got := k.shows(filepath.Join(dir, name)); got != want {
			t.Errorf("%s is shown: %v, want %v", name, got, want)
		}
	}
	if k.shows(secret) {
		t.Error("an image outside the folder is shown")
	}
	k.files = []contract.Attachment{{Label: "Image #1", Path: secret}}
	if !k.shows(secret) {
		t.Error("an image that was handed over is not shown")
	}
	if (known{}).shows(filepath.Join(dir, "in.png")) {
		t.Error("an image is shown with no folder known")
	}
}

// Two pictures share a row that has the room, and none is larger than it is.
func TestThePlaceOfAPicture(t *testing.T) {
	if two, narrow, one := pictureRoom(660, 2), pictureRoom(400, 2), pictureRoom(660, 1); two != (660-gapLoose)/2 || narrow != 400 || one != 660 {
		t.Errorf("the room is %v, %v and %v", two, narrow, one)
	}
	for _, c := range [][5]float32{{660, 80, 40, 80, 40}, {300, 1200, 600, 300, 150}, {660, 400, 640, 200, pictureTall}} {
		if w, h := pictureFit(c[0], c[1], c[2], nil); w != c[3] || h != c[4] {
			t.Errorf("%v by %v in %v shows at %v by %v", c[1], c[2], c[0], w, h)
		}
	}
}

func TestPicturesInListsAndTables(t *testing.T) {
	for _, text := range []string{
		"- Before: ![Old](before.png)\n- After: ![New](after.png)",
		"| Before | After |\n|---|---|\n| ![Old](before.png) | ![New](after.png) |",
	} {
		k := newReferenceTalk(t, referenceFolder(t, "before.png", "after.png"))
		k.asks("Show both")
		k.answers(text)
		k.rest()
		if len(k.app.thumbs.made) != 2 {
			t.Fatalf("pictures of %q: %d, words %q", text, len(k.app.thumbs.made), k.tt.Texts())
		}
	}
}
