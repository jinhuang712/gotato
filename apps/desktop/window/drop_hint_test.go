package window

import (
	"bytes"
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
)

// dropRig is a new conversation in a window too low for a scene, so that nothing in
// it moves by itself, and a point that takes files.
func dropRig(t *testing.T) (*ui.Tester, ui.Point) {
	t.Helper()
	a := sampleApp()
	a.room.sidebarHidden.Set(true)
	const height = sceneRoom - 1
	tt := ui.NewTester(a.View, liveWidth, height)
	tt.SetFocused(false)
	tt.SetScale(liveScale)
	settle(tt)
	return tt, ui.Point{X: liveWidth / 2, Y: height / 3}
}

// The squares come from outside to the four corners, rest there without a frame,
// and are gone at once as the files leave or are dropped.
func TestDropCornersComeAndGo(t *testing.T) {
	for _, leaves := range []string{"left", "dropped"} {
		tt, over := dropRig(t)
		blank := bytes.Clone(tt.Image().Pix)
		if !tt.DragFiles(over) {
			t.Fatal("the conversation takes no files")
		}
		settle(tt)
		rested := bytes.Clone(tt.Image().Pix)
		if n := cornersBlue(tt); n != 4 {
			t.Errorf("%d corners have a square, want 4", n)
		}
		before := tt.Stats().Frames
		tt.Advance(measureIdle)
		if n := tt.Stats().Frames - before; n != 0 || !bytes.Equal(rested, tt.Image().Pix) {
			t.Errorf("the resting squares drew %d frames", n)
		}
		if leaves == "left" {
			tt.DragFilesOut()
		} else if !tt.DropFiles(over, t.TempDir()) {
			t.Fatal("the conversation took no files")
		}
		tt.Frame()
		if n := cornersBlue(tt); n != 0 {
			t.Errorf("%s: %d corners still have a square", leaves, n)
		}
		settle(tt)
		if leaves == "left" && !bytes.Equal(blank, tt.Image().Pix) {
			t.Error("the hint left something behind")
		}
	}
}

// cornersBlue is how many corners of what is blue in the window are blue: 4 for a
// square at each corner of a box.
func cornersBlue(tt *ui.Tester) int {
	img := tt.Image()
	var blue []image.Point
	var all image.Rectangle
	for i := 0; i < len(img.Pix); i += 4 {
		if int(img.Pix[i+2])-int(img.Pix[i]) > 60 {
			at := image.Pt(i%img.Stride/4, i/img.Stride)
			blue, all = append(blue, at), all.Union(image.Rectangle{Min: at, Max: at.Add(image.Pt(1, 1))})
		}
	}
	const side = 5 * liveScale
	corners := map[[2]bool]bool{}
	for _, at := range blue {
		right, bottom := at.X > all.Max.X-side, at.Y > all.Max.Y-side
		if (right || at.X < all.Min.X+side) && (bottom || at.Y < all.Min.Y+side) {
			corners[[2]bool{right, bottom}] = true
		}
	}
	return len(corners)
}

// The squares only come nearer on their way, and with less motion they are at
// their corners in the first frame.
func TestDropCornersWithLessMotion(t *testing.T) {
	box := ui.Rect{W: 300, H: 120}
	from, to := dropSquares(box, 0), dropSquares(box, 1)
	for i, sq := range from {
		if out := min(sq.x, float64(box.W)-sq.x, sq.y, float64(box.H)-sq.y); out >= dropRoom || out-sq.side/2 < 0 {
			t.Errorf("square %d starts at %v, want outside of the composer and in its own room", i, sq)
		}
		if in := min(to[i].x, float64(box.W)-to[i].x); in <= dropRoom {
			t.Errorf("square %d rests at %v, want at the corner", i, to[i])
		}
	}
	tt, over := dropRig(t)
	tt.SetReduceMotion(true)
	settle(tt)
	tt.DragFiles(over)
	tt.Frame()
	if n := cornersBlue(tt); n != 4 {
		t.Errorf("%d corners have a square in the first frame, want 4", n)
	}
}
