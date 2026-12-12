package window

import (
	"math"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// The sizes and the times of a run of work, in points and as durations.
const (
	// workGap is the room between two lines of work.
	workGap = 2
	// pulseEvery is how long one pulse of the live line takes, pulseStep
	// how long the line stays as it was painted while it pulses, and
	// pulseLow the least the line fades to. A pulse this slow looks even
	// at a tenth of a second a step.
	pulseEvery = 1600 * time.Millisecond
	pulseStep  = 100 * time.Millisecond
	pulseLow   = 0.45
)

// work builds the run of work of the row key, which row reads as it is now.
// While it goes, a line at the top says the Run goes on and every line
// shows under it. Once it is over that line says how long it took and the
// work folds under it, at every detail level, and a click unfolds its
// lines; a thought alone shows as its own line. The lines fold away as the
// work ends, rather than vanish. A hairline parts the work from the reply
// under it.
func (a *App) work(cv *conversation, key string, row func() streamRow) {
	ui.Show(func() bool { return row().folds() }, func() {
		a.workFold(cv, key, row)
	}, func() {
		if lines := ui.Untrack(row).work; len(lines) > 0 {
			a.item(cv, lines[0])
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
		ui.Show(live, func() { a.workingLine(cv, key, shown) }, func() { a.workedLine(cv, key, row, shown) })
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
		ink := func() style.Color { return a.look.text2 }
		ui.Show(func() bool { return run().Activity == timeline.ActivityCompacting }, func() {
			a.liveWord(wordCompacting, sizeUI, ink)
		}, func() {
			a.liveWord(wordWorking, sizeUI, ink)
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

// liveWord builds a word of live work that pulses: it fades and comes back,
// once every pulseEvery, in the color ink gives as it paints. The word
// paints itself at each step, so a pulse draws only the word again and
// builds nothing.
func (a *App) liveWord(word string, size float32, ink func() style.Color) ui.Element {
	shaped := ui.ShapeText(word, style.FontSize(size), 0)
	return ui.Box().Style(style.Width(shaped.Width), style.Height(shaped.Height), style.NoShrink(true)).Label(word).Draw(func(p *ui.Painter, r ui.Rect) {
		color := ui.Untrack(ink).Alpha(pulseAt(p.Now()))
		p.RichText(r.X, r.Y, r.W+1, ui.Span{Text: word, Style: style.Of(style.FontSize(size), style.TextColor(color))})
		pulseNext(p)
	})
}

// pulseNext asks for what pulses to be painted again at the next step of
// the pulse, on steps every pulse shares, so that the live line and the
// sidebar's dot are painted in the same frames.
func pulseNext(p *ui.Painter) {
	p.RepaintAfter(pulseStep - time.Duration(p.Now().UnixNano())%pulseStep)
}

// pulseAt is how strong live work is drawn at a moment: it fades and comes
// back, once every pulseEvery.
func pulseAt(now time.Time) float32 {
	phase := float64(now.UnixMilli()%pulseEvery.Milliseconds()) / float64(pulseEvery.Milliseconds())
	wave := (1 + math.Cos(2*math.Pi*phase)) / 2
	return float32(pulseLow + (1-pulseLow)*wave)
}

// quarterTurn is how far a chevron turns as what it folds opens, in
// degrees.
const quarterTurn = 90
