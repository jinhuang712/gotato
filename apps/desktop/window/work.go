package window

import (
	"math"
	"time"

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

// work builds a run of work. While it goes, every line shows and a line
// under them says the Run goes on. Once it is over it folds to one line that
// says how long it took, and a click unfolds its lines; work of one line
// shows as that line. The lines fold away as the work ends, rather than
// vanish.
func (a *App) work(c *ui.Context, cv *conversation, r streamRow) {
	if len(r.work) == 1 && !r.live {
		a.workLines(c, cv, r.work)
		return
	}
	key := r.key()
	open := r.live || cv.open[key]
	a.fold(c, folding{key: key, open: open, cv: cv}, func(turn float32) {
		if !r.live {
			a.workedLine(c, cv, r, turn)
		}
	}, func() {
		ui.Column(c).Gap(workGap).Children(func() { a.workLines(c, cv, r.work) })
	})
	if r.live {
		a.working(c, cv, r.work)
	}
}

// workedLine builds the one line that work which is over folds to, with a
// chevron that turns as far as turn says the lines are open. A click opens
// or closes them.
func (a *App) workedLine(c *ui.Context, cv *conversation, r streamRow, turn float32) {
	key := r.key()
	open := cv.open[key]
	line := ui.ButtonBase(c.Key("worked")).AlignSelf(ui.Start).Height(toolRow).Gap(gapTight).FontSize(sizeUI).TextColor(a.look.muted)
	if open || line.Hovered() {
		line.TextColor(a.look.text2)
	}
	line.Children(func() {
		ui.Text(c, workedLabel(r)).SingleLine()
		ui.Icon(c, iconRight).Size(iconSize-4, iconSize-4).Rotate(quarterTurn * turn)
	})
	if line.Clicked() {
		cv.toggle(key)
	}
}

// workLines builds the lines of a run of work, one for each tool call and
// each piece of reasoning.
func (a *App) workLines(c *ui.Context, cv *conversation, work []*timeline.Item) {
	for _, it := range work {
		a.item(c, cv, it)
	}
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

// working builds the line under live work when no tool call is running: the
// Run goes on, and the line says for how long. A running tool call says so
// itself.
func (a *App) working(c *ui.Context, cv *conversation, work []*timeline.Item) {
	if n := len(work); n > 0 && work[n-1].Kind == timeline.ItemTool && work[n-1].Tool.State == timeline.ToolRunning {
		return
	}
	run := cv.state.Run()
	word := "Working"
	if run.Activity == timeline.ActivityCompacting {
		word = "Compacting"
	}
	ui.Row(c).Height(toolRow).Gap(gapLoose).Children(func() {
		a.liveWord(c, word, sizeUI, a.look.text2)
		if !run.StartedAt.IsZero() {
			ui.Text(c, a.ticking(c, run.StartedAt)).FontSize(sizeCaption).TextColor(a.look.muted).
				SingleLine().FontFeatures("tnum")
		}
	})
}

// ticking is how long ago since was, as seconds writes it, and asks for the
// view to be built again when the next second is written.
func (a *App) ticking(c *ui.Context, since time.Time) string {
	took := a.cfg.Now().Sub(since)
	c.After(time.Second - took%time.Second)
	return seconds(took)
}

// liveWord builds a word of live work that pulses: it fades and comes back,
// once every pulseEvery. The word paints itself at each step, so a pulse
// draws only the word again and builds nothing.
func (a *App) liveWord(c *ui.Context, word string, size float32, ink ui.Color) ui.Element {
	span := ui.Span{Text: word, Size: size, Color: ink}
	w, h := c.MeasureText(0, span)
	return ui.Box(c).Size(w, h).Shrink(0).Label(word).Draw(func(p *ui.Painter, r ui.Rect) {
		s := span
		s.Color = ink.Alpha(pulseAt(p.Now()))
		p.RichText(r.X, r.Y, r.W+1, s)
		pulseNext(p)
	})
}

// pulseNext asks for what pulses to be painted again at the next step of
// the pulse, on steps every pulse shares, so that the live line and the
// sidebar's dot are painted in the same frames.
func pulseNext(p *ui.Painter) {
	p.After(pulseStep - time.Duration(p.Now().UnixNano())%pulseStep)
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
