package window

import (
	"fmt"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/gotato"

	"github.com/jinhuang712/gotato/apps/desktop/timeline"
)

// The sizes of the usage table, in points.
const (
	// usageRow is the height of one row of the table, and usageCell the
	// width of one of its numbers.
	usageRow  = 30
	usageCell = 78
)

// usageHeads are the heads of the usage table's columns, cost last.
var usageHeads = []string{"Request", "Input", "Cache read", "Cache write", "Output", "First token", "Cost"}

// weightRegular is the weight of a row that does not stand out.
const weightRegular = 400

// usageSection builds the table of what each request used, newest last,
// with its totals and the cache rate of the conversation. The cost column
// shows only when a model of the conversation has rates.
func (a *App) usageSection(c *ui.Context, cv *conversation) {
	turns := cv.state.Turns()
	if len(turns) == 0 {
		return
	}
	total := timeline.Sum(turns)
	costs, totalCost, priced := a.costCells(turns)
	heads := usageHeads[:len(usageHeads)-1]
	if priced {
		heads = usageHeads
	}
	a.card(c, "Usage", "", func() {
		ui.Column(c).Margin(gapTight, 0, 0, 0).Dividers(1, a.look.line).Children(func() {
			a.usageLine(c, "usage-head", heads, a.look.muted, weightRegular)
			for i, t := range turns {
				cells := append(rowCells(strconv.Itoa(t.Number), t.Usage, firstToken(t.FirstToken)), costs[i]...)
				a.usageLine(c, "turn-"+strconv.Itoa(t.Number), cells, a.look.text, weightRegular)
			}
			a.usageLine(c, "usage-total", append(rowCells("Total", total, ""), totalCost...), a.look.text, weightMedium)
		})
		if line := cacheLine(total); line != "" {
			a.label(c, line).Margin(gapLoose, 0, 0, 0).FontFeatures("tnum")
		}
	})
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
// of tokens and the first token.
func rowCells(name string, u gotato.Usage, firstToken string) []string {
	return append(append([]string{name}, usageNumbers(u)...), firstToken)
}

// firstToken writes the time to the first piece of a reply. Unlike
// seconds it writes a time under one second, in milliseconds, since a
// request whose prompt was read from the cache answers that fast.
func firstToken(d time.Duration) string {
	switch {
	case d <= 0:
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
func usageNumbers(u gotato.Usage) []string {
	fresh := u.InputTokens - min(u.InputTokens, u.CacheReadTokens+u.CacheWriteTokens)
	return []string{thousands(int(fresh)), thousands(int(u.CacheReadTokens)), thousands(int(u.CacheWriteTokens)), thousands(int(u.OutputTokens))}
}

// usageLine builds one row of the table: the first cell at the start, the
// rest right-aligned in columns of one width.
func (a *App) usageLine(c *ui.Context, key string, cells []string, color ui.Color, weight int) {
	ui.Row(c.Key(key)).Height(usageRow).Gap(gapTight).FontWeight(weight).Children(func() {
		ui.Text(c, cells[0]).FontSize(sizeUI).FontFeatures("tnum").TextColor(color).SingleLine().Grow(1).MinWidth(0)
		for _, text := range cells[1:] {
			a.cell(c, text, usageCell, color)
		}
	})
}

// compactionsSection lists each compaction with the tokens before and after.
func (a *App) compactionsSection(c *ui.Context, cv *conversation) {
	compactions := compactionsOf(cv)
	if len(compactions) == 0 {
		return
	}
	a.card(c, "Compactions", "", func() {
		ui.Column(c).Dividers(1, a.look.line).Children(func() {
			for i, cp := range compactions {
				ui.Row(c.Key("compaction-" + strconv.Itoa(i))).Height(usageRow).Gap(gapLoose).Children(func() {
					ui.Text(c, cp.At.Local().Format("Jan 2, 15:04")).FontSize(sizeUI).TextColor(a.look.text2).
						FontFeatures("tnum").SingleLine().Grow(1).MinWidth(0)
					ui.Text(c, fmt.Sprintf("%s before, %s after", thousands(cp.TokensBefore), thousands(cp.TokensAfter))).
						FontSize(sizeUI).FontFeatures("tnum").SingleLine()
				})
			}
		})
	})
}
