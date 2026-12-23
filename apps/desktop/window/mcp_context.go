package window

import (
	"cmp"
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// mcpSize is what a server or a tool takes, in tokens.
type mcpSize struct {
	name   string
	tokens int
}

// mcpEstimate is what the servers take together, and each server and tool of it.
type mcpEstimate struct {
	total          int
	servers, tools []mcpSize
}

// estimateMCP adds up the connected servers and their enabled tools, each list
// with the largest first. A conversation may keep an
// older set of definitions, so this measures the current configuration.
func estimateMCP(list contract.MCPServerList) mcpEstimate {
	var result mcpEstimate
	for _, server := range list.Servers {
		if server.Disabled || server.State != contract.MCPStateConnected {
			continue
		}
		st := standingOf(server)
		result.total += st.tokens
		result.servers = append(result.servers, mcpSize{server.Name, st.tokens})
		for _, tool := range server.Tools {
			if !tool.Disabled {
				result.tools = append(result.tools, mcpSize{contract.MCPToolID(server.Name, tool.Name), tool.Tokens})
			}
		}
	}
	largest := func(x, y mcpSize) int { return cmp.Compare(y.tokens, x.tokens) }
	slices.SortStableFunc(result.servers, largest)
	slices.SortStableFunc(result.tools, largest)
	return result
}

// The ways the context the servers take is grouped, by their place in the
// choice.
const (
	mcpByServer = iota
	mcpByTool
)

// The sizes of the page of what the servers take, in points.
const (
	mcpColumn       = 82
	mcpSegmentWidth = 154
	mcpBarHeight    = 5
	mcpUsageRow     = 42
)

// context replaces the list so even long tool names have their own space.
func (v *mcpView) context() {
	a := v.a
	v.list.reload()
	a.pageProblems([]*ui.Signal[string]{v.loadError}, v.problems)
	ui.Column().Style(s.Margin(settingsRowInset, 0, 0, 0)).Children(func() {
		ui.Dynamic(func() {
			usage := estimateMCP(v.list.Get())
			v.total(usage, a.picker.windowTokens())
			if v.by.Get() == mcpByTool {
				v.breakdown("Tool", usage.tools)
			} else {
				v.breakdown("Server", usage.servers)
			}
		})
	})
}

// groupChoice builds the choice of how the context is grouped.
func (v *mcpView) groupChoice() {
	seg := v.a.segmentFrame(v.by)
	seg.Group.Style(s.Width(mcpSegmentWidth)).Label("Group by").Children(func() {
		for i, name := range []string{mcpByServer: "By server", mcpByTool: "By tool"} {
			v.a.segment(seg.Segment(), "mcp-by", name, func() bool { return v.by.Get() == i })
		}
	})
}

// mcpTokenLabel writes an estimate in full, which keeps neighboring ones
// distinct even when both round to 1k.
func mcpTokenLabel(total int) string { return "≈ " + plural(total, "token") }

// total builds what all the servers take, and their share of the window of the
// model when that is known.
func (v *mcpView) total(usage mcpEstimate, window int) {
	a := v.a
	a.block().Style(s.Padding(rowStart), s.Gap(rowGap), s.NoShrink(true)).Children(func() {
		ui.Row().Style(s.Gap(rowGap), s.Align(s.Baseline)).Children(func() {
			ui.Text("Enabled tool definitions").Style(s.FontSize(sizeUI), s.Grow(1), s.MinWidth(0))
			a.figures(mcpTokenLabel(usage.total), a.look.text).Style(s.FontSize(sizeUI))
			if window > 0 {
				share := float64(usage.total) / float64(window)
				a.figures(fineShare(share)+" of "+thousands(window), a.look.text2)
			}
		})
		if window > 0 {
			v.bar(usage.total, window)
		}
	})
	note := fmt.Sprintf("%s on %s. Existing conversations may use a different set.", plural(len(usage.tools), "tool"), plural(len(usage.servers), "connected server"))
	ui.Text(note).Style(s.FontSize(sizeCaption), s.TextColor(a.look.text2), s.Margin(gapLoose, rowEnd, settingsGroupGap, rowStart))
}

// breakdown builds the table of what each of rows takes, the first one the
// largest.
func (v *mcpView) breakdown(title string, rows []mcpSize) {
	a := v.a
	if len(rows) == 0 {
		return
	}
	ui.Row().Style(s.Padding(0, rowEnd, gapTight, rowStart)).Children(func() {
		a.figures(title, a.look.text2).Style(s.Grow(1))
		a.figures("Est. tokens", a.look.text2)
	})
	a.settingsBlock("mcp-sizes", func() {
		for _, row := range rows {
			ui.Row().Key(row.name).Style(s.Height(mcpUsageRow), s.Gap(rowGap), s.Align(s.Center)).Children(func() {
				ui.Text(row.name).Tooltip(row.name).Style(s.SingleLine(true), s.FontSize(sizeUI), s.Width(0), s.Grow(1), s.MinWidth(0)).TruncateMiddle()
				ui.Box().Style(s.Width(0), s.Grow(1)).Children(func() { v.bar(row.tokens, rows[0].tokens) })
				a.figures(grouped(row.tokens), a.look.text).Style(s.Width(mcpColumn), s.TextAlign(s.End), s.FontSize(sizeUI))
			})
		}
	})
}

// bar builds a bar filled as far as value is of full.
func (v *mcpView) bar(value, full int) {
	ui.Row().Style(s.Height(mcpBarHeight), s.Width(s.Fill), s.Background(v.a.look.fill2), s.Radius(partsRound)).Children(func() {
		ui.Box().Style(s.Height(s.Fill), s.Grow(float32(value)), s.Background(partSigns[partTools].ink), s.Radius(partsRound))
		ui.Box().Style(s.Grow(float32(max(0, full-value))))
	})
}
