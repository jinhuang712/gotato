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
	// footTall is the height of the button that leads to the conversation, and deskFoot
	// the room under it.
	footTall = controlHeight + gapTight
	deskFoot = 14
)

var (
	iconCompare = icon(`<circle cx="4" cy="3.5" r="1.7"/><circle cx="4" cy="12.5" r="1.7"/><circle cx="12" cy="3.5" r="1.7"/><path d="M4 5.2v5.6M12 5.2V7c0 3-2 5.5-6.3 5.5"/>`)
	iconTree    = icon(`<path d="M2.8 3.2h4M4.8 3.2v8.6h2.7M4.8 7.6h2.7"/><path d="M10 7.6h3.2M10 11.8h3.2"/>`)
)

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

// dismiss closes what Escape closes before the page: a comment being written, then the
// find field, and then the files that stand in the place of the open one.
func (d *fileDesk) dismiss() bool {
	switch {
	case d.notes.on.Peek() != lineSpot{}:
		d.notes.close()
	case d.find.dismiss():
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
	view := d.a.newFileView(&fileTarget{handed: file, lines: d.named})
	view.source = d.source
	view.lines = &codeList{wraps: shown.wraps, notes: d.notes, place: d.placeOf(shown), find: &d.find.finder}
	view.find = d.find
	if view.kind == filePDF {
		view.place = view.lines.place
	}
	view.marked = func() map[int]bool { return d.texts.Get()[shown.path].markedLines() }
	d.seek, d.named = lineSpot{}, lineRange{}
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
	d.list = &codeList{rows: rows.Get, wraps: shown.wraps || shown.way == wayPair, pairs: shown.way == wayPair, notes: d.notes, place: d.placeOf(shown), head: d.fileLine, sticky: shown.all, seek: d.seek,
		held: d.heldBy, unfold: d.unfoldAt, unfoldTo: d.unfoldTo, find: &d.find.finder}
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
