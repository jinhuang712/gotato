package window

import (
	"fmt"
	"slices"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// The sizes of the usage table, in points.
const (
	// usageRowHeight is the height of one row. usageRequestWidth leaves room
	// for the compaction labels in its first column.
	usageRowHeight    = 30
	usageRequestWidth = 146
)

// usageHeads are the heads of the usage table's columns, cost last.
var usageHeads = []string{"Request", "Input", "Cache read", "Cache write", "Output", "First token", "Speed", "Cost"}

// usageWidths leaves more room for the headings of the cache and timing columns.
var usageWidths = [...]float32{46, 72, 74, 46, 70, 50, 54}

// weightRegular is the weight of a row that does not stand out.
const weightRegular = 400

// compactionRow names the row of a compaction's own request in the usage
// table.
const compactionRow = "Compaction"

// requestsOf is what each request of the conversation used. What reads it
// runs again only when a request's usage changes, not on every Event.
func requestsOf(cv *conversation) *ui.Memo[[]timeline.TurnUsage] {
	return ui.NewMemoFunc(func() []timeline.TurnUsage { return cv.state().Requests() }, slices.Equal[[]timeline.TurnUsage])
}

// usageSection builds the table of what each request used, newest last,
// with its totals and the cache rate of the conversation, once a request
// was made. The cost column shows only when a model of the conversation has
// rates.
func (a *App) usageSection(requests ui.Reader[[]timeline.TurnUsage]) {
	cache := ui.NewMemo(func() string { return cacheLine(timeline.Sum(requests.Get())) })
	ui.Show(func() bool { return len(requests.Get()) > 0 }, func() {
		a.section("Usage", func() {
			a.usageTable(requests)
			ui.Show(func() bool { return cache.Get() != "" }, func() {
				a.labelOf(cache.Get).Style(s.Margin(gapLoose, 0, 0, 0), s.FontFeatures("tnum"))
			})
		})
	})
}

// usageTable scrolls sideways if the pane is narrower than its columns.
func (a *App) usageTable(requests ui.Reader[[]timeline.TurnUsage]) {
	rows := ui.NewMemoFunc(func() []usageRow { return a.usageRows(requests.Get()) }, nil)
	ui.ScrollView().Style(s.Overflow(s.ScrollX), s.Margin(gapTight, 0, 0, 0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MinWidth(func() float32 { return usageWidth(len(rows.Get()[0].cells)) })).
			Dividers(s.Rule{Width: 1, Color: a.look.line}).Children(func() {
			ui.For(rows, func(r usageRow) string { return r.key }, a.usageLine)
		})
	})
}

func usageWidth(columns int) float32 {
	wide := float32(usageRequestWidth)
	for _, cell := range usageWidths[:columns-1] {
		wide += cell + gapTight
	}
	return wide
}

// usageRow is one row of the usage table: its key, its cells, and the color
// and weight of its text.
type usageRow struct {
	key    string
	cells  []string
	color  s.Color
	weight int
}

// usageRows are the rows of the usage table: the heads, one row per
// request, and the totals.
func (a *App) usageRows(requests []timeline.TurnUsage) []usageRow {
	costs, totalCost, priced := a.costCells(requests)
	heads := usageHeads[:len(usageHeads)-1]
	if priced {
		heads = usageHeads
	}
	rows := []usageRow{{key: "usage-head", cells: heads, color: a.look.muted, weight: weightRegular}}
	for i, t := range requests {
		rows = append(rows, a.requestRow(i, t, costs[i]))
	}
	average, _ := timeline.AverageSpeed(requests)
	total := append(rowCells("Total", timeline.Sum(requests), "", usageSpeed(average)), totalCost...)
	return append(rows, usageRow{key: "usage-total", cells: total, color: a.look.text, weight: weightMedium})
}

func (a *App) requestRow(i int, t timeline.TurnUsage, cost []string) usageRow {
	name := strconv.Itoa(t.Number)
	key, ink := "turn-"+name, a.look.text
	if t.Number == 0 {
		key, name = "recap-"+strconv.Itoa(i), compactionRow
		if t.Failed {
			name, ink = failedCompactionName(t.Cause), a.look.warn
		}
	}
	rate, _ := timeline.Speed(t)
	cells := append(rowCells(name, t.Usage, firstToken(t.FirstToken), usageSpeed(rate)), cost...)
	return usageRow{key: key, cells: cells, color: ink, weight: weightRegular}
}

func failedCompactionName(cause models.ErrorCode) string {
	if cause == models.CodeCanceled {
		return compactionRow + " (canceled)"
	}
	return compactionRow + " (failed)"
}

func usageSpeed(rate float64) string {
	if rate <= 0 {
		return ""
	}
	return smallSpeedNumber(speedReading{Latest: rate}) + " t/s"
}

// costCells are the cost cell of each request and of the totals, and
// whether the table has a cost column at all: none when no request has
// rates. A total shows only when every request that used tokens has rates.
func (a *App) costCells(turns []timeline.TurnUsage) (rows [][]string, total []string, priced bool) {
	rows = make([][]string, len(turns))
	for i, t := range turns {
		if v, ok := a.turnCost(t); ok {
			rows[i], priced = []string{money(v)}, true
		}
	}
	if !priced {
		return make([][]string, len(turns)), nil, false
	}
	for i := range rows {
		if rows[i] == nil {
			rows[i] = []string{""}
		}
	}
	total = []string{""}
	if cost, ok := a.spent(turns); ok {
		total = []string{money(cost)}
	}
	return rows, total, true
}

// rowCells are the cells of a row before its cost: its name, the 4 counts
// of tokens, the first token and throughput.
func rowCells(name string, u models.Usage, firstToken, speed string) []string {
	return append(append([]string{name}, usageNumbers(u)...), firstToken, speed)
}

// firstToken writes the time to the first piece of a reply. Unlike
// seconds it writes a time under one second, in milliseconds, since a
// request whose prompt was read from the cache answers that fast. Under one
// millisecond it writes nothing, as a time that short is not a measure.
func firstToken(d time.Duration) string {
	switch {
	case d < time.Millisecond:
		return ""
	case d < time.Second:
		return fmt.Sprintf("%d ms", d.Milliseconds())
	case d < time.Minute:
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	return seconds(d)
}

// usageNumbers are the 4 counts of tokens of a row. Input is what was sent
// fresh, so the three input columns add up to the prompt: the model counts
// the cached tokens inside InputTokens.
func usageNumbers(u models.Usage) []string {
	fresh := u.InputTokens - min(u.InputTokens, u.CacheReadTokens+u.CacheWriteTokens)
	return []string{thousands(int(fresh)), thousands(int(u.CacheReadTokens)), thousands(int(u.CacheWriteTokens)), thousands(int(u.OutputTokens))}
}

// usageLine builds one row of the table: the first cell at the start, the
// rest right-aligned in columns of one width.
func (a *App) usageLine(r usageRow) {
	ui.Row().Key(r.key).Style(s.Height(usageRowHeight), s.Gap(gapTight), s.FontWeight(s.Weight(r.weight))).Children(func() {
		ui.Text(r.cells[0]).Style(s.FontSize(sizeUI), s.FontFeatures("tnum"), s.TextColor(r.color), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		for i, text := range r.cells[1:] {
			a.cell(text, usageWidths[i], r.color)
		}
	})
}

// numberedCompaction is a compaction with its place among the
// conversation's, which keys its row.
type numberedCompaction struct {
	n  int
	cp core.Compaction
}

// compactionsSection lists each compaction with the tokens before and
// after, once there is one.
func (a *App) compactionsSection(cv *conversation) {
	// The compactions of a conversation are only ever added to, so two lists
	// of one length are the same.
	list := ui.NewMemoFunc(func() []numberedCompaction {
		var out []numberedCompaction
		for i, cp := range compactionsOf(cv.state()) {
			out = append(out, numberedCompaction{n: i, cp: cp})
		}
		return out
	}, func(x, y []numberedCompaction) bool { return len(x) == len(y) })
	ui.Show(func() bool { return len(list.Get()) > 0 }, func() {
		a.section("Compactions", func() {
			ui.Column().Dividers(s.Rule{Width: 1, Color: a.look.line}).Children(func() {
				ui.For(list, func(c numberedCompaction) int { return c.n }, a.compactionLine)
			})
		})
	})
}

// compactionLine builds the row of one compaction: when it was, and the
// tokens before and after.
func (a *App) compactionLine(c numberedCompaction) {
	ui.Row().Key("compaction-"+strconv.Itoa(c.n)).Style(s.Height(usageRowHeight), s.Gap(gapLoose)).Children(func() {
		ui.Text(c.cp.At.Local().Format("Jan 2, 15:04")).Style(s.FontSize(sizeUI), s.TextColor(a.look.text2), s.FontFeatures("tnum"), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		ui.Textf("%s before, %s after", thousands(c.cp.TokensBefore), thousands(c.cp.TokensAfter)).
			Style(s.FontSize(sizeUI), s.FontFeatures("tnum"), s.SingleLine(true))
	})
}
