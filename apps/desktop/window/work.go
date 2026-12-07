package window

import (
	"math"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/timeline"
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

// streamRow is one row of the stream: something the person or the model
// said, or a run of work between two of them.
type streamRow struct {
	// item is what was said. Nil for a run of work.
	item *timeline.Item
	// work is the tool calls and the reasoning of a run of work, in order.
	// It is empty while a Run has started and done nothing yet.
	work []*timeline.Item
	// until is when the work ended: the time of what followed it. It is
	// zero for work nothing followed.
	until time.Time
	// live says the work is going on.
	live bool
}

// key names a row for the list.
func (r streamRow) key() string {
	switch {
	case r.item != nil:
		return r.item.ID
	case len(r.work) > 0:
		return "work-" + r.work[0].ID
	default:
		return "working"
	}
}

// streamRows groups a conversation's items into rows: each tool call and
// each piece of reasoning joins the run of work it belongs to. While a Run
// goes and the model is not writing, the last row is the live work.
func streamRows(items []*timeline.Item, run timeline.Run) []streamRow {
	running := run.Running
	var rows []streamRow
	for i := 0; i < len(items); {
		if !quiet(items[i]) {
			rows = append(rows, streamRow{item: items[i]})
			i++
			continue
		}
		j := i
		for j < len(items) && quiet(items[j]) {
			j++
		}
		row := streamRow{work: items[i:j], live: running && j == len(items)}
		if j < len(items) {
			row.until = items[j].At
		}
		rows = append(rows, row)
		i = j
	}
	if running && waits(rows) {
		rows = append(rows, streamRow{live: true})
	}
	return rows
}

// waits reports whether a Run that goes shows nothing of it at the end of
// the rows: no live work, and no reply being written.
func waits(rows []streamRow) bool {
	if len(rows) == 0 {
		return true
	}
	last := rows[len(rows)-1]
	return !last.live && (last.item == nil || !last.item.Streaming)
}

// quiet reports whether an item is a line of work: a tool call or the
// model's reasoning.
func quiet(it *timeline.Item) bool {
	return it.Kind == timeline.ItemTool || it.Kind == timeline.ItemThinking
}

// work builds the run of work of the row key, which row reads as it is now.
// While it goes, every line shows and a line under them says the Run goes
// on. Once it is over it folds to one line that says how long it took, and a
// click unfolds its lines; work of one line shows as that line. The lines
// fold away as the work ends, rather than vanish.
func (a *App) work(cv *conversation, key string, row func() streamRow) {
	ui.Show(func() bool {
		r := row()
		return len(r.work) == 1 && !r.live
	}, func() {
		a.item(cv, ui.Untrack(row).work[0])
	}, func() {
		a.workFold(cv, key, row)
	})
}

// workFold builds a run of work as a fold: open while it goes, and as the
// person left it once it is over.
func (a *App) workFold(cv *conversation, key string, row func() streamRow) {
	live := func() bool { return row().live }
	open := func() bool { return live() || cv.open.Has(key) }
	a.fold(folding{key: key, open: open, cv: cv}, func(shown *ui.Animated) {
		ui.Show(func() bool { return !live() }, func() { a.workedLine(cv, key, row, shown) })
	}, func() {
		ui.Column().Style(style.Gap(workGap)).Children(func() {
			ui.For(func() []*timeline.Item { return row().work }, func(it *timeline.Item) string { return it.ID }, func(it *timeline.Item) {
				a.item(cv, it)
			})
		})
	})
	ui.Show(func() bool { return showsWorking(row()) }, func() { a.working(cv) })
}

// showsWorking reports whether the line that says the Run goes on shows
// under a run of work: it goes, and no tool call of it is running, which
// says so itself.
func showsWorking(r streamRow) bool {
	if !r.live {
		return false
	}
	n := len(r.work)
	return n == 0 || r.work[n-1].Kind != timeline.ItemTool || r.work[n-1].Tool.State != timeline.ToolRunning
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
		ui.Icon(iconRight).Style(style.Width(iconSize-4), style.Height(iconSize-4), ui.LivePose(func() style.Transform {
			return style.Transform{Rotate: quarterTurn * shown.Get()}
		}))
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

// working builds the line under live work: the Run goes on, and the line
// says for how long.
func (a *App) working(cv *conversation) {
	run := func() timeline.Run { return cv.state().Run() }
	ui.Row().Style(style.Height(toolRow), style.Gap(gapLoose)).Children(func() {
		ink := func() style.Color { return a.look.text2 }
		ui.Show(func() bool { return run().Activity == timeline.ActivityCompacting }, func() {
			a.liveWord("Compacting", sizeUI, ink)
		}, func() {
			a.liveWord("Working", sizeUI, ink)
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
