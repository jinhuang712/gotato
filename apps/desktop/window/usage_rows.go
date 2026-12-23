package window

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// compactionRow names the row of a compaction's own request in the usage
// table.
const compactionRow = "Compaction"

// usageRow is one row of the usage table: its key, its cells, and the color
// and weight of its text. head says that it names the columns.
type usageRow struct {
	key    string
	head   bool
	cells  []string
	color  s.Color
	weight int
	// request is what the row says of its request, nil for the heads and the
	// totals, which are of none.
	request *usageRequest
}

// usageRequest is what a row says of its request besides the figures: its icon,
// its title and the tip on it, its number, "" for a compaction's, and when it
// was sent.
type usageRequest struct {
	mark                   *ui.SVG
	title, tip, ref, stamp string
}

// usageRows are the rows of the usage table: the heads, one row per
// request, and the totals.
func (a *App) usageRows(requests []timeline.TurnUsage) []usageRow {
	costs, totalCost, priced := a.usage.costCells(requests)
	heads := usageHeads[:len(usageHeads)-1]
	if priced {
		heads = usageHeads
	}
	rows := []usageRow{{key: "usage-head", head: true, cells: heads, color: a.look.muted, weight: weightRegular}}
	// Reverse the display only. Costs and compaction keys retain their original index.
	for i, t := range slices.Backward(requests) {
		row := a.requestRow(i, t)
		if priced {
			row.cells = append(row.cells, costs[i])
		}
		rows = append(rows, row)
	}
	average, _ := timeline.AverageSpeed(requests)
	total := rowCells("Total", timeline.Sum(requests), "", rateText(average))
	if priced {
		total = append(total, totalCost)
	}
	return append(rows, usageRow{key: "usage-total", cells: total, color: a.look.text, weight: weightMedium})
}

func (a *App) requestRow(i int, t timeline.TurnUsage) usageRow {
	name := strconv.Itoa(t.Number)
	key, ink := "turn-"+name, a.look.text
	if t.IsCompaction() {
		key, name = "recap-"+strconv.Itoa(i), compactionRow
		if t.Failed {
			name, ink = failedCompactionName(t.Cause), a.look.warn
		}
	}
	rate, _ := timeline.Speed(t)
	cells := rowCells(name, t.Usage, latency(t.FirstToken), rateText(rate))
	return usageRow{key: key, cells: cells, color: ink, weight: weightRegular, request: a.usageRequestOf(t, name)}
}

func (a *App) usageRequestOf(t timeline.TurnUsage, name string) *usageRequest {
	out := &usageRequest{mark: usageGlyph(t)}
	out.title, out.tip = usageIdentity(t, name)
	if !t.IsCompaction() {
		out.ref = "#" + name
	}
	if !t.StartedAt.IsZero() {
		out.stamp = a.now.second(t.StartedAt)
		out.tip += "\n" + a.now.moment(t.StartedAt)
	}
	if model := cmp.Or(t.Model, t.Asked); model != "" {
		out.tip += "\n" + model
	}
	return out
}

func failedCompactionName(cause models.ErrorCode) string {
	if cause == models.CodeCanceled {
		return compactionRow + " (canceled)"
	}
	return compactionRow + " (failed)"
}

// rowCells are the cells of a row before its cost: its name, the 4 counts
// of tokens, the first token and throughput.
func rowCells(name string, u models.Usage, firstToken, speed string) []string {
	return append(append([]string{name}, usageNumbers(u)...), firstToken, speed)
}

// usageNumbers are the 4 counts of tokens of a row. Input is what was sent
// fresh, so the three input columns add up to the prompt: the model counts
// the cached tokens inside InputTokens.
func usageNumbers(u models.Usage) []string {
	input := timeline.SplitInput(u)
	return []string{thousands(int(input.Fresh)), thousands(int(input.Read)), thousands(int(input.Written)), thousands(int(u.OutputTokens))}
}

// usageIdentity names the new input to the request. Older records may
// have no input event, in which case only the model and timing are known.
func usageIdentity(t timeline.TurnUsage, name string) (title, tip string) {
	origin := t.Origin
	if t.IsCompaction() {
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
	case t.IsCompaction():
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

// usageLine builds a row. Its columns of numbers stay the same in a narrow
// window, where the title takes a line above them, as the first column can only
// hold the number.
func (a *App) usageLine(r usageRow, l usageLayout) {
	of := r.request
	switch {
	case of == nil:
		a.usageCells(r, l, func() { ui.Text(r.cells[0]).Style(s.FontSize(l.size), s.TextColor(r.color), s.SingleLine(true)) })
	case l.request < usageRequestWidth:
		ui.Row().Style(s.Gap(gapLoose), s.Margin(gapLoose, 0, 0, 0)).Children(func() {
			a.mark(of.mark, a.look.text2, iconSize)
			ui.Text(of.title).Style(s.SingleLine(true), s.FontSize(sizeUI), s.TextColor(r.color), s.Grow(1), s.MinWidth(0)).Tooltip(of.tip)
			a.label(of.stamp).Style(s.NoShrink(true), s.FontFeatures("tnum"))
		})
		a.usageCells(r, l, func() { a.label(cmp.Or(of.ref, compactionRow)).Style(s.FontFeatures("tnum")) })
	default:
		a.usageCells(r, l, func() { a.usageTitle(*of, r.color) })
	}
}

// usageTitle builds what a request was sent for over its number and its time.
func (a *App) usageTitle(of usageRequest, ink s.Color) {
	ui.Row().Style(s.Gap(gapLoose)).Children(func() {
		a.mark(of.mark, a.look.text2, iconSize)
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Text(of.title).Style(s.FontSize(sizeUI), s.TextColor(ink), s.SingleLine(true)).Tooltip(of.tip)
			under := of.ref
			if under != "" && of.stamp != "" {
				under += " · "
			}
			if under += of.stamp; under != "" {
				a.label(under).Style(s.FontFeatures("tnum"))
			}
		})
	})
}

func (a *App) usageCells(r usageRow, l usageLayout, first func()) {
	height := float32(usageRowHeight)
	if r.request != nil && l.request >= usageRequestWidth {
		height += cardHead
	}
	ui.Row().Key(r.key).Style(s.Height(height), s.NoShrink(true), s.Gap(l.gap), s.FontWeight(s.Weight(r.weight))).Children(func() {
		ui.Column().Style(s.Grow(usageRequestGrow), s.Basis(l.request), s.MinWidth(0)).Children(first)
		for i, text := range r.cells[1:] {
			if r.head {
				text = l.heads[i+1]
			}
			cell := a.cell(text, l.widths[i], r.color).Style(s.Grow(1), s.FontSize(l.size))
			if text != r.cells[i+1] || textWidth(text, l.size) > l.widths[i] {
				cell.Tooltip(r.cells[i+1])
			}
		}
	})
}
