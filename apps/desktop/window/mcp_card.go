package window

import (
	"fmt"
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

var (
	mcpToolsIcon = icon(`<path d="M13.4 5.2a3.8 3.8 0 0 1-4.9 4.2l-4.1 4.1a1.4 1.4 0 0 1-2-2l4.1-4.1a3.8 3.8 0 0 1 4.3-4.9L8.6 4.7l.6 2.1 2.1.6z"/>`)
	mcpOffIcon   = icon(`<path d="M8 2.1v5.4M4.6 4.1a5.3 5.3 0 1 0 6.8 0"/>`)
)

// mcpHere is the MCP servers as the open conversation has them: one that is off
// for it alone is off here too.
func (a *App) mcpHere() contract.MCPServerList {
	list := a.mcp.list.Get()
	info, _ := a.session(a.convID())
	if len(info.MCPOff) == 0 {
		return list
	}
	list.Servers = slices.Clone(list.Servers)
	for i := range list.Servers {
		if slices.Contains(info.MCPOff, list.Servers[i].Name) {
			list.Servers[i].State = contract.MCPStateOff
		}
	}
	return list
}

// mcpSummary counts the servers and the tools a conversation has.
type mcpSummary struct {
	connected, total, tools, failed int
	failure                         string
}

func mcpSummaryOf(list contract.MCPServerList) mcpSummary {
	result := mcpSummary{total: len(list.Servers)}
	for _, server := range list.Servers {
		switch server.State {
		case contract.MCPStateConnected:
			result.connected++
			count, _ := mcpToolTotals(server)
			result.tools += count
		case contract.MCPStateFailed:
			result.failed++
			if result.failure == "" {
				result.failure = server.Name
			}
		}
	}
	return result
}

func (m mcpSummary) ratio() string {
	return fmt.Sprintf("%d/%d", m.connected, m.total)
}

func (a *App) mcpTally(m mcpSummary) tally {
	if m.failed > 0 {
		return tally{iconAlert, a.look.bad, m.failed, "failed"}
	}
	word := "tools"
	if m.tools == 1 {
		word = "tool"
	}
	return tally{mcpToolsIcon, a.look.text2, m.tools, word}
}

// mcpLineWidth includes the MCP label, the connection ratio
// and one tally of enabled tools or failed connections.
func (a *App) mcpLineWidth() float32 {
	m := mcpSummaryOf(a.mcpHere())
	t := a.mcpTally(m)
	return iconSize + kindGap + 2*kindApart + textWidth("MCP", sizeCaption) + textWidth(m.ratio(), sizeCaption) + textWidth(strconv.Itoa(t.n), sizeCaption)
}

// The large card uses the same columns in both places. Leave enough room
// for the checked circle and “Connected” even in the sidebar.
const (
	mcpCardRow     = 24
	mcpHeadGap     = 6
	mcpStatusWidth = 90
	mcpToolsWidth  = 36
	mcpNameShare   = 3
	mcpStatusShare = 2
)

func (a *App) mcpCardHeight(card CardPref) float32 {
	if card.Size == cardLarge {
		return mcpHeadGap + float32(len(a.mcp.list.Get().Servers))*mcpCardRow
	}
	return mcpCardRow
}

func (a *App) mcpCard(card CardPref) {
	ui.Dynamic(func() {
		list := a.mcpHere()
		summary := mcpSummaryOf(list)
		switch card.Size {
		case cardSmall:
			a.mcpSmallCard(card, summary)
		case cardMedium:
			a.mcpMediumCard(summary)
		case cardLarge:
			a.mcpLargeCard(list, summary)
		}
	})
}

func (a *App) mcpSmallCard(card CardPref, m mcpSummary) {
	t := a.mcpTally(m)
	if card.Place == placeComposer {
		ui.Row().Style(s.Height(s.Fill), s.Align(s.Center), s.Gap(kindApart)).Children(func() {
			a.figures("MCP", a.look.text2).Style(s.Grow(1))
			a.figures(m.ratio(), a.look.text2).Tooltip(m.ratio() + " connected")
			a.tallyCell(t, iconSize, kindGap)
		})
		return
	}
	a.cardFigure("MCP servers", strconv.Itoa(m.connected), "/ "+strconv.Itoa(m.total), a.look.text)
	ui.Row().Style(s.Height(cardHead), s.Gap(kindGap), s.Align(s.Center)).Children(func() {
		a.mark(t.mark, t.ink, iconSize)
		a.figures(t.says(), t.ink)
	})
}

func (a *App) mcpMediumCard(m mcpSummary) {
	a.headLine("MCP servers", func() { a.figures(m.ratio()+" connected", a.look.text2) })
	t := a.mcpTally(m)
	note := t.says() + " enabled"
	switch {
	case m.failed == 1:
		note = m.failure + " · Failed"
	case m.failed > 1:
		note = plural(m.failed, "server") + " failed"
	}
	ui.Row().Style(s.Height(mcpCardRow), s.Gap(kindGap), s.Align(s.Center)).Children(func() {
		a.mark(t.mark, t.ink, iconSize)
		ui.Text(note).Tooltip(note).Style(s.FontSize(sizeCaption), s.TextColor(t.ink), s.SingleLine(true), s.MinWidth(0), s.Grow(1)).TruncateMiddle()
	})
}

// Both places give the state column enough width for its icon and
// "Connected". The remaining width is shared with the name. The last
// column stays at the right edge regardless of the number of digits.
var (
	mcpColumns   = s.Of(s.NoShrink(true), s.Gap(rowGap), s.Align(s.Center))
	mcpNameCell  = s.Of(s.Width(0), s.Grow(mcpNameShare), s.MinWidth(0), s.FontSize(sizeCaption), s.SingleLine(true))
	mcpToolsCell = s.Of(s.Width(mcpToolsWidth), s.TextAlign(s.End))
)

func (a *App) mcpStatusCell(mark *ui.SVG, ink s.Color, text string, textInk s.Color) ui.Element {
	return ui.Row().Style(s.Width(0), s.Grow(mcpStatusShare), s.MinWidth(mcpStatusWidth), s.Gap(kindGap), s.Align(s.Center)).Children(func() {
		if mark == nil {
			ui.Box().Style(s.Width(iconSize), s.NoShrink(true))
		} else {
			a.mark(mark, ink, iconSize)
		}
		a.figures(text, textInk)
	})
}

func (a *App) mcpLargeCard(list contract.MCPServerList, m mcpSummary) {
	ui.Row().Style(mcpColumns, s.Height(cardHead), s.Margin(0, 0, mcpHeadGap, 0)).Children(func() {
		ui.Row().Style(mcpNameCell).Children(func() {
			ui.Box().Style(s.Width(cardIconSlot), s.NoShrink(true))
			a.figures("MCP servers", a.look.text2)
		})
		a.mcpStatusCell(nil, a.look.text2, m.ratio(), a.look.text2).Tooltip(m.ratio() + " connected")
		a.figures("Tools", a.look.text2).Style(mcpToolsCell, cardActive(s.X(-cardIconSlot))).Tooltip("Enabled tools")
	})
	for _, server := range list.Servers {
		a.mcpCardServer(server)
	}
}

func (a *App) mcpCardServer(server contract.MCPServerInfo) {
	nameInk, statusInk, countInk := a.look.text, a.look.text2, a.look.muted
	state, mark, ink := "Idle", clockIcon, a.look.muted
	count := "—"
	switch server.State {
	case contract.MCPStateConnected:
		n, _ := mcpToolTotals(server)
		count, countInk = strconv.Itoa(n), a.look.text
		state, mark, ink = "Connected", iconDone, a.look.ok
	case contract.MCPStateFailed:
		state, mark, ink = "Failed", iconAlert, a.look.bad
		statusInk = a.look.bad
	case contract.MCPStateOff:
		state, mark = "Off", mcpOffIcon
		nameInk = a.look.text2
	}
	ui.Row().Style(mcpColumns, s.Height(mcpCardRow)).Children(func() {
		ui.Text(server.Name).Tooltip(server.Name).Style(mcpNameCell, s.TextColor(nameInk)).TruncateMiddle()
		a.mcpStatusCell(mark, ink, state, statusInk)
		a.figures(count, countInk).Style(mcpToolsCell)
	})
}
