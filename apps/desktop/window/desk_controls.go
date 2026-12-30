package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// This file is the line of controls over the code.

const (
	// deskBar is the height of the line, and wayPad the room beside the icon and the
	// name of one choice.
	deskBar = 44
	wayPad  = 10
)

var (
	iconLaidOut = icon(`<rect x="2.8" y="2.3" width="10.4" height="11.4" rx="2.2"/><path d="M5.6 5.4h2.6M5.6 8h4.8M5.6 10.6h4.8"/>`)
	iconWayCode = icon(`<path d="M5.4 4.4 2 8l3.4 3.6M10.6 4.4 14 8l-3.4 3.6"/>`)
	iconInline  = icon(`<rect x="2.8" y="2.3" width="10.4" height="11.4" rx="2.2"/><path d="M8 4.6v3M6.5 6.1h3M6.5 10.8h3"/>`)
	iconPair    = icon(`<rect x="1.8" y="3" width="12.4" height="10" rx="2.2"/><path d="M8 3v10M4 8h1.8M10.2 8H12M11.1 7.1v1.8"/>`)
	iconOne     = icon(`<path d="M9 2.3H5.2a1.5 1.5 0 0 0-1.5 1.5v8.4a1.5 1.5 0 0 0 1.5 1.5h5.6a1.5 1.5 0 0 0 1.5-1.5V5.6zM9 2.3v3.3h3.3"/>`)
	iconAll     = icon(`<rect x="5.2" y="5.2" width="8.3" height="8.3" rx="1.8"/><path d="M10.8 5.2V4a1.5 1.5 0 0 0-1.5-1.5H4A1.5 1.5 0 0 0 2.5 4v5.3a1.5 1.5 0 0 0 1.5 1.5h1.2"/>`)
	iconUnder   = icon(`<path d="M2.5 3.6h11"/><rect x="4.8" y="6.6" width="8.7" height="6.4" rx="1.7"/><path d="M2.5 6.6v3.2h2.3"/>`)
	iconAside   = icon(`<path d="M2.2 3.6h4.4M2.2 8h4.4M2.2 12.4h4.4"/><rect x="9.2" y="4.2" width="4.8" height="7.6" rx="1.6"/>`)
)

// Why a choice is not to be had.
const (
	offUnchanged = "Nothing changed in this file"
	offNarrow    = "Needs a wider page"
)

// deskWay is one choice of a control over the code.
type deskWay struct {
	name string
	mark *ui.SVG
	// off says why the choice is not to be had now, "" for one that is. It is nil for
	// one that always is.
	off func() string
}

// tip is why the choice is not to be had, or its name where that does not show.
func (w deskWay) tip(named func() bool) func() string {
	return func() string {
		switch {
		case w.off != nil && w.off() != "":
			return w.off()
		case named():
			return ""
		}
		return w.name
	}
}

// asIcon and asName are how wide the choice is as its icon alone, and with its name.
func (w deskWay) asIcon() float32 { return iconSize + 2*wayPad }

func (w deskWay) asName() float32 {
	return w.asIcon() + gapTight + textWidth(w.name, sizeCaption)
}

// deskControl is a control over the code: what it says to a screen reader, its
// choices, the one that shows now and what a press on another does.
type deskControl struct {
	key, label string
	ways       []deskWay
	now        func() int
	choose     func(way int)
	// shown says that the control has something to choose now.
	shown func() bool
}

// width is how wide the control is with each of its choices so wide.
func (of deskControl) width(each func(deskWay) float32) float32 {
	wide := float32(2 * segmentInset)
	for _, w := range of.ways {
		wide += each(w)
	}
	return wide
}

// wayControl is how the open file shows.
func (d *fileDesk) wayControl() deskControl {
	way := deskControl{key: "way", label: "How the file shows", now: d.way, choose: d.chooseWay, ways: []deskWay{
		{"Code", iconWayCode, nil},
		{"Inline", iconInline, d.noChange},
		{"Side by side", iconPair, d.noPair},
	}}
	if ui.Untrack(d.marked) {
		way = d.withPreview(way)
	}
	return way
}

// noChange and noPair say why the changes of the open file do not show at all, or not in
// two columns.
func (d *fileDesk) noChange() string {
	if d.compares() {
		return ""
	}
	return offUnchanged
}

func (d *fileDesk) noPair() string {
	if why := d.noChange(); why != "" || d.pairFits() {
		return why
	}
	return offNarrow
}

// moreControls are the controls for some files alone: whether every changed file shows,
// where more than one changed, and where comments stand, once there is one.
func (d *fileDesk) moreControls() []deskControl {
	flag := func(on func() bool) func() int {
		return func() int {
			if on() {
				return 1
			}
			return 0
		}
	}
	return []deskControl{
		{
			key: "all", label: "Which changes show", now: flag(d.allShown), choose: d.look.all.Set,
			ways:  []deskWay{{"One file", iconOne, nil}, {"All files", iconAll, nil}},
			shown: func() bool { return d.way() != wayCode && len(d.a.files.changes.Get().files) > 1 },
		},
		{
			key: "margin", label: "Where comments stand", now: flag(d.notes.margin), choose: d.look.margin.Set,
			ways: []deskWay{{"Below line", iconUnder, nil}, {"In margin", iconAside, func() string {
				if d.marginFits() {
					return ""
				}
				return offNarrow
			}}},
			shown: func() bool { return !d.laidOut() && (len(d.a.draft.comments()) > 0 || d.notes.on.Get() != lineSpot{}) },
		},
	}
}

// withPreview puts the page of Markdown as it reads before the other ways. Only its own
// code takes its place, so the choice says nothing of how other files show.
func (d *fileDesk) withPreview(way deskControl) deskControl {
	way.ways = append([]deskWay{{"Preview", iconLaidOut, nil}}, way.ways...)
	way.now = func() int {
		if d.laidOut() {
			return 0
		}
		return d.way() + 1
	}
	way.choose = func(at int) {
		switch {
		case at == 0:
			d.source.Set(false)
			d.atCode.Set(true)
		case at-1 == wayCode && !ui.Untrack(d.compares):
			d.source.Set(true)
		default:
			d.chooseWay(at - 1)
		}
	}
	return way
}

// controls builds the line over the code: the button of the files, and the controls, or
// what there is to say of a file that is no text.
func (d *fileDesk) controls() {
	bar := ui.Row().Style(s.Height(deskBar), s.NoShrink(true), s.Padding(0, inspectionPad/2, gapTight, inspectionPad-gapTight), s.Gap(gapLoose))
	size := bar.Size()
	bar.Children(func() {
		iconButton("toggle-files", iconTree, "Toggle files").OnClick(d.toggleSide)
		ui.Show(d.written, func() {
			ui.DynamicOn(d.marked, func(bool) { d.controlsIn(size) })
		}, func() { labelOf(d.facts) })
	})
}

// controlsIn builds the controls. How the file shows has its names where there is room for
// them, and the others stand at the end as icons, so that they weigh less.
func (d *fileDesk) controlsIn(size ui.Reader[ui.Size]) {
	way, more := d.wayControl(), d.moreControls()
	needs := float32(controlHeight+2*inspectionPad) + way.width(deskWay.asName)
	for _, of := range more {
		needs += of.width(deskWay.asIcon) + gapLoose
	}
	way.build(func() bool { return !under(size.Get().Width, needs) })
	ui.Spacer()
	for _, of := range more {
		ui.Show(of.shown, func() { of.build(func() bool { return false }) })
	}
}

// facts says how much there is of an open file that is no text.
func (d *fileDesk) facts() string {
	if view := d.file.Get(); view != nil {
		return view.facts()
	}
	return ""
}

// build builds the control, each choice with its icon, and with its name while named
// says that there is room.
func (of deskControl) build(named func() bool) {
	chosen := ui.NewSignal(ui.Untrack(of.now))
	// [CONTRACT] a choice that yields to a narrow page is not the person's, who gets their own back with the room.
	ui.Watch(of.now, func(now, _ int) { chosen.Set(now) })
	ui.Watch(chosen.Get, func(way, _ int) {
		if way != ui.Untrack(of.now) {
			of.choose(way)
		}
	})
	each := func(w deskWay) float32 {
		if named() {
			return w.asName()
		}
		return w.asIcon()
	}
	seg := segmentFrame(chosen)
	seg.Group.Key("desk-"+of.key).Label(of.label).Style(s.NoShrink(true), s.Width(func() s.Length { return s.Px(of.width(each)) })).Children(func() {
		for i, w := range of.ways {
			way := seg.Segment()
			segmentOf(way, "desk-"+of.key, func() bool { return chosen.Get() == i }, func() {
				ui.Row().Style(s.Gap(gapTight), s.Align(s.Center)).Children(func() {
					iconMark(w.mark)()
					ui.Show(named, func() { ui.Text(w.name).Style(s.SingleLine(true)) })
				})
			})
			way.Label(w.name).Tooltip(w.tip(named)).Style(s.Grow(0), s.NoShrink(true), s.Width(func() s.Length { return s.Px(each(w)) }))
			if w.off != nil {
				way.Disabled(func() bool { return w.off() != "" }).Style(s.Disabled(s.Opacity(alphaMuted)))
			}
		}
	})
}
