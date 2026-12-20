package window

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// mcpToolTotals counts the enabled definitions in a listing. The separate
// server token estimate describes a catalog entry, not a tool definition.
func mcpToolTotals(server contract.MCPServerInfo) (count, tokens int) {
	for _, tool := range server.Tools {
		if !tool.Disabled {
			count++
			tokens += tool.Tokens
		}
	}
	return count, tokens
}

type mcpSize struct {
	name   string
	tokens int
}

type mcpEstimate struct {
	total          int
	servers, tools []mcpSize
}

// estimateMCP uses only connected servers. A conversation may keep an
// older set of definitions, so this measures the current configuration.
func estimateMCP(list contract.MCPServerList) mcpEstimate {
	var result mcpEstimate
	for _, server := range list.Servers {
		if server.Disabled || server.State != contract.MCPStateConnected {
			continue
		}
		_, sum := mcpToolTotals(server)
		result.total += sum
		result.servers = append(result.servers, mcpSize{server.Name, sum})
		for _, tool := range server.Tools {
			if !tool.Disabled {
				result.tools = append(result.tools, mcpSize{server.Name + "." + tool.Name, tool.Tokens})
			}
		}
	}
	return result
}

const (
	mcpColumn       = 82
	mcpByTool       = 1
	mcpSegmentWidth = 154
	mcpBarHeight    = 5
	mcpUsageRow     = 42
)

// mcpContext replaces the list so even long tool names have their own space.
func (a *App) mcpContext() {
	v := &a.mcp
	ui.Row().Style(s.Height(controlHeight), s.Align(s.Center), s.Gap(gapLoose), s.Margin(0, 0, settingsTitleGap, 0)).Children(func() {
		a.iconButton("mcp-back", iconLeft, "Back to MCP servers").OnClick(func() { v.usage.Set(false) })
		ui.Text("MCP context").Style(s.FontSize(pageTitle), stressed, s.Grow(1))
		seg := ui.SegmentedBase(v.by)
		seg.Group.Style(s.Width(mcpSegmentWidth), s.Padding(2), s.Radius(radiusPick+2), s.Background(a.look.fill)).Label("Group by").Children(func() {
			for i, name := range []string{"By server", "By tool"} {
				a.segment(seg.Segment(), "mcp-by", name, func() bool { return v.by.Get() == i })
			}
		})
	})
	a.mcpProblems()
	ui.Dynamic(func() {
		usage := estimateMCP(v.list.Get())
		a.mcpTotal(usage, a.windowTokens())
		if v.by.Get() == mcpByTool {
			a.mcpBreakdown("Tool", usage.tools)
		} else {
			a.mcpBreakdown("Server", usage.servers)
		}
	})
}

func mcpTokenLabel(total int) string {
	if total == 1 {
		return "≈ 1 token"
	}
	return "≈ " + mcpDigits(total) + " tokens"
}

func (a *App) mcpTotal(usage mcpEstimate, window int) {
	a.block().Style(s.Padding(rowStart), s.Gap(rowGap), s.NoShrink(true)).Children(func() {
		ui.Row().Style(s.Gap(rowGap), s.Align(s.Baseline)).Children(func() {
			ui.Text("Enabled tool definitions").Style(s.FontSize(sizeUI), s.Grow(1), s.MinWidth(0))
			a.figures(mcpTokenLabel(usage.total), a.look.text).Style(s.FontSize(sizeUI))
			if window > 0 {
				share := float64(usage.total) / float64(window)
				a.figures(mcpShare(share)+" of "+thousands(window), a.look.text2)
			}
		})
		if window > 0 {
			a.mcpBar(usage.total, window)
		}
	})
	note := fmt.Sprintf("%s on %s. Existing conversations may use a different set.", plural(len(usage.tools), "tool"), plural(len(usage.servers), "connected server"))
	ui.Text(note).Style(s.FontSize(sizeCaption), s.TextColor(a.look.text2), s.Margin(gapLoose, rowEnd, settingsGroupGap, rowStart))
}

func (a *App) mcpBreakdown(title string, rows []mcpSize) {
	if len(rows) == 0 {
		return
	}
	slices.SortStableFunc(rows, func(x, y mcpSize) int { return cmp.Compare(y.tokens, x.tokens) })
	ui.Row().Style(s.Padding(0, rowEnd, gapTight, rowStart)).Children(func() {
		a.figures(title, a.look.text2).Style(s.Grow(1))
		a.figures("Est. tokens", a.look.text2)
	})
	a.settingsBlock("mcp-sizes", func() {
		for _, row := range rows {
			ui.Row().Key(row.name).Style(s.Height(mcpUsageRow), s.Gap(rowGap), s.Align(s.Center)).Children(func() {
				ui.Text(row.name).Tooltip(row.name).Style(s.SingleLine(true), s.FontSize(sizeUI), s.Width(0), s.Grow(1), s.MinWidth(0)).TruncateMiddle()
				ui.Box().Style(s.Width(0), s.Grow(1)).Children(func() { a.mcpBar(row.tokens, rows[0].tokens) })
				a.figures(mcpDigits(row.tokens), a.look.text).Style(s.Width(mcpColumn), s.TextAlign(s.End), s.FontSize(sizeUI))
			})
		}
	})
}

func (a *App) mcpBar(value, full int) {
	ui.Row().Style(s.Height(mcpBarHeight), s.Width(s.Fill), s.Background(a.look.fill2), s.Radius(partsRound)).Children(func() {
		ui.Box().Style(s.Height(s.Fill), s.Grow(float32(value)), s.Background(a.look.parts[1]), s.Radius(partsRound))
		ui.Box().Style(s.Grow(float32(max(0, full-value))))
	})
}

func mcpShare(share float64) string {
	const tenthPercent = 0.001
	if share > 0 && share < tenthPercent {
		return "<0.1%"
	}
	return fmt.Sprintf("%.1f%%", share*percent)
}

// mcpDigits keeps neighboring estimates distinct even when both round to 1k.
func mcpDigits(n int) string {
	digits := strconv.Itoa(n)
	const group = 3
	for i := len(digits) - group; i > 0; i -= group {
		digits = digits[:i] + "," + digits[i:]
	}
	return digits
}
