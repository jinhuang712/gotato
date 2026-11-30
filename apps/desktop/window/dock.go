package window

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/apps/desktop/timeline"
)

// The sizes of the blocks over the composer, in points.
const (
	// blockHead is the height of a block's first line, blockPad the room
	// left and right inside it, and blockFoot the room under its last line.
	blockHead = 34
	blockPad  = 12
	blockFoot = 10
	// stepRow is the height of one step of the progress, and queueRow of one
	// queued message.
	stepRow  = 24
	queueRow = 26
)

// dockBlocks builds what sits over the composer: a banner when something is
// wrong, the Agent's progress, and the messages that wait. The progress and
// the queue are two blocks, never one.
func (a *App) dockBlocks(c *ui.Context, cv *conversation) {
	if text, ground, ink := a.bannerText(cv); text != "" {
		ui.Text(c, text).Selectable().FontSize(sizeCaption).TextColor(ink).
			Padding(gapLoose, blockPad).Radius(radiusControl).Background(ground)
	}
	if cv == nil {
		return
	}
	a.dropped(c, cv)
	a.progress(c, cv)
	a.queueBlock(c, cv)
}

// lineStartFailed is the line over the composer while the Daemon is gone
// and a new one did not start.
const lineStartFailed = "The Daemon stopped and a new one did not start. Trying again."

// bannerText is the one line over the composer that says what is wrong, and
// its colors: what the last message could not do, in red; or a Daemon that
// does not answer or a missing key, in gray. It blocks nothing.
func (a *App) bannerText(cv *conversation) (text string, ground, ink ui.Color) {
	switch {
	case cv != nil && cv.problem != "":
		return cv.problem, a.look.badSoft, a.look.bad
	case a.problem != "":
		return a.problem, a.look.badSoft, a.look.bad
	case a.link != linkUp && a.startFailed:
		return lineStartFailed, a.look.fill, a.look.text2
	case a.link != linkUp || (cv != nil && cv.down):
		return "Reconnecting. Your draft is kept.", a.look.fill, a.look.text2
	case a.loaded && !a.catalog.KeySet:
		return "No API key. Add a provider's key to " + a.short(a.keyFile()) + ", then send again.", a.look.fill, a.look.text2
	}
	return "", ui.Color{}, ui.Color{}
}

// dropped builds a line for each queued message that was dropped, with why,
// and puts its text back into the composer on demand.
func (a *App) dropped(c *ui.Context, cv *conversation) {
	lost := cv.state.Dropped()
	if len(lost) == 0 {
		return
	}
	last := lost[len(lost)-1]
	ui.Row(c).Gap(gapLoose).Padding(gapTight, gapTight, gapTight, blockPad).Radius(radiusControl).Background(a.look.fill).Children(func() {
		ui.Text(c, "A queued message was not sent: "+strings.ReplaceAll(last.Why, "_", " ")).
			FontSize(sizeCaption).TextColor(a.look.text2).SingleLine().Grow(1).MinWidth(0)
		if last.Text != "" && a.textButton(c, "restore", "Restore draft", nil, nil).Clicked() {
			a.draft = last.Text
			cv.state.ClearDropped()
		}
		if a.iconButton(c, "dismiss-dropped", iconClose, "Dismiss").Clicked() {
			cv.state.ClearDropped()
		}
	})
}

// progress builds the Agent's progress: the steps it reported, one to a
// line, under a line with how many are done. It shows only when steps were
// reported, unfolds while a Run goes and folds to one line once it settled.
func (a *App) progress(c *ui.Context, cv *conversation) {
	sem := cv.state.Semantic()
	if len(sem.Steps) == 0 {
		return
	}
	a.block(c).Children(func() {
		a.fold(c, folding{key: "progress", open: !cv.progressFolded()}, func(turn float32) {
			a.progressHead(c, cv, turn)
		}, func() {
			ui.Column(c).Padding(0, blockPad, blockFoot, blockPad).Children(func() {
				for _, step := range sem.Steps {
					a.step(c, step)
				}
			})
		})
	})
}

// progressHead builds the first line of the progress: its name, or the step
// under way when it is folded, then the steps done and the fold, whose
// chevron turns as far as turn says the steps are open.
func (a *App) progressHead(c *ui.Context, cv *conversation, turn float32) {
	sem, folded := cv.state.Semantic(), cv.progressFolded()
	head := ui.ButtonBase(c.Key("progress-head")).Height(blockHead).PaddingX(blockPad).Label("Progress")
	head.Children(func() {
		ui.Row(c).FillWidth().Gap(gapLoose + 2).Children(func() {
			title, ink := "Progress", a.look.text2
			if now, ok := current(sem); ok && folded {
				title, ink = now, a.look.text
			}
			ui.Text(c, title).FontSize(sizeUI).TextColor(ink).SingleLine().Grow(1).MinWidth(0)
			ui.Text(c, fmt.Sprintf("%d of %d", sem.Done(), len(sem.Steps))).FontSize(sizeCaption).TextColor(a.look.muted).
				SingleLine().FontFeatures("tnum")
			ui.Icon(c, iconFold).Size(iconSize-3, iconSize-3).TextColor(a.look.muted).Rotate(halfTurn * (1 - turn))
		})
	})
	if head.Clicked() {
		cv.folded = !cv.folded
	}
}

// halfTurn is how far the progress's chevron turns as its steps open, in
// degrees: down while folded, up while open.
const halfTurn = 180

// progressFolded reports whether the progress shows as one line: it is
// unfolded while a Run goes and folded once it settled, unless the person
// turned that around.
func (cv *conversation) progressFolded() bool {
	return cv.state.Run().Running == cv.folded
}

// current is the label of the step under way.
func current(sem timeline.Semantic) (string, bool) {
	for _, s := range sem.Steps {
		if s.State == timeline.StepState(contract.StepInProgress) {
			return s.Label, true
		}
	}
	return "", false
}

// step builds one step: a mark of its state and its label. A done step is
// struck through.
func (a *App) step(c *ui.Context, s timeline.Step) {
	mark, ink := iconTodo, a.look.text2
	switch s.State {
	case timeline.StepState(contract.StepDone):
		mark, ink = iconDone, a.look.muted
	case timeline.StepState(contract.StepInProgress):
		mark, ink = iconNow, a.look.text
	case timeline.StepState(contract.StepBlocked), timeline.StepInterrupted:
		mark, ink = iconAlert, a.look.warn
	}
	ui.Row(c).Height(stepRow).Gap(gapLoose).Children(func() {
		ui.Icon(c, mark).Size(iconSize, iconSize).TextColor(ink)
		label := ui.Text(c, s.Label).FontSize(sizeUI).TextColor(ink).SingleLine().Grow(1).MinWidth(0)
		switch s.State {
		case timeline.StepState(contract.StepDone):
			label.Strikethrough()
		case timeline.StepState(contract.StepInProgress):
			label.FontWeight(weightMedium)
		}
	})
}

// queueBlock builds the messages that wait for the Run: one line each, cut to
// one line of text, in a block of their own on the composer.
func (a *App) queueBlock(c *ui.Context, cv *conversation) {
	waiting := cv.state.Queue()
	if len(waiting) == 0 {
		return
	}
	a.block(c).Padding(0, blockPad, blockFoot-4, blockPad).Children(func() {
		ui.Row(c).Height(blockHead - 4).Children(func() {
			ui.Text(c, "Queued").FontSize(sizeUI).TextColor(a.look.text2)
		})
		for _, m := range waiting {
			a.queueLine(c, m)
		}
	})
}

// queueLine builds one queued message: its text, and when it is taken if
// that is not the next step.
func (a *App) queueLine(c *ui.Context, m timeline.Queued) {
	text := m.Text
	if text == "" {
		text = "A message sent from another window"
	}
	ui.Row(c).Height(queueRow).Gap(gapLoose + 2).Children(func() {
		ui.Text(c, text).FontSize(sizeUI).TextColor(a.look.text).SingleLine().Grow(1).MinWidth(0)
		if note := queueNote(string(m.Source)); note != "" {
			ui.Text(c, note).FontSize(sizeCaption).TextColor(a.look.muted).SingleLine()
		}
	})
}
