package window

import (
	"cmp"
	"fmt"
	"math/bits"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// sideDetail is a set of the details that a card of the sidebar shows, with a flag
// for each.
type sideDetail uint8

const (
	showStatus sideDetail = 1 << iota
	showElapsed
	showUpdated
	showCreated
	showExchanges
	showContext
)

const (
	// usualDetails are those of a person who chose none.
	usualDetails = showStatus | showElapsed | showUpdated
	allDetails   = usualDetails | showCreated | showExchanges | showContext
)

// The name of the setting of the details in gotato config, and its value for a person
// who turned every detail off.
const (
	detailsSetting = "side_details"
	noDetails      = "none"
)

// The icons of the details, and of the row of the panel that chooses them.
var (
	iconDetails   = icon(`<path d="M6.5 4.5h7M6.5 8h7M6.5 11.5h7M3 4.5h.01M3 8h.01M3 11.5h.01"/>`)
	iconStopwatch = icon(`<circle cx="8" cy="9" r="4.9"/><path d="M6.4 1.8h3.2M8 6.4V9M12.2 3.9l.9.9"/>`)
	iconCreated   = icon(`<rect x="2.5" y="3.5" width="11" height="10" rx="1.6"/><path d="M5.5 2v2.8M10.5 2v2.8M8 6.8v4M6 8.8h4"/>`)
	iconPartRing  = icon(`<path d="M8 2.4A5.6 5.6 0 1 1 2.4 8"/>`)
)

// The icons of the figures on a card. They repeat on every card beside small
// text, so their strokes are as thin as its letters, and their rings and boxes
// are of one size. The icons of the menu keep the strokes of the rows around them.
var (
	fineStopwatch = fineIcon(`<circle cx="8" cy="8.8" r="5"/><path d="M6.6 1.6h2.8M8 6.2v2.6M12.2 3.8l.8.8"/>`)
	fineHistory   = fineIcon(`<path d="M3.1 6A5.3 5.3 0 1 1 3.4 10.6M2.8 3.2V6h2.8M8 5.2V8l2 1.3"/>`)
	fineCreated   = fineIcon(`<rect x="2.9" y="3.5" width="10.2" height="9.8" rx="1.7"/><path d="M5.6 2.2v2.4M10.4 2.2v2.4M8 6.7v3.8M6.1 8.6h3.8"/>`)
	fineChat      = fineIcon(`<path d="M2.9 4.7a1.6 1.6 0 0 1 1.6-1.6h7a1.6 1.6 0 0 1 1.6 1.6v4.8a1.6 1.6 0 0 1-1.6 1.6h-4l-3 2.3v-2.3a1.6 1.6 0 0 1-1.6-1.6z"/>`)
)

// fineIcon is an icon whose strokes match the letters of a caption.
func fineIcon(shapes string) *ui.SVG { return icon(`<g stroke-width="1.2">` + shapes + `</g>`) }

// cardDetail is one detail: its flag, its name in gotato config, and its words and its
// icon in the menu. fine is its icon on a card, where that is another one.
type cardDetail struct {
	detail      sideDetail
	name, label string
	svg, fine   *ui.SVG
}

// cardDetails are the details in the order that the menu offers them and the
// preferences name them.
var cardDetails = []cardDetail{
	{showStatus, "status", "Run status", iconNow, nil},
	{showElapsed, "running", "Running for", iconStopwatch, fineStopwatch},
	{showUpdated, "updated", "Last updated", iconHistory, fineHistory},
	{showCreated, "created", "Created", iconCreated, fineCreated},
	{showExchanges, "exchanges", "Exchanges", iconChat, fineChat},
	{showContext, "context", "Context", iconPartRing, nil},
}

// kind is what is known of a detail, and nothing of a set that is not one detail.
func (d sideDetail) kind() cardDetail {
	i := slices.IndexFunc(cardDetails, func(k cardDetail) bool { return k.detail == d })
	if i < 0 {
		return cardDetail{}
	}
	return cardDetails[i]
}

// icon is the icon of one detail on a card, and nil for a set that is not one.
func (d sideDetail) icon() *ui.SVG {
	k := d.kind()
	return cmp.Or(k.fine, k.svg)
}

// String writes the set as gotato config and the preferences do.
func (d sideDetail) String() string {
	var names []string
	for _, k := range cardDetails {
		if d&k.detail != 0 {
			names = append(names, k.name)
		}
	}
	if names == nil {
		return noDetails
	}
	return strings.Join(names, ",")
}

// words say in the panel how many details show, or which one.
func (d sideDetail) words() string {
	switch n := bits.OnesCount8(uint8(d)); n {
	case 0:
		return "None"
	case 1:
		return d.kind().label
	default:
		return fmt.Sprintf("%d selected", n)
	}
}

// detailsOf reads what String writes, the names in any order. It is false for a name
// that the window does not know.
func detailsOf(value string) (sideDetail, bool) {
	var d sideDetail
	if value == noDetails {
		return d, true
	}
	for name := range strings.SplitSeq(value, ",") {
		i := slices.IndexFunc(cardDetails, func(k cardDetail) bool { return k.name == name })
		if i < 0 {
			return 0, false
		}
		d |= cardDetails[i].detail
	}
	return d, true
}

// sideDetails are the details that the cards show: the usual ones when p names none
// that the window knows.
func (p Prefs) sideDetails() sideDetail {
	d, ok := detailsOf(p.SideDetails)
	// [FAILURE-CLASS] A name that only another build knows must not hide every detail.
	if !ok {
		return usualDetails
	}
	return d
}

// setDetails chooses the details that value names. It is false, and leaves p as it
// was, for a value that the window does not know.
func setDetails(p *Prefs, value string) bool {
	d, ok := detailsOf(value)
	if ok {
		p.SideDetails = d.String()
	}
	return ok
}

// detailsRow builds the row of the panel that chooses the details of a card. Its menu
// stands beside the panel: over or under the row, a low window has no room for it.
func (b *sidebar) detailsRow() {
	shown := func() sideDetail { return b.a.prefs.Get().sideDetails() }
	b.viewMenu(viewEntry{
		name: detailsSetting, icon: iconDetails, chevron: iconChevronRight,
		title:   func() string { return "Details" },
		chosen:  func() string { return shown().words() },
		changed: func() bool { return shown() != usualDetails },
		place:   ui.Placement{Side: ui.SideRight, Align: style.Start, Offset: panelPad + menuPlaceGap},
		fill: func(*ui.Signal[bool]) {
			for i, k := range cardDetails {
				row := b.detailChoice(k)
				if i == 0 {
					row.AutoFocus()
				}
			}
		},
	})
}

// detailChoice builds one detail of the menu. A click turns it and is kept at once,
// and the menu stays open for the next.
func (b *sidebar) detailChoice(k cardDetail) ui.Element {
	prefs := b.a.prefs
	on := func() bool { return prefs.Get().sideDetails()&k.detail != 0 }
	return menuRowOf(k.name, func() {
		iconIn(k.svg, colors.text2, iconSize)
		menuLabel(k.label)
		ui.Show(on, func() { iconIn(iconCheck, colors.text2, iconSize) })
	}).Role(ui.RoleMenuItemCheckBox).Label(k.label).Checked(on).OnClick(func() {
		// What the person sees decides, since the file may already have it otherwise.
		want := !ui.Untrack(on)
		prefs.change(func(p *Prefs) {
			next := p.sideDetails() &^ k.detail
			if want {
				next |= k.detail
			}
			p.SideDetails = next.String()
		})
	})
}
