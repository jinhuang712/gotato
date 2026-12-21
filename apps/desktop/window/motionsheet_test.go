package window

import (
	"fmt"
	"html/template"
	"image"
	"image/draw"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// motionDir names the directory the motion sheet's frames are written to. It
// is unset in a normal test run, which then records nothing.
const motionDir = "GOTATO_MOTION_DIR"

// The frames of a motion, each a sixtieth of a second: still ones before
// what starts it, at most so many after, and still ones once it rests.
const (
	motionFrame  = time.Second / 60
	motionBefore = 12
	motionMost   = 150
	motionRest   = 30
)

// scene is one motion of the window, as the motion sheet plays it in a loop.
type scene struct {
	name string
	// make builds the window up to the moment before the motion, and
	// returns its tester, the part of the window to keep in DIPs (all of it
	// when empty), and what starts the motion. act may roll frames between
	// its steps.
	make func(t *testing.T) (tt *ui.Tester, cut ui.Rect, act func(roll func(frames int)))
	// lasts is how long a motion that never rests, such as a pulse, is
	// recorded for after it starts.
	lasts time.Duration
}

// sceneShot is one recorded scene as the sheet shows it.
type sceneShot struct {
	Name, Title, Note string
	Frames            int
}

// The motion sheet: every motion of the window, frame by frame, and a page,
// index.html, that plays each in a loop at its speed and four times slower.
func TestMotionSheet(t *testing.T) {
	dir := os.Getenv(motionDir)
	// It records only for the sheet; the motion tests check what moves.
	if dir == "" {
		return
	}
	var shots []sceneShot
	for _, sc := range append(coreScenes(), moreScenes()...) {
		t.Run(sc.name, func(t *testing.T) {
			says := sceneSays[sc.name]
			shots = append(shots, sceneShot{Name: sc.name, Title: says[0], Note: says[1], Frames: recordScene(t, dir, sc)})
		})
	}
	page, err := os.Create(filepath.Join(dir, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if err := sheetPage.Execute(page, shots); err != nil {
		t.Fatal(err)
	}
	if err := page.Close(); err != nil {
		t.Fatal(err)
	}
}

// recordScene writes the frames of a scene as dir/name-NNN.png and returns
// how many it wrote.
func recordScene(t *testing.T, dir string, sc scene) int {
	t.Helper()
	tt, cut, act := sc.make(t)
	tt.SetScale(snapScale)
	tt.Frame()
	n := 0
	shoot := func() {
		writePNG(t, filepath.Join(dir, fmt.Sprintf("%s-%03d.png", sc.name, n)), motionCut(tt, cut))
		n++
	}
	roll := func(frames int) {
		for range frames {
			tt.Advance(motionFrame)
			shoot()
		}
	}
	roll(motionBefore)
	act(roll)
	if sc.lasts > 0 {
		roll(int(sc.lasts / motionFrame))
		return n
	}
	for still, i := 0, 0; still < motionRest && i < motionMost; i++ {
		roll(1)
		if tt.Animating() {
			still = 0
		} else {
			still++
		}
	}
	return n
}

// motionCut is the part cut of the window tt drew last, in DIPs, or all of
// it when cut is empty.
func motionCut(tt *ui.Tester, cut ui.Rect) *image.RGBA {
	img := tt.Image()
	r := img.Bounds()
	if cut.W > 0 {
		s := float32(snapScale)
		r = image.Rect(int(cut.X*s), int(cut.Y*s), int((cut.X+cut.W)*s), int((cut.Y+cut.H)*s)).Intersect(img.Bounds())
	}
	frame := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(frame, frame.Bounds(), img, r.Min, draw.Src)
	return frame
}

// sceneSays is what the sheet says of each scene: its title, and what to
// look at.
var sceneSays = map[string][2]string{
	"fold-opens":      {"Worked unfolds", "A click opens the work and a second closes it; a fold takes 200 ms."},
	"work-folds":      {"The work folds as the reply starts", "The model starts to write its answer."},
	"reply-streams":   {"A reply streams", "Words show as they arrive, with no fade."},
	"card-arrives":    {"The progress card arrives", "The first call brings the card over the composer, a spring of 420 ms; the message stays."},
	"brief-roll":      {"Brief work rolls to the next call", "One line under Working rolls up in 200 ms."},
	"live-pulse":      {"The Working mark", "A blue trail loops every 1.5 seconds while the Run goes."},
	"sidebar":         {"The sidebar slides", "Hidden and brought back."},
	"composer-moves":  {"The composer moves to the foot", "The first message of a new conversation."},
	"button":          {"A button under the pointer", "Hover, press, release, leave."},
	"efforts":         {"The effort menu", "Opens, and closes on a pick."},
	"effort-fades":    {"The effort follows the model", "Keeps to a longer name, and fades for a model with no effort."},
	"message-glides":  {"A sent message glides to the top", "A second message in a conversation that ended."},
	"jump-pill":       {"The pill to the end", "Shows once the view scrolls up, and takes it back to the end."},
	"message-bar":     {"A message's bar", "Shows under a message the pointer is over."},
	"card-size":       {"A card takes another size", "A spring of 420 ms with no bounce."},
	"card-drag":       {"A card is dragged", "It goes to its spot and the others make room, a spring of 340 ms."},
	"attach-fade":     {"Files handed over fade in", "160 to 200 ms."},
	"selector-panel":  {"The model selector", "Opens and closes."},
	"outline-panel":   {"The outline", "Opens and closes."},
	"greeting":        {"The greeting is typed", "The line a new conversation opens with."},
	"segment-thumb":   {"A segmented control's thumb", "Slides to the way clicked."},
	"side-mark-pulse": {"A running conversation's mark", "Two moving arcs loop every 1.5 seconds while the Run goes."},
	"side-card-fade":  {"A sidebar card's ground", "Fades to the color of its new state."},
}

// sheetPage is the motion sheet's page: each scene twice, at its speed and
// four times slower, each frame for a sixtieth of a second, in a loop.
var sheetPage = template.Must(template.New("sheet").Parse(`<!DOCTYPE html>
<html lang="en">
<meta charset="utf-8">
<title>The motions of the window</title>
<style>
  body { font: 15px -apple-system, sans-serif; margin: 32px; color: #222; background: #f4f4f4; }
  h1 { font-size: 20px; margin: 0 0 4px; }
  .lead { color: #555; margin: 0 0 20px; }
  .grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(620px, 1fr)); gap: 16px; }
  .scene { background: #fff; border: 1px solid #e2e2e2; border-radius: 10px; padding: 12px 14px; }
  .scene h2 { font-size: 15px; margin: 0; }
  .scene p { margin: 2px 0 10px; color: #666; font-size: 13px; }
  .loops { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; align-items: start; }
  figure { margin: 0; }
  figure img { width: 100%; display: block; border: 1px solid #eee; border-radius: 4px; }
  figcaption { font-size: 12px; color: #888; margin-top: 4px; }
</style>
<h1>The motions of the window</h1>
<p class="lead">Drawn offscreen, a frame each sixtieth of a second, in a loop: still for 200 ms, then the motion, then still for 500 ms once it rests.</p>
<div class="grid">
{{range .}}<section class="scene"><h2>{{.Title}}</h2><p>{{.Note}}</p><div class="loops">
<figure><img data-scene="{{.Name}}" data-n="{{.Frames}}" data-slow="1"><figcaption>At its speed</figcaption></figure>
<figure><img data-scene="{{.Name}}" data-n="{{.Frames}}" data-slow="4"><figcaption>Four times slower</figcaption></figure>
</div></section>
{{end}}</div>
<script>
const frame = 1000 / 60;
const players = [...document.querySelectorAll('img[data-scene]')].map(img => {
  const n = +img.dataset.n, slow = +img.dataset.slow;
  const srcs = [...Array(n).keys()].map(i => img.dataset.scene + '-' + String(i).padStart(3, '0') + '.png');
  srcs.forEach(s => { new Image().src = s; });
  return { img, n, slow, srcs, shown: -1 };
});
const start = performance.now();
function tick(now) {
  for (const p of players) {
    const i = Math.floor((now - start) / (frame * p.slow)) % p.n;
    if (i !== p.shown) { p.img.src = p.srcs[i]; p.shown = i; }
  }
  requestAnimationFrame(tick);
}
requestAnimationFrame(tick);
</script>
</html>
`))
