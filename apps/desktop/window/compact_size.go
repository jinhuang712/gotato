package window

import (
	"context"
	"fmt"
	"math"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// sizesEvery is how often the window asks at most, as Runs end, for a
// suggested size: it changes only after many requests.
const sizesEvery = time.Hour

// compactSizes is the size past which each model's conversations are
// compacted, as the Daemon last said, with the sizes it suggests.
type compactSizes struct {
	now    clock
	prefs  *preferences
	convs  *conversations
	picker *modelPicker

	ceilings *mirror[contract.SoftCeilings]
	// asked is when the Daemon was last asked to suggest. suggest says that the
	// next question may ask for that, which has the Daemon read the stored
	// conversations.
	asked   time.Time
	suggest bool
	// problem is what the last change of a size could not do.
	problem *ui.Signal[string]
}

func newCompactSizes(d *daemon, now clock, prefs *preferences, convs *conversations, picker *modelPicker) *compactSizes {
	c := &compactSizes{now: now, prefs: prefs, convs: convs, picker: picker, problem: ui.NewSignal("")}
	// [LIMITATION] sizes that could not be read stay as they were, and are asked for again later: nobody waits for them.
	c.ceilings = newMirror(d, c.question, func(error) {})
	return c
}

// question asks for the sizes, and for the ones the Daemon suggests unless the
// person turned that off.
func (c *compactSizes) question() daemonCall[contract.SoftCeilings] {
	if c.suggest && c.prefs.Peek().SuggestSize {
		c.asked = c.now()
		return Backend.SuggestSoftCeilings
	}
	return Backend.SoftCeilings
}

// follow asks for the sizes as a Run of the open conversation ends, while
// the person lets the window suggest one. It asks nothing as the window opens,
// since the Daemon reads the stored conversations to answer.
func (c *compactSizes) follow() {
	opened := c.now()
	// The end is read by its time: a short Run may start and end before the window looks.
	ended := func() time.Time {
		if cv := c.convs.current(); cv != nil {
			return cv.state().Run().EndedAt
		}
		return time.Time{}
	}
	ui.Watch(ended, func(at, _ time.Time) {
		if at.After(opened) && c.prefs.Peek().SuggestSize && c.now().Sub(c.asked) >= sizesEvery {
			c.load()
		}
	})
}

// load asks the Daemon for the sizes, and may ask for suggestions.
func (c *compactSizes) load() {
	c.suggest = true
	c.ceilings.reload()
}

// look asks for the sizes in force when the Daemon never said them.
func (c *compactSizes) look() {
	if c.ceilings.words.Peek() == 0 && !c.ceilings.reading.waits() {
		c.ceilings.reload()
	}
}

// set states the size of a model, or gives it its default back with 0.
func (c *compactSizes) set(model string, tokens int) {
	c.problem.Set("")
	c.suggest = true
	c.ceilings.change(change[contract.SoftCeilings]{key: model, send: func(daemon Backend, ctx context.Context) error {
		return daemon.SetSoftCeiling(ctx, contract.SetSoftCeiling{Model: model, Tokens: tokens})
	}}, func(err error) {
		if err != nil {
			c.problem.Set(problemOf("The size could not be changed", err))
			return
		}
		c.convs.settingsChanged(func(cv *conversation) bool {
			info, ok := c.convs.session(cv.id)
			return ok && info.Model == model
		})
	})
}

// hinted is the size to suggest over the composer: the one suggested for
// the model in use, in an open conversation at rest, unless the person turned
// suggestions off or put this model's away. A binding that calls it follows
// all of these.
func (c *compactSizes) hinted() (contract.SoftCeiling, bool) {
	prefs := c.prefs.Get()
	if c.convs.current() == nil || c.convs.running() || !prefs.SuggestSize || slices.Contains(prefs.SizesPutAway, c.picker.model()) {
		return contract.SoftCeiling{}, false
	}
	for _, size := range c.ceilings.Get().Models {
		if size.Model == c.picker.model() && size.Suggested != nil {
			return size, true
		}
	}
	return contract.SoftCeiling{}, false
}

// sizeHint builds the block over the composer that suggests a size: what it
// would change, what that would have saved and cost, and the two answers.
func (a *App) sizeHint() {
	hint := ui.NewMemoFunc(func() contract.SoftCeiling { size, _ := a.sizes.hinted(); return size }, func(x, y contract.SoftCeiling) bool {
		return x.Model == y.Model && x.Tokens == y.Tokens && (x.Suggested == y.Suggested || x.Suggested != nil && y.Suggested != nil && *x.Suggested == *y.Suggested)
	})
	ui.DynamicOn(hint.Get, func(size contract.SoftCeiling) {
		if size.Suggested == nil {
			return
		}
		a.block().Key("size-hint").Style(s.Padding(gapLoose, gapTight, gapLoose, blockPad)).Children(func() {
			ui.Row().Style(s.Gap(gapLoose)).Children(func() {
				ui.Icon(iconCompaction).Style(s.Width(toolIconSize), s.Height(toolIconSize), s.NoShrink(true), s.AlignSelf(s.Start), s.TextColor(a.look.text2))
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(sizeQuestion(a.catalog.name(size.Model), size)).Style(s.FontSize(sizeUI), s.TextColor(a.look.text), s.MaxLines(2))
					ui.Row().Style(s.Gap(figureGap)).Children(func() { a.sizeFigures(*size.Suggested) })
					ui.Show(func() bool { return a.sizes.problem.Get() != "" }, func() {
						ui.Text(a.sizes.problem).Style(s.FontSize(sizeCaption), s.TextColor(a.look.bad), s.MaxLines(2))
					})
				})
				a.textButton("use-size", "Use "+thousands(size.Suggested.Tokens), nil, nil).
					Style(s.NoShrink(true), s.TextColor(a.look.text), s.Background(a.look.fill2)).
					OnClick(func() { a.sizes.set(size.Model, size.Suggested.Tokens) })
				a.iconButton("leave-size", iconClose, "Dismiss").Style(s.NoShrink(true)).OnClick(func() { a.sizes.putAway(size.Model) })
			})
		})
	})
}

// putAway keeps the model's suggestion from showing over the composer
// again. Settings still shows it.
func (c *compactSizes) putAway(model string) {
	p := c.prefs.Peek()
	p.SizesPutAway = append(slices.Clone(p.SizesPutAway), model)
	c.prefs.keep(p)
}

// sizeQuestion asks for the size suggested in place of the one in force.
func sizeQuestion(name string, size contract.SoftCeiling) string {
	question := fmt.Sprintf("Compact %s at %s", name, thousands(size.Suggested.Tokens))
	if size.Tokens > 0 {
		question += " instead of " + thousands(size.Tokens)
	}
	return question + "?"
}

// figureGap is the room between two figures of a suggested size.
const figureGap = 14

// sizeFigures builds what the size would have changed in the person's past
// conversations, each a label and its figure. The saving is green.
func (a *App) sizeFigures(c contract.SuggestedCeiling) {
	figure := func(label string, share float64, ink s.Color) {
		ui.Row().Style(s.Gap(gapTight), s.NoShrink(true)).Children(func() {
			ui.Text(label).Style(s.FontSize(sizeCaption), s.TextColor(a.look.text2), s.SingleLine(true))
			ui.Text(changeOf(share)).Style(s.FontSize(sizeCaption), s.FontFeatures("tnum"), s.TextColor(ink), s.SingleLine(true))
		})
	}
	figure("Cost", -c.CostLess, a.look.ok)
	figure("Time", c.TimeMore, a.look.text)
	figure("Compactions", c.CompactionsMore, a.look.text)
}

// changeOf writes a change by a share in whole percent, such as "+3%".
func changeOf(share float64) string {
	switch p := math.Round(share * percent); {
	case p < 0:
		return fmt.Sprintf("\u2212%.0f%%", -p)
	case p > 0:
		return fmt.Sprintf("+%.0f%%", p)
	}
	return "0%"
}

// suggestShort is the note of Suggest sizes in the Models page's menu: how
// many compactions a suggestion still waits for, or nothing once there are
// enough.
func (c *compactSizes) suggestShort() string {
	sizes := c.ceilings.Peek()
	if sizes.Compactions >= sizes.NeedsCompactions {
		return ""
	}
	return fmt.Sprintf("%d of %d compactions", sizes.Compactions, sizes.NeedsCompactions)
}
