package window

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// compactionRow names the row of a compaction's own request in the usage
// table.
const compactionRow = "Compaction"

// usageRow is one row of the usage table: its key, its cells, and the color
// and weight of its text.
type usageRow struct {
	key                    string
	cells                  []string
	color                  s.Color
	weight                 int
	title, ref, stamp, tip string
	mark                   *ui.SVG
}

// usageRows are the rows of the usage table: the heads, one row per
// request, and the totals.
func (a *App) usageRows(requests []timeline.TurnUsage) []usageRow {
	costs, totalCost, priced := a.usage.costCells(requests)
	heads := usageHeads[:len(usageHeads)-1]
	if priced {
		heads = usageHeads
	}
	rows := []usageRow{{key: "usage-head", cells: heads, color: a.look.muted, weight: weightRegular}}
	// Reverse the display only. Costs and compaction keys retain their original index.
	for i, t := range slices.Backward(requests) {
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
	row := usageRow{key: key, cells: cells, color: ink, weight: weightRegular}
	row.title, row.tip = usageIdentity(t, name)
	row.mark = usageGlyph(t)
	if t.Number > 0 {
		row.ref = "#" + name
	}
	if !t.StartedAt.IsZero() {
		row.stamp = t.StartedAt.In(a.now.zone()).Format("15:04:05")
		row.tip += "\n" + messageTime(t.StartedAt, a.now())
	}
	if model := cmp.Or(t.Model, t.Asked); model != "" {
		row.tip += "\n" + model
	}
	return row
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
	return speedNumber(speedReading{Latest: rate})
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

// usageIdentity names the new input to the request. Older records may
// have no input event, in which case only the model and timing are known.
func usageIdentity(t timeline.TurnUsage, name string) (title, tip string) {
	origin := t.Origin
	if t.Number == 0 {
		if origin.Segment > 0 {
			name += fmt.Sprintf(" · Segment #%d", origin.Segment)
		}
		return name, name
	}
	tool, toolTip := toolInput(origin)
	if prompt := messagePreview(origin.Prompt); prompt != "" {
		return prompt, strings.TrimSpace(prompt + "\n" + toolTip)
	}
	if recap := messagePreview(origin.Recap); recap != "" {
		return recap, recap + "\n" + toolTip
	}
	if tool != "" {
		if origin.Subject == "" && origin.ToolID != "" {
			tool = "Tool result · " + tool
			toolTip = tool
		}
		return tool, toolTip
	}
	label := cmp.Or(t.Model, "Model request")
	return label, label
}

func usageGlyph(t timeline.TurnUsage) *ui.SVG {
	switch {
	case t.Number == 0:
		return iconCompaction
	case t.Origin.Prompt != "":
		return iconChat
	case t.Origin.ToolResults > 0:
		if mark := toolIcons[t.Origin.ToolID]; mark != nil {
			return mark
		}
		return iconToolOther
	default:
		return usageMark
	}
}

// toolInput names the tool results a request was sent with, in one line and in
// full, as the page of the cost names them.
func toolInput(origin timeline.RequestOrigin) (title, full string) {
	switch {
	case origin.ToolResults == 0:
		return "", ""
	case origin.ToolID == "":
		title = plural(origin.ToolResults, "tool result")
		return title, title
	default:
		return triggerOf(origin, origin.Subject)
	}
}

// Keep the same numeric columns on a narrow window. The title uses
// a separate line above them when the first column can only hold the ID.
func (a *App) usageLine(r usageRow, l usageLayout) {
	if r.title == "" {
		a.usageCells(r, l, func() { ui.Text(r.cells[0]).Style(s.FontSize(l.size), s.TextColor(r.color), s.SingleLine(true)) })
		return
	}
	if l.request < usageRequestWidth {
		ui.Row().Style(s.Gap(gapLoose), s.Margin(gapLoose, 0, 0, 0)).Children(func() {
			a.mark(r.mark, a.look.text2, iconSize)
			ui.Text(r.title).Style(s.SingleLine(true), s.FontSize(sizeUI), s.TextColor(r.color), s.Grow(1), s.MinWidth(0)).Tooltip(r.tip)
			a.label(r.stamp).Style(s.NoShrink(true), s.FontFeatures("tnum"))
		})
		a.usageCells(r, l, func() { a.label(cmp.Or(r.ref, "Recap")).Style(s.FontFeatures("tnum")) })
		return
	}
	a.usageCells(r, l, func() {
		ui.Row().Style(s.Gap(gapLoose)).Children(func() {
			a.mark(r.mark, a.look.text2, iconSize)
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Text(r.title).Style(s.FontSize(sizeUI), s.TextColor(r.color), s.SingleLine(true)).Tooltip(r.tip)
				ref := r.ref
				if ref != "" && r.stamp != "" {
					ref += " · "
				}
				if ref+r.stamp != "" {
					a.label(ref + r.stamp).Style(s.FontFeatures("tnum"))
				}
			})
		})
	})
}

func (a *App) usageCells(r usageRow, l usageLayout, first func()) {
	height := float32(usageRowHeight)
	if r.title != "" && l.request >= usageRequestWidth {
		height += cardHead
	}
	ui.Row().Key(r.key).Style(s.Height(height), s.NoShrink(true), s.Gap(l.gap), s.FontWeight(s.Weight(r.weight))).Children(func() {
		ui.Column().Style(s.Grow(usageRequestGrow), s.Basis(l.request), s.MinWidth(0)).Children(first)
		for i, text := range r.cells[1:] {
			if r.key == "usage-head" {
				text = l.heads[i+1]
			}
			cell := a.cell(text, l.widths[i], r.color).Style(s.Grow(1), s.FontSize(l.size))
			if text != r.cells[i+1] || textWidth(text, l.size) > l.widths[i] {
				cell.Tooltip(r.cells[i+1])
			}
		}
	})
}
