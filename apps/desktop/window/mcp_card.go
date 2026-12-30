package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

var (
	iconWrench = icon(`<path d="M13.4 5.2a3.8 3.8 0 0 1-4.9 4.2l-4.1 4.1a1.4 1.4 0 0 1-2-2l4.1-4.1a3.8 3.8 0 0 1 4.3-4.9L8.6 4.7l.6 2.1 2.1.6z"/>`)
	iconPower  = icon(`<path d="M8 2.1v5.4M4.6 4.1a5.3 5.3 0 1 0 6.8 0"/>`)
)

// mcpTitle names the MCP servers: their card and their page of Settings.
const mcpTitle = "MCP servers"

// mcpCard is the card of the shared MCP servers: how many are connected and how
// many tools they have, and in the large one each server. A click opens what
// they take of the Context.
func mcpCard() cardKind {
	return cardKind{
		name: cardMCP, title: mcpTitle, icon: iconToolOther, place: placeSidebar, size: cardMedium,
		speaks: func(a *App) bool { return a.mcp.enabled() },
		body:   func(a *App, _ *conversation, card CardPref) { a.mcp.face(card) },
		tall:   func(a *App, card CardPref, _ float32) float32 { return a.mcp.cardHeight(card) },
		line:   func(a *App) float32 { return a.mcp.lineWidth() },
		page: cardPage{view: func(a *App, cv *conversation, _ string) chartView {
			return plainPage(func() { a.mcpSessionPage(cv) })
		}},
	}
}

// here is the MCP servers as the open conversation has them: one that is off
// for it alone is off here too.
func (v *mcpView) here() contract.MCPServerList {
	info, _ := v.a.convs.session(v.a.convs.currentID())
	return withOff(v.list.Get(), info.MCPOff)
}

// mcpTally is what the card counts: the connections that failed, or the enabled
// tools when none did.
func mcpTally(m mcpSummary) tally {
	if m.failed > 0 {
		return tally{iconAlert, colors.bad, m.failed, "failed"}
	}
	return tally{iconWrench, colors.text2, m.tools, pluralWord(m.tools, "tool")}
}

// lineWidth is the width of the card on one line: its name, how many servers
// are connected, and its tally.
func (v *mcpView) lineWidth() float32 {
	m := mcpSummaryOf(v.here())
	t := mcpTally(m)
	return iconSize + kindGap + 2*gapLoose + textWidth("MCP", sizeCaption) + textWidth(m.connected.tight(), sizeCaption) + textWidth(t.count(), sizeCaption)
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

// cardHeight is the height of the card below its head.
func (v *mcpView) cardHeight(card CardPref) float32 {
	if card.Size == cardLarge {
		return mcpHeadGap + float32(len(v.list.Get().Servers))*mcpCardRow
	}
	return mcpCardRow
}

// face builds the card at its size.
func (v *mcpView) face(card CardPref) {
	ui.Dynamic(func() {
		list := v.here()
		summary := mcpSummaryOf(list)
		switch card.Size {
		case cardSmall:
			mcpSmall(card, summary)
		case cardMedium:
			mcpMedium(summary)
		case cardLarge:
			v.mcpLarge(list, summary)
		}
	})
}

func mcpSmall(card CardPref, m mcpSummary) {
	t := mcpTally(m)
	if card.Place == placeComposer {
		lineFaceWith("MCP", func() {
			figures(m.connected.tight(), colors.text2).Tooltip(m.connected.tight() + " connected")
			tallyCell(t, iconSize, kindGap)
		})
		return
	}
	cardFigure(mcpTitle, grouped(m.connected.n), m.connected.after(), colors.text)
	ui.Row().Style(s.Height(cardHead), s.Gap(kindGap), s.Align(s.Center)).Children(func() {
		iconIn(t.mark, t.ink, iconSize)
		figures(t.says(), t.ink)
	})
}

func mcpMedium(m mcpSummary) {
	headLine(mcpTitle, func() { figures(m.connected.tight()+" connected", colors.text2) })
	t := mcpTally(m)
	note := t.says() + " enabled"
	switch {
	case m.failed == 1:
		note = m.failure + " · Failed"
	case m.failed > 1:
		note = plural(m.failed, "server") + " failed"
	}
	ui.Row().Style(s.Height(mcpCardRow), s.Gap(kindGap), s.Align(s.Center)).Children(func() {
		iconIn(t.mark, t.ink, iconSize)
		ui.Text(note).TooltipTruncated().Style(s.FontSize(sizeCaption), s.TextColor(t.ink), s.SingleLine(true), s.MinWidth(0), s.Grow(1)).TruncateMiddle()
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

// statusCell builds the column of a server's state: a mark, or its room for
// none, and a word.
func statusCell(mark *ui.SVG, ink s.Color, text string, textInk s.Color) ui.Element {
	return ui.Row().Style(s.Width(0), s.Grow(mcpStatusShare), s.MinWidth(mcpStatusWidth), s.Gap(kindGap), s.Align(s.Center)).Children(func() {
		if mark == nil {
			ui.Box().Style(s.Width(iconSize), s.NoShrink(true))
		} else {
			iconIn(mark, ink, iconSize)
		}
		figures(text, textInk)
	})
}

func (v *mcpView) mcpLarge(list contract.MCPServerList, m mcpSummary) {
	ui.Row().Style(mcpColumns, s.Height(cardHead), s.Margin(0, 0, mcpHeadGap, 0)).Children(func() {
		ui.Row().Style(mcpNameCell).Children(func() {
			ui.Box().Style(s.Width(cardIconSlot), s.NoShrink(true))
			figures(mcpTitle, colors.text2)
			expandHint().Style(s.Margin(0, 0, 0, gapTight))
		})
		statusCell(nil, colors.text2, m.connected.tight(), colors.text2).Tooltip(m.connected.tight() + " connected")
		figures("Tools", colors.text2).Style(mcpToolsCell).Tooltip("Enabled tools")
	})
	for _, server := range list.Servers {
		v.mcpCardServer(server)
	}
}

// serverLook is how a card shows the state of a server: its mark, the mark's ink,
// and the ink of the word beside it.
func serverLook(state contract.MCPState) (mark *ui.SVG, ink, word s.Color) {
	look := colors
	switch state {
	case contract.MCPStateConnected:
		return iconDone, look.ok, look.text2
	case contract.MCPStateFailed:
		return iconAlert, look.bad, look.bad
	case contract.MCPStateOff:
		return iconPower, look.muted, look.text2
	}
	return iconClock, look.muted, look.text2
}

// mcpCardServer builds the row of a server on the large card. Its tools count
// while it is connected, since an idle server may list others as it starts.
func (v *mcpView) mcpCardServer(server contract.MCPServerInfo) {
	st := standingOf(server)
	mark, ink, word := serverLook(st.state)
	name, count, countInk := colors.text, notKnown, colors.muted
	switch st.state {
	case contract.MCPStateConnected:
		count, countInk = grouped(st.enabled), colors.text
	case contract.MCPStateOff:
		name = colors.text2
	}
	ui.Row().Style(mcpColumns, s.Height(mcpCardRow)).Children(func() {
		v.a.room.besideOverview(ui.Text(server.Name).TooltipTruncated()).Style(mcpNameCell, s.TextColor(name)).TruncateMiddle()
		statusCell(mark, ink, st.short, word)
		figures(count, countInk).Style(mcpToolsCell)
	})
}
