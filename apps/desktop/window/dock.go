package window

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/timeline"
	"github.com/jinhuang712/gotato/harness/contract"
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
// the queue are two blocks, never one. Each shows while it has something to
// show, in the open conversation.
func (a *App) dockBlocks() {
	a.banner()
	a.dropped()
	a.progress()
	a.queueBlock()
}

// lineStartFailed is the line over the composer while the Daemon is gone
// and a new one did not start.
const lineStartFailed = "The Daemon stopped and a new one did not start. Trying again."

// bannerLine is the one line over the composer that says what is wrong, and
// whether it is a problem of the last message, shown in red, or a state of
// the link or the keys, shown in gray.
type bannerLine struct {
	text string
	bad  bool
}

// banner builds the bannerLine over the composer while there is one. It
// blocks nothing.
func (a *App) banner() {
	line := ui.NewMemo(func() bannerLine { return a.bannerText(a.conv()) })
	ui.Show(func() bool { return line.Get().text != "" }, func() {
		ui.Text(func() string { return line.Get().text }).Selectable().
			Style(s.FontSize(sizeCaption), s.Padding(gapLoose, blockPad), s.Radius(radiusControl), s.TextColor(a.look.text2), s.Background(a.look.fill),
				s.When(func() bool { return line.Get().bad }, s.TextColor(a.look.bad), s.Background(a.look.badSoft)))
	})
}

// bannerText is the bannerLine of a conversation, or of a new one when cv
// is nil: what the last message could not do; or a Daemon that does not
// answer or a missing key. A binding that calls it follows what it reads.
func (a *App) bannerText(cv *conversation) bannerLine {
	switch {
	case cv != nil && cv.problem.Get() != "":
		return bannerLine{cv.problem.Get(), true}
	case a.problem.Get() != "":
		return bannerLine{a.problem.Get(), true}
	case a.link.Get() != linkUp && a.startFailed.Get():
		return bannerLine{text: lineStartFailed}
	case a.link.Get() != linkUp || (cv != nil && cv.down.Get()):
		return bannerLine{text: "Reconnecting. Your draft is kept."}
	case a.loaded.Get() && !a.catalog.Get().KeySet:
		return bannerLine{text: "No API key. Add a provider's key to " + a.short(a.keyFile()) + ", then send again."}
	}
	return bannerLine{}
}

// lastDropped is the last queued message of the open conversation that was
// dropped, if any. A binding that calls it follows the conversation's
// Events.
func (a *App) lastDropped() (timeline.Queued, bool) {
	cv := a.conv()
	if cv == nil {
		return timeline.Queued{}, false
	}
	lost := cv.state().Dropped()
	if len(lost) == 0 {
		return timeline.Queued{}, false
	}
	return lost[len(lost)-1], true
}

// clearDropped forgets the dropped messages of the open conversation.
func (a *App) clearDropped() {
	if cv := a.conv(); cv != nil {
		cv.live.Peek().ClearDropped()
		cv.live.Notify()
	}
}

// dropped builds a line for the last queued message that was dropped, with
// why, and puts its text back into the composer on demand.
func (a *App) dropped() {
	shown := func() bool { _, ok := a.lastDropped(); return ok }
	ui.Show(shown, func() {
		ui.Row().Style(s.Gap(gapLoose), s.Padding(gapTight, gapTight, gapTight, blockPad), s.Radius(radiusControl), s.Background(a.look.fill)).Children(func() {
			why := func() string {
				last, _ := a.lastDropped()
				return "A queued message was not sent: " + strings.ReplaceAll(last.Why, "_", " ")
			}
			ui.Text(why).Style(s.FontSize(sizeCaption), s.TextColor(a.look.text2), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
			ui.Show(func() bool { last, _ := a.lastDropped(); return last.Text != "" }, func() {
				a.textButton("restore", "Restore draft", nil, nil).OnClick(func() {
					cv := a.conv()
					if cv == nil {
						return
					}
					if lost := cv.live.Peek().Dropped(); len(lost) > 0 {
						a.draft.Set(lost[len(lost)-1].Text)
					}
					a.clearDropped()
				})
			})
			a.iconButton("dismiss-dropped", iconClose, "Dismiss").OnClick(a.clearDropped)
		})
	})
}

// semantic is what the Agent reported in the open conversation, and none
// in a new one. A binding that calls it follows the conversation's Events.
func (a *App) semantic() timeline.Semantic {
	if cv := a.conv(); cv != nil {
		return cv.state().Semantic()
	}
	return timeline.Semantic{}
}

// numberedStep is a step of the progress with its place among the steps,
// which keys its row.
type numberedStep struct {
	at   int
	step timeline.Step
}

// progress builds the Agent's progress: the steps it reported, one to a
// line, under a line with how many are done. It shows only when steps were
// reported, unfolds while a Run goes and folds to one line once it settled.
func (a *App) progress() {
	ui.Show(func() bool { return len(a.semantic().Steps) > 0 }, func() {
		a.block().Children(func() {
			open := func() bool {
				cv := a.conv()
				return cv != nil && !cv.progressFolded()
			}
			a.fold(folding{key: "progress", open: open}, a.progressHead, func() {
				ui.Column().Style(s.Padding(0, blockPad, blockFoot, blockPad)).Children(func() {
					ui.For(a.numberedSteps, func(n numberedStep) int { return n.at }, func(n numberedStep) {
						a.step(n.step)
					})
				})
			})
		})
	})
}

// numberedSteps is the steps of the open conversation, each with its place.
func (a *App) numberedSteps() []numberedStep {
	steps := a.semantic().Steps
	out := make([]numberedStep, len(steps))
	for i, st := range steps {
		out[i] = numberedStep{i, st}
	}
	return out
}

// progressHead builds the first line of the progress: its name, or the step
// under way when it is folded, then the steps done and the fold, whose
// chevron turns as far as shown says the steps are open.
func (a *App) progressHead(shown *ui.Animated) {
	now := func() (string, bool) {
		cv := a.conv()
		if cv == nil || !cv.progressFolded() {
			return "", false
		}
		return current(a.semantic())
	}
	title := func() string {
		if label, ok := now(); ok {
			return label
		}
		return "Progress"
	}
	count := func() string {
		sem := a.semantic()
		return fmt.Sprintf("%d of %d", sem.Done(), len(sem.Steps))
	}
	turn := func() float32 { return halfTurn * (1 - shown.Get()) }
	ui.ButtonBase().Key("progress-head").Label("Progress").Style(s.Height(blockHead), s.Padding(0, blockPad, 0, blockPad)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(gapLoose+2)).Children(func() {
			ui.Text(title).Style(s.FontSize(sizeUI), s.TextColor(a.look.text2), s.SingleLine(true), s.Grow(1), s.MinWidth(0),
				s.When(func() bool { _, ok := now(); return ok }, s.TextColor(a.look.text)))
			ui.Text(count).Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.SingleLine(true), s.FontFeatures("tnum"))
			ui.Icon(iconFold).Style(s.Width(iconSize-3), s.Height(iconSize-3), s.TextColor(a.look.muted), s.Rotate(turn))
		})
	}).OnClick(func() {
		if cv := a.conv(); cv != nil {
			cv.folded.Set(!cv.folded.Peek())
		}
	})
}

// halfTurn is how far the progress's chevron turns as its steps open, in
// degrees: down while folded, up while open.
const halfTurn = 180

// progressFolded reports whether the progress shows as one line: it is
// unfolded while a Run goes and folded once it settled, unless the person
// turned that around. A binding that calls it follows both.
func (cv *conversation) progressFolded() bool {
	return cv.state().Run().Running == cv.folded.Get()
}

// current is the label of the step under way.
func current(sem timeline.Semantic) (string, bool) {
	for _, st := range sem.Steps {
		if st.State == timeline.StepState(contract.StepInProgress) {
			return st.Label, true
		}
	}
	return "", false
}

// step builds one step: a mark of its state and its label. A done step is
// struck through, and the step under way is set heavier.
func (a *App) step(st timeline.Step) {
	mark, ink := iconTodo, a.look.text2
	var stress s.Attr
	switch st.State {
	case timeline.StepState(contract.StepDone):
		mark, ink, stress = iconDone, a.look.muted, s.Strikethrough(true)
	case timeline.StepState(contract.StepInProgress):
		mark, ink, stress = iconNow, a.look.text, s.FontWeight(s.Weight(weightMedium))
	case timeline.StepState(contract.StepBlocked):
		mark, ink = iconAlert, a.look.warn
	}
	ui.Row().Style(s.Height(stepRow), s.Gap(gapLoose)).Children(func() {
		ui.Icon(mark).Style(s.Width(iconSize), s.Height(iconSize), s.TextColor(ink))
		ui.Text(st.Label).Style(s.FontSize(sizeUI), s.TextColor(ink), s.SingleLine(true), s.Grow(1), s.MinWidth(0), stress)
	})
}

// queued is the messages that wait for the Run of the open conversation. A
// binding that calls it follows the conversation's Events.
func (a *App) queued() []timeline.Queued {
	if cv := a.conv(); cv != nil {
		return cv.state().Queue()
	}
	return nil
}

// queueBlock builds the messages that wait for the Run: one line each, cut to
// one line of text, in a block of their own on the composer.
func (a *App) queueBlock() {
	ui.Show(func() bool { return len(a.queued()) > 0 }, func() {
		a.block().Style(s.Padding(0, blockPad, blockFoot-4, blockPad)).Children(func() {
			ui.Row().Style(s.Height(blockHead - 4)).Children(func() {
				ui.Text("Queued").Style(s.FontSize(sizeUI), s.TextColor(a.look.text2))
			})
			ui.For(a.queued, func(m timeline.Queued) string { return string(m.ID) }, a.queueLine)
		})
	})
}

// queueLine builds one queued message: its text, and when it is taken if
// that is not the next step.
func (a *App) queueLine(m timeline.Queued) {
	text := m.Text
	if text == "" {
		text = "A message sent from another window"
	}
	ui.Row().Style(s.Height(queueRow), s.Gap(gapLoose+2)).Children(func() {
		ui.Text(text).Style(s.FontSize(sizeUI), s.TextColor(a.look.text), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		if note := queueNote(string(m.Source)); note != "" {
			ui.Text(note).Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.SingleLine(true))
		}
	})
}
