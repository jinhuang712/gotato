package window

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// workGap is the room between two lines of work.
const workGap = 2

// work builds the run of work of the row key, which row reads as it is now.
// While it goes, a line at the top says the Run goes on and every line
// shows under it. Once it is over that line says how long it took and the
// work folds under it, at every detail level, and a click unfolds its
// lines; a thought alone shows as its own line. The lines fold away as the
// work ends, rather than vanish. The rules the reply was given stand at the
// other end of that line. A hairline parts the work from the reply under it.
func (a *App) work(cv *conversation, key string, row func() streamRow) {
	ui.Show(func() bool { return row().folds() }, func() {
		a.workFold(cv, key, row)
	}, func() {
		if ui.Untrack(row).over != "" {
			a.besideRules(row, func() {})
		} else if lines := ui.Untrack(row).work; len(lines) > 0 {
			a.thought(cv, lines[0], row)
		}
	})
	ui.Show(func() bool { return row().parted }, func() {
		ui.Box().Key("parted").Style(style.Height(1), style.Margin(workGap*2, 0, 0, 0), style.Background(a.look.line))
	})
}

// workFold builds a run of work as a fold: open while it goes, and as the
// person left it once it is over.
func (a *App) workFold(cv *conversation, key string, row func() streamRow) {
	live := func() bool { return row().live }
	// At the brief level live work stands as one line that rolls to the
	// newest call, until the person unfolds it.
	rolls := func() bool { return live() && a.detail() == detailBrief && !cv.open.Has(key) }
	open := func() bool { return (live() && !rolls()) || cv.open.Has(key) }
	a.fold(folding{key: key, open: open, cv: cv}, func(shown *ui.Animated) {
		ui.Show(live, func() { a.workingLine(cv, key, shown) }, func() {
			a.besideRules(row, func() { a.workedLine(cv, key, row, shown) })
		})
		a.briefLine(cv, key, row)
	}, func() {
		ui.Column().Style(style.Gap(workGap)).Children(func() {
			ui.For(func() []*timeline.Item { return row().work }, func(it *timeline.Item) string { return it.ID }, func(it *timeline.Item) {
				a.workItem(cv, it)
			})
		})
	})
}

// workItem builds one line of work. What the model said on the way stands
// among the lines with no bar of its own.
func (a *App) workItem(cv *conversation, it *timeline.Item) {
	if !isText(it) {
		a.item(cv, it)
		return
	}
	ui.Column().Style(style.Padding(gapTight, 0)).Children(func() { a.reply(cv, it) })
}

// workedLine builds the one line that work which is over folds to, with a
// chevron that turns as far as shown says the lines are open. A click opens
// or closes them.
func (a *App) workedLine(cv *conversation, key string, row func() streamRow, shown *ui.Animated) {
	open := func() bool { return cv.open.Has(key) }
	line := ui.ButtonBase().Key("worked").Style(style.AlignSelf(style.Start), style.Height(toolRow), style.Gap(gapTight), style.FontSize(sizeUI),
		style.TextColor(a.look.muted), style.When(open, style.TextColor(a.look.text2)), style.Hover(style.TextColor(a.look.text2)))
	line.Children(func() {
		ui.Text(func() string { return workedLabel(row()) }).Style(style.SingleLine(true))
		foldChevron(shown)
	})
	line.OnClick(func() {
		cv.toggle(key)
	})
}

// workedLabel is the one line that work which is over folds to.
func workedLabel(r streamRow) string {
	if !r.until.IsZero() {
		if took := seconds(r.until.Sub(r.work[0].At)); took != "" {
			return "Worked for " + took
		}
	}
	return "Worked"
}

// foldChevron builds the chevron of a line that work folds to, which turns
// as far as shown says the lines are open.
func foldChevron(shown *ui.Animated) {
	ui.Icon(iconRight).Style(style.Width(iconSize-4), style.Height(iconSize-4), ui.LivePose(func() style.Transform {
		return style.Transform{Rotate: quarterTurn * shown.Get()}
	}))
}

// workingLine builds the line over live work. At the brief level it carries
// the chevron of the line the work folds to once it is over, and a click
// unfolds every line of the work or folds them back to one.
func (a *App) workingLine(cv *conversation, key string, shown *ui.Animated) {
	ui.Show(func() bool { return a.detail() == detailBrief }, func() {
		line := ui.ButtonBase().Key("working").Style(style.AlignSelf(style.Start), style.Gap(gapTight), style.TextColor(a.look.muted),
			style.Hover(style.TextColor(a.look.text2)))
		line.Children(func() {
			a.working(cv)
			foldChevron(shown)
		})
		line.OnClick(func() {
			cv.toggle(key)
		})
	}, func() { a.working(cv) })
}

// working builds the line over live work: the Run goes on, and the line
// says for how long.
func (a *App) working(cv *conversation) {
	run := func() timeline.Run { return cv.state().Run() }
	ui.Row().Style(style.Height(toolRow), style.Gap(gapLoose)).Children(func() {
		ui.Row().Style(style.Gap(gapTight), style.NoShrink(true)).Children(func() {
			streamMark.element(workMark)
			ui.Text(func() string {
				if run().Activity == timeline.ActivityCompacting {
					return wordCompacting
				}
				return wordWorking
			}).Style(style.FontSize(sizeUI), style.TextColor(a.look.text2), style.SingleLine(true))
		})
		ui.Show(func() bool { return !run().StartedAt.IsZero() }, func() {
			ui.Text(a.ticking(func() time.Time { return run().StartedAt })).Style(style.FontSize(sizeCaption), style.TextColor(a.look.muted), style.SingleLine(true), style.FontFeatures("tnum"))
		})
	})
}

// ticking returns a text of how long ago since was, as seconds writes it,
// which is written again as each second passes for as long as what calls it
// shows.
func (a *App) ticking(since func() time.Time) func() string {
	c := ui.Current()
	now := ui.NewSignal(a.cfg.Now())
	var cancel func()
	var tick func()
	next := func(at time.Time) {
		took := at.Sub(ui.Untrack(since))
		cancel = c.After(time.Second-took%time.Second, tick)
	}
	tick = func() {
		at := a.cfg.Now()
		now.Set(at)
		next(at)
	}
	next(now.Peek())
	ui.OnCleanup(func() { cancel() })
	return func() string { return seconds(now.Get().Sub(since())) }
}

// quarterTurn is how far a chevron turns as what it folds opens, in
// degrees.
const quarterTurn = 90
