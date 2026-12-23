package window

import (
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

// tally is what the card counts: the connections that failed, or the enabled
// tools when none did.
func (v *mcpView) tally(m mcpSummary) tally {
	if m.failed > 0 {
		return tally{iconAlert, v.a.look.bad, m.failed, "failed"}
	}
	return tally{mcpToolsIcon, v.a.look.text2, m.tools, pluralWord(m.tools, "tool")}
}

// lineWidth is the width of the card on one line: its name, how many servers
// are connected, and its tally.
func (v *mcpView) lineWidth() float32 {
	m := mcpSummaryOf(v.here())
	t := v.tally(m)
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
			v.smallCard(card, summary)
		case cardMedium:
			v.mediumCard(summary)
		case cardLarge:
			v.largeCard(list, summary)
		}
	})
}

func (v *mcpView) smallCard(card CardPref, m mcpSummary) {
	a := v.a
	t := v.tally(m)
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

func (v *mcpView) mediumCard(m mcpSummary) {
	a := v.a
	a.headLine(mcpTitle, func() { a.figures(m.ratio()+" connected", a.look.text2) })
	t := v.tally(m)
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

// statusCell builds the column of a server's state: a mark, or its room for
// none, and a word.
func (v *mcpView) statusCell(mark *ui.SVG, ink s.Color, text string, textInk s.Color) ui.Element {
	return ui.Row().Style(s.Width(0), s.Grow(mcpStatusShare), s.MinWidth(mcpStatusWidth), s.Gap(kindGap), s.Align(s.Center)).Children(func() {
		if mark == nil {
			ui.Box().Style(s.Width(iconSize), s.NoShrink(true))
		} else {
			v.a.mark(mark, ink, iconSize)
		}
		v.a.figures(text, textInk)
	})
}

func (v *mcpView) largeCard(list contract.MCPServerList, m mcpSummary) {
	a := v.a
	ui.Row().Style(mcpColumns, s.Height(cardHead), s.Margin(0, 0, mcpHeadGap, 0)).Children(func() {
		ui.Row().Style(mcpNameCell).Children(func() {
			ui.Box().Style(s.Width(cardIconSlot), s.NoShrink(true))
			a.figures(mcpTitle, a.look.text2)
		})
		v.statusCell(nil, a.look.text2, m.ratio(), a.look.text2).Tooltip(m.ratio() + " connected")
		a.figures("Tools", a.look.text2).Style(mcpToolsCell, cardActive(s.X(-cardIconSlot))).Tooltip("Enabled tools")
	})
	for _, server := range list.Servers {
		v.cardServer(server)
	}
}

// cardLook is how a card shows the state of a server: its mark, the mark's ink,
// and the ink of the word beside it.
func (v *mcpView) cardLook(state contract.MCPState) (mark *ui.SVG, ink, word s.Color) {
	look := v.a.look
	switch state {
	case contract.MCPStateConnected:
		return iconDone, look.ok, look.text2
	case contract.MCPStateFailed:
		return iconAlert, look.bad, look.bad
	case contract.MCPStateOff:
		return mcpOffIcon, look.muted, look.text2
	}
	return clockIcon, look.muted, look.text2
}

// cardServer builds the row of a server on the large card. Its tools count
// while it is connected, since an idle server may list others as it starts.
func (v *mcpView) cardServer(server contract.MCPServerInfo) {
	a, st := v.a, standingOf(server)
	mark, ink, word := v.cardLook(st.state)
	name, count, countInk := a.look.text, notKnown, a.look.muted
	switch st.state {
	case contract.MCPStateConnected:
		count, countInk = strconv.Itoa(st.enabled), a.look.text
	case contract.MCPStateOff:
		name = a.look.text2
	}
	ui.Row().Style(mcpColumns, s.Height(mcpCardRow)).Children(func() {
		ui.Text(server.Name).Tooltip(server.Name).Style(mcpNameCell, s.TextColor(name)).TruncateMiddle()
		v.statusCell(mark, ink, st.short, word)
		a.figures(count, countInk).Style(mcpToolsCell)
	})
}
