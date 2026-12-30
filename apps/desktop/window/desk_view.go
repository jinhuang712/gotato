package window

import (
	"path/filepath"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of the page of the files, in points.
const (
	// deskColumns is how wide the page is for the files to stand beside the open one,
	// and deskSide their width there.
	deskColumns = 760
	deskSide    = 236
	// pairLeast and marginLeast are how wide the code is for two columns, and for
	// comments beside it.
	pairLeast   = 640
	marginLeast = 620
	// deskBar is the height of the line of controls over the code, and wayPad the room
	// beside the icon and the name of one of them.
	deskBar = 44
	wayPad  = 10
	// footTall is the height of the button that leads to the conversation, and deskFoot
	// the room under it.
	footTall = controlHeight + gapTight
	deskFoot = 14
)

var (
	iconCompare = icon(`<circle cx="4" cy="3.5" r="1.7"/><circle cx="4" cy="12.5" r="1.7"/><circle cx="12" cy="3.5" r="1.7"/><path d="M4 5.2v5.6M12 5.2V7c0 3-2 5.5-6.3 5.5"/>`)
	iconTree    = icon(`<path d="M2.8 3.2h4M4.8 3.2v8.6h2.7M4.8 7.6h2.7"/><path d="M10 7.6h3.2M10 11.8h3.2"/>`)
	iconLaidOut = icon(`<rect x="2.8" y="2.3" width="10.4" height="11.4" rx="2.2"/><path d="M5.6 5.4h2.6M5.6 8h4.8M5.6 10.6h4.8"/>`)
	iconWayCode = icon(`<path d="M5.4 4.4 2 8l3.4 3.6M10.6 4.4 14 8l-3.4 3.6"/>`)
	iconInline  = icon(`<rect x="2.8" y="2.3" width="10.4" height="11.4" rx="2.2"/><path d="M8 4.6v3M6.5 6.1h3M6.5 10.8h3"/>`)
	iconPair    = icon(`<rect x="1.8" y="3" width="12.4" height="10" rx="2.2"/><path d="M8 3v10M4 8h1.8M10.2 8H12M11.1 7.1v1.8"/>`)
	iconOne     = icon(`<path d="M9 2.3H5.2a1.5 1.5 0 0 0-1.5 1.5v8.4a1.5 1.5 0 0 0 1.5 1.5h5.6a1.5 1.5 0 0 0 1.5-1.5V5.6zM9 2.3v3.3h3.3"/>`)
	iconAll     = icon(`<rect x="5.2" y="5.2" width="8.3" height="8.3" rx="1.8"/><path d="M10.8 5.2V4a1.5 1.5 0 0 0-1.5-1.5H4A1.5 1.5 0 0 0 2.5 4v5.3a1.5 1.5 0 0 0 1.5 1.5h1.2"/>`)
	iconUnder   = icon(`<path d="M2.5 3.6h11"/><rect x="4.8" y="6.6" width="8.7" height="6.4" rx="1.7"/><path d="M2.5 6.6v3.2h2.3"/>`)
	iconAside   = icon(`<path d="M2.2 3.6h4.4M2.2 8h4.4M2.2 12.4h4.4"/><rect x="9.2" y="4.2" width="4.8" height="7.6" rx="1.6"/>`)
)

// deskWay is one choice of a control over the code.
type deskWay struct {
	name string
	mark *ui.SVG
	// off says that the choice is not to be had now, nil for one that always is.
	off func() bool
}

// tip is the name of the choice, and nothing while named says that the name shows.
func (w deskWay) tip(named func() bool) func() string {
	return func() string {
		if named() {
			return ""
		}
		return w.name
	}
}

// page builds the page: the files, the controls, and what is open.
func (d *fileDesk) page() {
	d.follow()
	box := ui.Column().Style(s.Grow(1), s.MinHeight(0))
	d.size = box.Size()
	box.Children(func() {
		d.controls()
		ui.Box().Style(s.Height(1), s.NoShrink(true), s.Background(colors.line))
		ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
			ui.Show(d.sideShown, func() {
				ui.Column().Key("files").Style(s.NoShrink(true), s.MinHeight(0), s.Dynamic(func() s.Attr {
					if d.wide() {
						return s.Width(deskSide)
					}
					return s.Width(s.Fill)
				})).Children(d.side)
				ui.Show(d.wide, func() { ui.Box().Style(s.Width(1), s.NoShrink(true), s.Background(colors.line)) })
			})
			file := ui.Column().Key("open-file").Hidden(func() bool { return d.picking.Get() && !d.wide() })
			file.Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(0)).Children(func() { ui.DynamicOn(d.shown, d.open) })
		})
		d.toConversation()
	})
}

// wide reports whether the files have room beside the open one.
func (d *fileDesk) wide() bool { return !under(d.size.Get().Width, deskColumns) }

// sideShown reports whether the files show.
func (d *fileDesk) sideShown() bool {
	if d.wide() {
		return d.look.listed.Get()
	}
	return d.picking.Get()
}

// codeWidth is how wide the open file is, 0 before the page is measured.
func (d *fileDesk) codeWidth() float32 {
	width := d.size.Get().Width
	if d.wide() && d.look.listed.Get() {
		width -= deskSide + 1
	}
	return max(width, 0)
}

func (d *fileDesk) pairFits() bool   { return d.size == nil || !under(d.codeWidth(), pairLeast) }
func (d *fileDesk) marginFits() bool { return d.size == nil || !under(d.codeWidth(), marginLeast) }

// dismiss closes what Escape closes before the page: a comment being written, and
// then the files that stand in the place of the open one.
func (d *fileDesk) dismiss() bool {
	switch {
	case d.notes.on.Peek() != lineSpot{}:
		d.notes.close()
	case d.picking.Peek():
		d.picking.Set(false)
	default:
		return false
	}
	return true
}

// open builds what stands beside the files.
func (d *fileDesk) open(shown deskShown) {
	d.list = nil
	switch {
	case shown.path == "" && !shown.all:
		ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center)).Children(func() { hint("Pick a file to read it") })
	case shown.way == wayCode:
		d.code(shown)
	default:
		d.changes(shown)
	}
}

// code builds the open file as it is on disk, with the lines that the conversation
// changed marked. What is no text shows as it does from a message.
func (d *fileDesk) code(shown deskShown) {
	file := handed{Path: shown.path}
	view := d.a.newFileView(&fileTarget{handed: file, line: d.seek.no})
	view.source = d.source
	view.lines = &codeList{wraps: shown.wraps, notes: d.notes, place: d.placeOf(shown)}
	if view.kind == filePDF {
		view.place = view.lines.place
	}
	view.marked = func() map[int]bool { return d.texts.Get()[shown.path].markedLines() }
	d.seek = lineSpot{}
	d.file.Set(view)
	ui.OnCleanup(func() {
		if d.file.Peek() == view {
			d.file.Set(nil)
		}
	})
	view.page()
}

// changes builds what changed in the open file, or in every one.
func (d *fileDesk) changes(shown deskShown) {
	rows := ui.NewMemoFunc(func() []deskRow { return d.comparison(shown) }, nil)
	d.list = &codeList{rows: rows.Get, wraps: shown.wraps || shown.way == wayPair, pairs: shown.way == wayPair, notes: d.notes, place: d.placeOf(shown), head: d.fileLine, sticky: shown.all, seek: d.seek}
	d.seek = lineSpot{}
	d.list.build()
}

// heading names the open file in the header, with what was done to it.
func (d *fileDesk) heading(title func()) {
	ui.DynamicOn(func() string {
		if d.allShown() {
			return ""
		}
		return d.path.Get()
	}, func(path string) {
		if path == "" {
			title()
			return
		}
		d.fileLine(path)
	})
}

// fileLine names a file: its icon, its name, its folder and the lines that changed.
func (d *fileDesk) fileLine(path string) {
	file := handed{Path: path}
	iconIn(referenceIcon(file), colors.text2, iconSize)
	ui.Text(filepath.Base(path)).Tooltip(d.a.short(path)).Style(s.FontSize(headingSize), s.FontWeight(weightBold), s.SingleLine(true), s.MinWidth(0)).TruncateMiddle()
	label(d.a.files.folderOf(path)).Style(s.MinWidth(0), s.Shrink(folderYields)).TruncateMiddle()
	ui.DynamicOn(func() changeCount { f, _ := d.change(path); return linesOf(f) }, func(lines changeCount) {
		ui.Row().Style(s.Gap(gapTight), s.NoShrink(true)).Children(func() {
			addedTotal(lines)
			removedTotal(lines)
		})
	})
}

// previewButton builds what the header offers for the open file: what it does for any
// file, and the comparison with HEAD, which holds what changed outside the conversation
// too.
func (d *fileDesk) previewButton() {
	ui.DynamicOn(d.file.Get, func(view *fileView) {
		// The controls have the two ways to look at a page of Markdown.
		if view != nil && view.kind != fileMarkdown {
			view.previewButton()
		}
	})
	ui.DynamicOn(d.path.Get, func(path string) {
		if path == "" || !ui.Untrack(d.written) || reviewPath(d.root(path), path) == "" {
			return
		}
		ui.Show(d.head.Get, func() {
			textButton("session-edits", "Session edits", iconChevronBack, nil).Label("Session edits").OnClick(func() { d.head.Set(false) })
		}, func() {
			textButton("compare-head", "Compare with HEAD", iconCompare, nil).Label("Compare with HEAD").
				Tooltip("Includes changes outside this session").OnClick(func() {
				d.head.Set(true)
				d.atCode.Set(false)
				if d.look.way.Peek() == wayCode {
					d.look.way.Set(wayInline)
				}
			})
		})
	})
}

// deskControl is a control over the code: what it says to a screen reader, its
// choices, the one that shows now and what a press on another does.
type deskControl struct {
	key, label string
	ways       []deskWay
	now        func() int
	choose     func(way int)
}

// deskControls are the controls over the code: how the file shows, whether every
// changed file does, and where comments stand.
func (d *fileDesk) deskControls() []deskControl {
	code := func() bool { return d.way() == wayCode }
	flag := func(on func() bool) func() int {
		return func() int {
			if on() {
				return 1
			}
			return 0
		}
	}
	way := deskControl{"way", "How the file shows", []deskWay{
		{"Code", iconWayCode, nil},
		{"Inline", iconInline, func() bool { return !d.compares() }},
		{"Side by side", iconPair, func() bool { return !d.compares() || !d.pairFits() }},
	}, d.way, d.chooseWay}
	if ui.Untrack(d.marked) {
		way = d.withPreview(way)
	}
	return []deskControl{
		way,
		{"all", "Which changes show", []deskWay{{"One file", iconOne, code}, {"All files", iconAll, code}}, flag(d.allShown), d.look.all.Set},
		{"margin", "Where comments stand", []deskWay{
			{"Below line", iconUnder, d.laidOut},
			{"In margin", iconAside, func() bool { return d.laidOut() || !d.marginFits() }},
		}, flag(d.notes.margin), d.look.margin.Set},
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
	bar := ui.Row().Style(s.Height(deskBar), s.NoShrink(true), s.Padding(0, inspectionPad/2, gapTight, inspectionPad-gapTight), s.Gap(gapLoose+gapTight))
	size := bar.Size()
	bar.Children(func() {
		iconButton("toggle-files", iconTree, "Toggle files").OnClick(d.toggleSide)
		ui.Show(d.written, func() {
			ui.DynamicOn(d.marked, func(bool) { d.controlsIn(size) })
		}, func() { labelOf(d.facts) })
	})
}

// controlsIn builds the controls. As many of them as fit have the names of their choices,
// and the first keeps them the longest.
func (d *fileDesk) controlsIn(size ui.Reader[ui.Size]) {
	all := d.deskControls()
	total := float32(controlHeight + 2*inspectionPad)
	for _, of := range all {
		total += float32(len(of.ways))*(iconSize+2*wayPad) + gapLoose + gapTight
	}
	for _, of := range all {
		total += float32(len(of.ways)) * (wayWidth(of.ways) - iconSize - 2*wayPad)
		needs := total
		of.build(func() bool { return !under(size.Get().Width, needs) })
	}
}

// facts says how much there is of an open file that is no text.
func (d *fileDesk) facts() string {
	if view := d.file.Get(); view != nil {
		return view.facts()
	}
	return ""
}

// wayWidth is how wide each choice of a control is with its name.
func wayWidth(ways []deskWay) float32 {
	wide := float32(0)
	for _, w := range ways {
		wide = max(wide, textWidth(w.name, sizeCaption))
	}
	return iconSize + gapTight + wide + 2*wayPad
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
	seg := segmentFrame(chosen)
	seg.Group.Key("desk-"+of.key).Label(of.label).Style(s.NoShrink(true), s.Width(func() s.Length {
		each := float32(iconSize + 2*wayPad)
		if named() {
			each = wayWidth(of.ways)
		}
		return s.Px(each*float32(len(of.ways)) + 2*segmentInset)
	})).Children(func() {
		for i, w := range of.ways {
			way := seg.Segment()
			segmentOf(way, "desk-"+of.key, func() bool { return chosen.Get() == i }, func() {
				ui.Row().Style(s.Gap(gapTight), s.Align(s.Center)).Children(func() {
					iconMark(w.mark)()
					ui.Show(named, func() { ui.Text(w.name).Style(s.SingleLine(true)) })
				})
			})
			way.Label(w.name).Tooltip(w.tip(named))
			if w.off != nil {
				way.Disabled(w.off).Style(s.Disabled(s.Opacity(alphaMuted)))
			}
		}
	})
}

// toggleSide shows or hides the files.
func (d *fileDesk) toggleSide() {
	choice := d.look.listed
	if !ui.Untrack(d.wide) {
		choice = d.picking
	}
	choice.Set(!choice.Peek())
}

// toConversation builds the button that leads from the comments to the message they
// go with, while the page covers the conversation.
func (d *fileDesk) toConversation() {
	ui.Show(func() bool { return len(d.a.draft.comments()) > 0 && !d.a.edge.beside() }, func() {
		words := func() string { return plural(len(d.a.draft.comments()), "comment") + " · Write to the Agent" }
		b := ui.ButtonBase().Key("to-conversation").Label(words).Style(s.AlignSelf(s.Center), s.Height(footTall), s.Margin(-(footTall+deskFoot), 0, deskFoot, 0),
			s.Padding(0, pillPad+gapTight), s.Gap(gapTight), s.TextColor(colors.onSolid), s.FontSize(sizeUI), pillMotion)
		floating(b, footTall/2).Style(s.Background(colors.solid)).OnClick(func() {
			d.a.edge.reveal(d.a.draft.focus)
		}).Children(func() {
			iconIn(iconComment, colors.onSolid, iconSize)
			ui.Text(words).Style(s.SingleLine(true), s.FontWeight(weightMedium))
		})
	})
}
