package window

import (
	"math/rand/v2"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// greetings are the lines a new conversation opens with, one at a time. Each
// is true for anyone, at any hour and for any task, and fits the narrowest
// window.
var greetings = []string{
	"What needs doing?",
	"What’s next?",
	"What are we working on?",
	"Where do we start?",
	"What are we making?",
	"What’s the plan?",
	"What should we sort out?",
	"What’s first?",
	"What’s the job?",
	"What’s the goal?",
	"What’s on the list?",
	"What’s on your plate?",
	"What’s on your desk?",
	"What are you after?",
	"What are we building?",
	"What are we fixing?",
	"What are we solving?",
	"What are we writing?",
	"What are we looking for?",
	"What needs a fix?",
	"What needs finishing?",
	"What needs a second look?",
	"What needs tidying?",
	"What needs checking?",
	"What needs an answer?",
	"What’s in the way?",
	"What’s taking too long?",
	"What’s the question?",
	"What’s the puzzle?",
	"What’s the tricky part?",
	"What’s the first step?",
	"What’s the idea?",
	"What’s stuck?",
	"What’s missing?",
	"What’s waiting?",
	"What’s broken?",
	"What’s due?",
	"What would help?",
	"What shall we tackle?",
	"What matters most?",
	"What’s it going to be?",
	"Where to?",
	"Which one first?",
	"Who needs a reply?",
	"When is it due?",
	"Start anywhere.",
	"Ready when you are.",
	"Over to you.",
	"Go ahead.",
	"All yours.",
	"Take your time.",
	"One thing at a time.",
	"Start small.",
	"Start with the hard part.",
	"Start with the easy one.",
	"Begin in the middle.",
	"A rough idea is enough.",
	"Half an idea will do.",
	"Use your own words.",
	"Any order is fine.",
	"Messy is fine.",
	"No job too small.",
	"Big or small, start here.",
	"Blank page, no pressure.",
	"Name the first thing.",
	"Point me at it.",
	"Let’s begin.",
	"Let’s take a look.",
	"Let’s sort it out.",
	"Let’s figure it out.",
	"Let’s make something.",
	"Let’s finish something.",
	"Shall we?",
	"Need a hand?",
	"Got something tedious?",
	"Got a hot potato?",
	"Small potatoes welcome.",
	"Hand me the boring part.",
	"What’s the boring bit?",
	"What’s been nagging you?",
	"What did you put off?",
	"What’s the worst of it?",
	"Where does it hurt?",
	"Where’s the mess?",
	"Show me the mess.",
	"Too many tabs open?",
	"Too much to read?",
	"Spreadsheet trouble?",
	"Lost a file?",
	"Something to untangle?",
	"Something to look up?",
	"Something to write?",
	"Something to compare?",
	"Something to clean up?",
	"Dreading something?",
	"Rather be outside?",
	"Coffee first?",
	"The kettle’s on.",
	"Sleeves rolled up.",
	"Pencils sharpened.",
}

// deck gives the numbers of a list in a random order, and each once before any
// comes again.
type deck struct{ left []int }

// draw takes the next of n.
func (d *deck) draw(n int) int {
	if len(d.left) == 0 {
		d.left = rand.Perm(n)
	}
	next := d.left[0]
	d.left = d.left[1:]
	return next
}

// typed builds a greeting that is typed letter by letter, with a caret that
// fades once the line is whole. Each letter comes at its place in the whole
// line, so the line does not move as it grows. It waits while Settings shows
// in its place, and a desktop that asks for less motion shows it whole at
// once.
func (a *App) typed(line string) {
	letters := []rune(line)
	count := ui.NewAnimated(0, ui.Animation{Duration: time.Duration(len(letters)) * letterTime, Ease: ui.Linear, Delay: foldTime})
	ui.Watch(a.panes.on(paneBody), func(shows, _ bool) {
		if shows {
			count.Set(float32(len(letters)))
		}
	})
	caret := ui.AnimateTo(func() float32 {
		if count.Settled() {
			return 0
		}
		return 1
	}, fadeMotion)
	shaped := ui.ShapeText(line, greetingStyle, 0)
	ui.Row().Label(line).Style(s.NoShrink(true), s.Width(shaped.Width), s.Height(shaped.Height)).Children(func() {
		ui.Text(func() string { return string(letters[:int(count.Get())]) }).Style(greetingStyle, s.SingleLine(true), s.NoShrink(true))
		ui.Box().Key("caret").Style(s.NoShrink(true), s.Width(caretWidth), s.Height(greetingSize), s.Margin(0, 0, 0, caretGap), s.Radius(caretWidth/2), s.Background(colors.text), s.Opacity(caret.Get))
	})
}

// letterTime is the time between two letters of a greeting. It starts once
// the composer is at its place.
const letterTime = 40 * time.Millisecond

// The caret of a greeting, in points.
const (
	caretWidth = 2
	caretGap   = 3
)

// The size of a greeting and the room between its letters are in points.
const (
	greetingSize     = 22
	greetingWeight   = 600
	greetingTracking = -0.45
)

// greetingStyle sets a greeting as the one large text of the window, heavy and
// tight.
var greetingStyle = s.Of(s.FontSize(greetingSize), s.FontWeight(s.Weight(greetingWeight)), s.LetterSpacing(greetingTracking))

// greeting builds the top of a new conversation: one line, a little over the
// middle of the pane, and under it a scene that lies on the composer. Nothing
// else is on it.
func (a *App) greeting() {
	ui.Box().Style(s.Grow(1))
	ui.Row().Style(s.NoShrink(true), s.Justify(s.Center), s.Dynamic(func() s.Attr { return s.Padding(0, dockPad, a.greetingGap(), dockPad) })).Children(func() {
		ui.DynamicOn(a.started.Get, func(int) { a.typed(greetings[a.greetings.draw(len(greetings))]) })
	})
	ui.Row().Style(s.NoShrink(true), s.Justify(s.Center), s.Padding(0, dockPad)).Children(a.scenery)
}

// greetingGap is the room under the line of a new conversation: over its scene,
// or over the composer in a window too low for one.
func (a *App) greetingGap() float32 {
	if a.scenic() {
		return sceneGap
	}
	return startGap
}

// startHeight is the height the top of a new conversation takes before the
// free room is shared out, and 0 in a conversation. A binding that calls it
// follows which conversation is open and the room of the window.
func (a *App) startHeight() float32 {
	if a.convs.current() != nil {
		return 0
	}
	height := ui.ShapeText(greetings[0], greetingStyle, 0).Height + a.greetingGap()
	if a.scenic() {
		height += sceneHeight
	}
	return height
}

// startGap is the room between the line a new conversation opens with and the
// composer, in points.
const startGap = 22
