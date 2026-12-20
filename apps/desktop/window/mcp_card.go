package window

import (
	"fmt"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The card reports the shared connections, independent of the open Session.
type mcpSummary struct {
	connected, tools int
	failure          string
}

func mcpSummaryOf(list contract.MCPServerList) mcpSummary {
	var result mcpSummary
	for _, server := range list.Servers {
		switch server.State {
		case contract.MCPStateConnected:
			result.connected++
			count, _ := mcpToolTotals(server)
			result.tools += count
		case contract.MCPStateFailed:
			if result.failure == "" {
				result.failure = server.Name
			}
		}
	}
	return result
}

func (m mcpSummary) line() string {
	return fmt.Sprintf("MCP · %d connected", m.connected)
}

const mcpCardRow = 24

func (a *App) mcpCardHeight(card CardPref) float32 {
	if card.Size == cardLarge {
		return float32(len(a.mcp.list.Get().Servers)) * mcpCardRow
	}
	return mcpCardRow
}

func (a *App) mcpCard(card CardPref) {
	ui.Dynamic(func() {
		list := a.mcp.list.Get()
		summary := mcpSummaryOf(list)
		if card.Size == cardSmall {
			a.mcpSmallCard(card, summary, len(list.Servers))
			return
		}
		a.cardTitle("MCP servers", func() string { return fmt.Sprintf("%d connected", summary.connected) }, a.look.text2)
		if card.Size == cardLarge {
			for _, server := range list.Servers {
				a.mcpCardServer(server)
			}
			return
		}
		note, ink := plural(summary.tools, "tool")+" enabled", a.look.text2
		if summary.failure != "" {
			note, ink = summary.failure+" · Failed", a.look.bad
		}
		ui.Row().Style(s.Height(mcpCardRow), s.Align(s.Center)).Children(func() {
			ui.Text(note).Style(s.FontSize(sizeCaption), s.TextColor(ink), s.SingleLine(true), s.MinWidth(0), s.Grow(1)).TruncateMiddle()
			a.mark(iconRight, a.look.text2, iconSize)
		})
	})
}

func (a *App) mcpSmallCard(card CardPref, summary mcpSummary, total int) {
	if card.Place == placeComposer {
		ui.Row().Style(s.Height(s.Fill), s.Align(s.Center)).Children(func() { a.figures(summary.line(), a.look.text2) })
		return
	}
	a.cardFigure("MCP servers", strconv.Itoa(summary.connected), "/ "+strconv.Itoa(total), a.look.text)
	a.figures("Connected", a.look.text2)
}

func (a *App) mcpCardServer(server contract.MCPServerInfo) {
	status, ink := "Idle", a.look.text2
	switch server.State {
	case contract.MCPStateConnected:
		n, _ := mcpToolTotals(server)
		status = plural(n, "tool") + " enabled"
	case contract.MCPStateFailed:
		status, ink = "Failed", a.look.bad
	case contract.MCPStateOff:
		status = "Off"
	}
	ui.Row().Style(s.Height(mcpCardRow), s.Gap(rowGap), s.Align(s.Center)).Children(func() {
		ui.Text(server.Name).Style(s.FontSize(sizeCaption), s.SingleLine(true), s.MinWidth(0), s.Grow(1)).TruncateMiddle()
		a.figures(status, ink)
	})
}
