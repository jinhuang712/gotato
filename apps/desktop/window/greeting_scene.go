package window

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/window/scenes"
)

// The scene on the composer of a new conversation, in points and in columns.
const (
	// sceneCell is from one cell to the next, and sceneSeam the bare part of it.
	sceneCell = 6
	sceneSeam = 1
	// sceneHalf is the columns to each side of the middle one, which are as wide
	// as the composer, and sceneFade those over which each end fades out.
	sceneHalf = 54
	sceneFade = 34
	// sceneGap is the room between the line of a new conversation and its scene.
	sceneGap = 10
	// sceneRoom is the least height of the window's content with a scene in it. A
	// lower one keeps its room for the composer.
	sceneRoom = 420

	sceneHeight = scenes.Rows * sceneCell
)

const (
	// sceneBeat is the time from one step of a scene to the next, and sceneBlend
	// how long the cells take to become what they are next. They rest in between.
	sceneBeat  = 340 * time.Millisecond
	sceneBlend = 200 * time.Millisecond
	// sceneTurn is how long a scene plays before it rests, so that a window left
	// open all day costs nothing.
	sceneTurn = time.Minute
)

// scenic says the window has the room for a scene. A binding that calls it
// follows the size of the window.
func (a *App) scenic() bool { return !under(a.room.size.Get().Height, sceneRoom) }

// scenery builds the scene that lies on the composer of a new conversation,
// another one each time. It plays for sceneTurn while the person has yet to type,
// in the window they work in, and again as they come back to it.
func (a *App) scenery() {
	active := ui.Current().WindowActive()
	moves := ui.NewMemo(func() bool { return active.Get() && a.draft.Get() == "" })
	ui.DynamicOn(a.started.Get, func(int) {
		play := &scenePlay{scene: &scenes.All[a.scenes.draw(len(scenes.All))], moves: moves}
		ui.Show(a.scenic, func() {
			box := ui.Box().IgnoreInput(true).AccessHidden(true).Style(s.Grow(1), s.MinWidth(0), s.MaxWidth(columnWidth), s.Height(sceneHeight), s.NoShrink(true)).Draw(play.draw)
			ui.Watch(moves.Get, func(bool, bool) {
				play.until = time.Time{}
				box.Repaint()
			})
		})
	})
}

// scenePlay is one scene as it plays.
type scenePlay struct {
	scene *scenes.Scene
	// moves says the scene may go on, and until when it does: the zero time is
	// sceneTurn from the next frame. One that does not go on rests at its beat.
	moves ui.Reader[bool]
	until time.Time
	// beat is the step it is at, and turned when it came to it.
	beat   int
	turned time.Time
	// was and is are the cells of the beat before and of this one, for half
	// columns to each side. Every frame between two beats draws from them.
	was, is *scenes.Field
	half    int
}

// draw paints the scene as it is now, and asks for the next frame only while
// cells change or another beat is to come.
func (v *scenePlay) draw(p *ui.Painter, r ui.Rect) {
	half := min(sceneHalf, (int(r.W/sceneCell)-1)/2)
	if half < 1 {
		return
	}
	if p.ReduceMotion() {
		still := v.scene.At(v.scene.Still, half)
		paintScene(p, r, still, still, 1)
		return
	}
	now := p.Now()
	if v.until.IsZero() {
		v.until = now.Add(sceneTurn)
	}
	moves := v.moves.Peek() && now.Before(v.until)
	if v.turned.IsZero() {
		// The composer is still on its way to its place.
		v.turned = now.Add(foldTime)
	}
	age := now.Sub(v.turned)
	if age < 0 {
		p.RepaintAfter(-age)
		return
	}
	if age >= sceneBeat && moves {
		v.beat, v.turned, v.is, age = v.beat+1, now, nil, 0
	}
	switch {
	case age < sceneBlend:
		p.RepaintAfter(min(markFrame, sceneBlend-age))
	case moves:
		p.RepaintAfter(sceneBeat - age)
	}
	v.lay(half)
	paintScene(p, r, v.was, v.is, ease(float64(age)/float64(sceneBlend), 0, 1))
}

// lay works out the cells of the beat, once for each beat and width. The first
// beat comes out of an empty field.
func (v *scenePlay) lay(half int) {
	if v.is != nil && v.half == half {
		return
	}
	v.half, v.is = half, v.scene.At(v.beat, half)
	if v.beat == 0 {
		v.was = scenes.Empty(half)
		return
	}
	v.was = v.scene.At(v.beat-1, half)
}

// paintScene paints the cells u of the way from one beat to the next, with their
// foot on the lower edge of r and fainter toward both ends.
func paintScene(p *ui.Painter, r ui.Rect, was, is *scenes.Field, u float64) {
	const side = sceneCell - sceneSeam
	half := is.Half()
	fade := min(sceneFade, half)
	ink := p.Theme().Resolve(colors.text)
	left := r.X + (r.W-float32(2*half+1)*sceneCell+sceneSeam)/2
	top := r.Y + r.H - sceneHeight
	for x := -half; x <= half; x++ {
		near := min(1, float64(half+1-max(x, -x))/float64(fade))
		for y := range scenes.Rows {
			cell := was.Cell(x, y).Toward(is.Cell(x, y), u)
			if cell.Ink == 0 {
				continue
			}
			at := ui.Rect{X: left + float32(x+half)*sceneCell, Y: top + float32(y)*sceneCell, W: side, H: side}
			p.Fill(at, ink.Mix(markBlue, float32(cell.Blue)).Alpha(float32(cell.Ink*near)), side*markCornerRatio)
		}
	}
}
