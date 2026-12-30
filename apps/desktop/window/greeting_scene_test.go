package window

import (
	"bytes"
	"image"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/apps/desktop/window/scenes"
)

// openingScene is a window at the start of a new conversation.
type openingScene struct{ *rig }

func newOpeningScene(t *testing.T) *openingScene {
	t.Helper()
	k := &openingScene{newRig(t)}
	k.play(foldTime + sceneBlend)
	return k
}

// play moves the clock on, with the frames due on the way.
func (k *openingScene) play(d time.Duration) {
	k.tt.Advance(d)
	k.tt.Frame()
}

// strip is what is drawn between the line of the conversation and its composer.
func (k *openingScene) strip() *image.RGBA {
	k.t.Helper()
	line := boxOf(k.t, k.tt, greetings[0])
	hint := boxOf(k.t, k.tt, "Describe a task")
	img := k.tt.Image()
	at := image.Rect(sidebarWidth+1, int(line.Y+line.H), rigWidth, int(hint.Y)-composerPadTop-1)
	part := image.NewRGBA(image.Rect(0, 0, at.Dx(), at.Dy()))
	for y := range at.Dy() {
		from := img.PixOffset(at.Min.X, at.Min.Y+y)
		copy(part.Pix[part.PixOffset(0, y):], img.Pix[from:from+4*at.Dx()])
	}
	return part
}

// changes says whether the scene is another picture some beats later.
func (k *openingScene) changes() bool {
	k.t.Helper()
	before := k.strip()
	k.play(3*sceneBeat + sceneBlend)
	return !bytes.Equal(before.Pix, k.strip().Pix)
}

// framesIn is how many frames the window draws in a while with no input.
func (k *openingScene) framesIn(d time.Duration) int {
	before := k.tt.Stats().Frames
	k.tt.Advance(d)
	return k.tt.Stats().Frames - before
}

// A scene lies on the composer from one end to the other, and the line of the
// conversation stands over it.
func TestASceneLiesOnTheComposer(t *testing.T) {
	k := newOpeningScene(t)
	k.app.greetings.left, k.app.scenes.left = []int{0}, []int{sceneNumber(t, "Mountain")}
	k.app.startNew()
	k.play(foldTime + sceneBlend + markFrame)
	strip := k.strip()
	ground := strip.RGBAAt(0, 0)
	inked := func(y int) (from, to int) {
		from = -1
		for x := range strip.Rect.Dx() {
			if strip.RGBAAt(x, y) != ground {
				if from < 0 {
					from = x
				}
				to = x
			}
		}
		return from, to
	}
	foot := strip.Rect.Dy() - 1 - sceneSeam - 1
	if from, to := inked(foot); to-from < columnWidth-4*sceneCell {
		t.Errorf("the foot of the scene goes from %d to %d, which is not as wide as the composer", from, to)
	}
	for y := range sceneGap {
		if from, _ := inked(y); from >= 0 {
			t.Errorf("the scene comes within %d points of the line", y)
		}
	}
}

// A scene moves while nothing is typed, in the window the person works in, and
// asks for no frame once it stops.
func TestASceneRestsWhileThePersonTypes(t *testing.T) {
	for name, c := range map[string]struct{ rest, wake func(*openingScene) }{
		"a draft": {func(k *openingScene) { k.app.draft.write("a task") }, func(k *openingScene) { k.app.draft.write("") }},
		"another app in front": {
			func(k *openingScene) { k.tt.SetWindowActive(false) },
			func(k *openingScene) { k.tt.SetWindowActive(true) },
		},
		"less motion": {func(k *openingScene) { k.tt.SetReduceMotion(true) }, func(k *openingScene) { k.tt.SetReduceMotion(false) }},
	} {
		t.Run(name, func(t *testing.T) {
			k := newOpeningScene(t)
			if !k.changes() {
				t.Fatal("the scene holds still in an empty conversation")
			}
			k.tt.SetFocused(false) // the caret blinks where the keyboard is
			c.rest(k)
			settle(k.tt)
			k.play(sceneBeat)
			if n := k.framesIn(10 * sceneBeat); n != 0 {
				t.Errorf("the window draws %d frames with its scene at rest", n)
			}
			if k.changes() {
				t.Error("the scene moves on")
			}
			c.wake(k)
			settle(k.tt)
			if !k.changes() {
				t.Error("the scene does not go on")
			}
		})
	}
}

// A scene that nobody answers rests after its turn, and plays again as the
// person comes back to the window.
func TestASceneRestsAfterItsTurn(t *testing.T) {
	k := newOpeningScene(t)
	k.tt.SetFocused(false)
	k.play(sceneTurn)
	settle(k.tt)
	if n := k.framesIn(sceneTurn); n != 0 {
		t.Errorf("the window draws %d frames after the scene's turn", n)
	}
	k.tt.SetWindowActive(false)
	settle(k.tt)
	k.tt.SetWindowActive(true)
	settle(k.tt)
	if !k.changes() {
		t.Error("the scene does not play again")
	}
}

// Each new conversation shows another scene.
func TestANewConversationShowsAnotherScene(t *testing.T) {
	k := newOpeningScene(t)
	first := k.strip()
	left := len(k.app.scenes.left)
	k.app.greetings.left = []int{0}
	k.app.startNew()
	k.play(foldTime + sceneBlend + markFrame)
	if len(k.app.scenes.left) != left-1 || bytes.Equal(first.Pix, k.strip().Pix) {
		t.Error("the second conversation shows the scene of the first")
	}
}

// A low window has no scene, and its line stands where it did over the composer.
func TestALowWindowShowsNoScene(t *testing.T) {
	k := newOpeningScene(t)
	for height, want := range map[float32]float32{sceneRoom: sceneHeight + sceneGap, sceneRoom - 1: startGap} {
		k.tt.Resize(rigWidth, height)
		settle(k.tt)
		k.play(sceneBeat)
		if got := float32(k.strip().Rect.Dy()); max(got-want, want-got) > 2 {
			t.Errorf("at %v points the line stands %v over the composer, want %v", height, got, want)
		}
	}
}

// sceneNumber is the number of a scene.
func sceneNumber(t *testing.T, name string) int {
	t.Helper()
	for i := range scenes.All {
		if scenes.All[i].Name == name {
			return i
		}
	}
	t.Fatalf("no scene %q", name)
	return 0
}

// TestSnapshotScenes draws the opening page with each scene.
func TestSnapshotScenes(t *testing.T) {
	for i, scene := range scenes.All {
		a := sampleApp()
		a.convs.selected.Set("")
		a.scenes.left = []int{i, i} // one for each appearance
		snap(t, "scene-"+scene.Name, snapWidth, snapHeight, a.View)
	}
}
