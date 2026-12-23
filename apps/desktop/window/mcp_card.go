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

// mcpTitle names the card of the MCP servers.
const mcpTitle = "MCP servers"

// mcpCard is the card of the shared MCP servers: how many are connected and how
// many tools they have, and in the large one each server. A click opens what
// they take of the Context.
func mcpCard() cardKind {
	return cardKind{
		name: cardMCP, title: mcpTitle, icon: iconToolOther, place: placeSidebar, size: cardMedium,
		speaks: func(a *App) bool { return len(a.mcp.list.Get().Servers) > 0 },
		body:   func(a *App, _ *conversation, card CardPref) { a.mcp.mcpFace(card) },
		tall:   func(a *App, card CardPref, _ float32) float32 { return a.mcp.mcpCardHeight(card) },
		line:   func(a *App) float32 { return a.mcp.mcpLineWidth() },
		page: cardPage{view: func(a *App, cv *conversation, _ string) chartView {
			return plainPage(func() { a.mcpSessionPage(cv) })
		}},
	}
}

// mcpHere is the MCP servers as the open conversation has them: one that is off
// for it alone is off here too.
func (v *mcpView) mcpHere() contract.MCPServerList {
	list := v.list.Get()
	info, _ := v.a.convs.session(v.a.convs.currentID())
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

func (v *mcpView) mcpTally(m mcpSummary) tally {
	if m.failed > 0 {
		return tally{iconAlert, v.a.look.bad, m.failed, "failed"}
	}
	return tally{mcpToolsIcon, v.a.look.text2, m.tools, pluralWord(m.tools, "tool")}
}

// mcpLineWidth includes the MCP label, the connection ratio
// and one tally of enabled tools or failed connections.
func (v *mcpView) mcpLineWidth() float32 {
	m := mcpSummaryOf(v.mcpHere())
	t := v.mcpTally(m)
	return iconSize + kindGap + 2*kindApart + textWidth("MCP", sizeCaption) + textWidth(m.ratio(), sizeCaption) + textWidth(strconv.Itoa(t.n), sizeCaption)
}

// The sizes of the medium and the large card, in points, and the shares of the
// room that a name and a state take.
const (
	mcpCardRow     = 24
	mcpHeadGap     = 6
	mcpStatusWidth = 90
	mcpToolsWidth  = 36
	mcpNameShare   = 3
	mcpStatusShare = 2
)

func (v *mcpView) mcpCardHeight(card CardPref) float32 {
	if card.Size == cardLarge {
		return mcpHeadGap + float32(len(v.list.Get().Servers))*mcpCardRow
	}
	return mcpCardRow
}

func (v *mcpView) mcpFace(card CardPref) {
	ui.Dynamic(func() {
		list := v.mcpHere()
		summary := mcpSummaryOf(list)
		switch card.Size {
		case cardSmall:
			v.mcpSmallCard(card, summary)
		case cardMedium:
			v.mcpMediumCard(summary)
		case cardLarge:
			v.mcpLargeCard(list, summary)
		}
	})
}

func (v *mcpView) mcpSmallCard(card CardPref, m mcpSummary) {
	a := v.a
	t := v.mcpTally(m)
	if card.Place == placeComposer {
		ui.Row().Style(s.Height(s.Fill), s.Align(s.Center), s.Gap(kindApart)).Children(func() {
			a.figures("MCP", a.look.text2).Style(s.Grow(1))
			a.figures(m.ratio(), a.look.text2).Tooltip(m.ratio() + " connected")
			a.tallyCell(t, iconSize, kindGap)
		})
		return
	}
	a.cardFigure(mcpTitle, strconv.Itoa(m.connected), "/ "+strconv.Itoa(m.total), a.look.text)
	ui.Row().Style(s.Height(cardHead), s.Gap(kindGap), s.Align(s.Center)).Children(func() {
		a.mark(t.mark, t.ink, iconSize)
		a.figures(t.says(), t.ink)
	})
}

func (v *mcpView) mcpMediumCard(m mcpSummary) {
	a := v.a
	a.headLine(mcpTitle, func() { a.figures(m.ratio()+" connected", a.look.text2) })
	t := v.mcpTally(m)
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

// The columns of the large card, the same in both places. That of the state keeps
// room for its icon and "Connected", also in the sidebar, the name takes the rest
// with it, and the count of tools stays at the right edge however many digits it
// has.
var (
	mcpColumns   = s.Of(s.NoShrink(true), s.Gap(rowGap), s.Align(s.Center))
	mcpNameCell  = s.Of(s.Width(0), s.Grow(mcpNameShare), s.MinWidth(0), s.FontSize(sizeCaption), s.SingleLine(true))
	mcpToolsCell = s.Of(s.Width(mcpToolsWidth), s.TextAlign(s.End))
)

func (v *mcpView) mcpStatusCell(mark *ui.SVG, ink s.Color, text string, textInk s.Color) ui.Element {
	return ui.Row().Style(s.Width(0), s.Grow(mcpStatusShare), s.MinWidth(mcpStatusWidth), s.Gap(kindGap), s.Align(s.Center)).Children(func() {
		if mark == nil {
			ui.Box().Style(s.Width(iconSize), s.NoShrink(true))
		} else {
			v.a.mark(mark, ink, iconSize)
		}
		v.a.figures(text, textInk)
	})
}

func (v *mcpView) mcpLargeCard(list contract.MCPServerList, m mcpSummary) {
	a := v.a
	ui.Row().Style(mcpColumns, s.Height(cardHead), s.Margin(0, 0, mcpHeadGap, 0)).Children(func() {
		ui.Row().Style(mcpNameCell).Children(func() {
			ui.Box().Style(s.Width(cardIconSlot), s.NoShrink(true))
			a.figures(mcpTitle, a.look.text2)
		})
		v.mcpStatusCell(nil, a.look.text2, m.ratio(), a.look.text2).Tooltip(m.ratio() + " connected")
		a.figures("Tools", a.look.text2).Style(mcpToolsCell, cardActive(s.X(-cardIconSlot))).Tooltip("Enabled tools")
	})
	for _, server := range list.Servers {
		v.mcpCardServer(server)
	}
}

func (v *mcpView) mcpCardServer(server contract.MCPServerInfo) {
	a := v.a
	nameInk, statusInk, countInk := a.look.text, a.look.text2, a.look.muted
	state, mark, ink := "Idle", clockIcon, a.look.muted
	count := notKnown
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
		v.mcpStatusCell(mark, ink, state, statusInk)
		a.figures(count, countInk).Style(mcpToolsCell)
	})
}
