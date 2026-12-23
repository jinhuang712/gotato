package window

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// foldTime is how long a fold takes to open or to close, and fadeTime how
// long a fade in place takes.
const (
	foldTime = 200 * time.Millisecond
	fadeTime = 160 * time.Millisecond
)

// foldMotion is how a fold, and what moves with one, goes to its place, and
// fadeMotion how what only fades does.
var (
	foldMotion = ui.Animation{Duration: foldTime, Ease: ui.EaseOut}
	fadeMotion = ui.Animation{Duration: fadeTime, Ease: ui.EaseOut, NonMotion: true}
)

// foldChevronSize is the size of a fold chevron icon, in points.
const foldChevronSize = iconSize - 4

// foldChevron builds the chevron of a line that work folds to, which turns
// as far as shown says the lines are open.
func foldChevron(shown *ui.Animated) {
	ui.Icon(iconChevronRight).Style(s.Width(foldChevronSize), s.Height(foldChevronSize), ui.LivePose(func() s.Transform {
		return s.Transform{Rotate: quarterTurn * shown.Get()}
	}))
}

// quarterTurn is how far a chevron turns as what it folds opens, in
// degrees.
const quarterTurn = 90

// panelMotion is how a panel opens from its button and closes back into
// it: it fades in as it comes a little way out of the button, and fades
// out the way it came, a little faster.
var panelMotion = s.Of(
	ui.Animate(&ui.Transition{
		Animation:    ui.Animation{Duration: panelTime, Ease: ui.EaseOut},
		ExitDuration: panelExitTime,
		Flip:         true,
		Colors:       true, Opacity: true, Radius: true, Shadow: true, Pose: true, Position: true, Size: true,
	}),
	s.Enter(s.Opacity(0), s.Y(-panelRise), s.Scale(panelScale)),
	s.Exit(s.Opacity(0), s.Y(-panelRise), s.Scale(panelScale)),
)

// How a panel opens: over panelTime, from panelRise points nearer its
// button and at panelScale of its size; it closes over panelExitTime.
const (
	panelTime     = 160 * time.Millisecond
	panelExitTime = 110 * time.Millisecond
	panelRise     = 6
	panelScale    = 0.98
)

// pillMotion is how a pill comes and goes: it fades,
// rising a little as it comes.
var pillMotion = s.Of(
	s.Enter(s.Opacity(0), s.Y(pillRise)),
	s.Exit(s.Opacity(0), s.Y(pillRise)),
	ui.Animate(&ui.Transition{Animation: foldMotion, Opacity: true, Pose: true}),
)

// pillRise is how far the pill rises as it comes, in points.
const pillRise = 6

// The sizes and corner radii of the completion and failure marks, in points.
const (
	tickRound  = 13
	tickRadius = tickRound / 2.0
	tickSize   = 12
	failSize   = 7
	failRadius = failSize / 2.0
)

// iconTick is the tick in the mark of a result that is new.
var iconTick = icon(`<path d="m4.6 8.3 2.3 2.3 4.5-4.9"/>`)

// stateMark builds the mark of a state: moving arcs, a tick or a dot,
// each with the state's word, so that color alone never tells it. An idle card
// has none.
func (k *kit) stateMark(state cardState) {
	var mark ui.Element
	ink := cardSigns[state].ink
	switch state {
	case cardRunning:
		mark = twinMark.element(headIcon)
	case cardDone:
		mark = ui.Box().Style(s.Width(tickRound), s.Height(tickRound), s.Radius(tickRadius), s.Background(ink), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(iconTick).Style(s.Width(tickSize), s.Height(tickSize), s.TextColor(k.look.chrome))
		})
	case cardFailed:
		mark = ui.Box().Style(s.Width(failSize), s.Height(failSize), s.Radius(failRadius), s.Background(ink))
	default:
		return
	}
	mark.Label(cardSigns[state].name)
}
