package window

import (
	"time"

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
