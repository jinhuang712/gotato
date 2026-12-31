package window

import (
	"cmp"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The sizes of the files in the composer and in a message, in points.
const (
	// nameWait avoids flashing a loading label on fast file reads.
	nameWait          = 400 * time.Millisecond
	tileHeight        = 34
	tileNameWidth     = 150
	tilePreviewWidth  = 32
	tilePreviewHeight = 23
	shotAlone         = 200
	shotHeight        = 132
	radiusShot        = 12
)

// The icons of a file with no picture, and of handing one over.
var (
	iconFile   = icon(`<path d="M9 2.5H5A1.5 1.5 0 0 0 3.5 4v8A1.5 1.5 0 0 0 5 13.5h6a1.5 1.5 0 0 0 1.5-1.5V6z"/><path d="M9 2.5V6h3.5"/>`)
	iconAttach = icon(`<path d="M8 3v10M3 8h10"/>`)
)

// tileMotion is how a file comes into the composer, as if laid down on it,
// and how it leaves. The files beside one that left close the gap.
var tileMotion = s.Of(
	s.Enter(s.Opacity(0), s.Scale(tileFrom)),
	s.Exit(s.Opacity(0), s.Scale(tileTo)),
	ui.Animate(&ui.Transition{Animation: foldMotion, Opacity: true, Pose: true, Position: true, ExitDuration: tileLeaves}),
)

// tileFrom is the size a tile comes from, over the composer, tileTo the size
// it leaves at, and tileLeaves how long it takes to. tileOver is the room
// around the tiles that one larger than its place shows in.
const (
	tileFrom   = 1.1
	tileTo     = 0.86
	tileLeaves = 120 * time.Millisecond
	tileOver   = 4
)

// handedStrip builds what the next message carries, over its text: one small tile for
// the comments on lines of files and one for each file, in a row that scrolls when it
// is too long. The row opens and closes the composer as the first tile comes, also over
// the window in a drag, and the last one leaves. It stays made while it is closed, since
// a tile moves only in a row that showed before it.
func (h *handing) handedStrip() {
	h.tiles = make(map[string]ui.Element)
	// Most edits change no file, so the names are made again only when one does.
	files := ui.NewMemoFunc(func() []handed { return namedIn(h.draft.Get(), h.files.Get()) }, sameFiles)
	names := ui.NewMemoFunc(func() map[string]string { return tileNames(files.Get()) }, nil)

	undoable := func() bool { return h.draft.tray.Get().removed != "" }
	// The next edit belongs to the native editor's undo history.
	ui.Watch(h.draft.words.Get, func(_, _ string) {
		if tray := h.draft.tray.Peek(); tray.removed != "" {
			h.draft.tray.Set(attachmentTray{marks: tray.marks})
		}
	})
	open := ui.AnimateTo(func() float32 {
		if len(files.Get()) == 0 && len(h.draft.comments()) == 0 && !undoable() && !h.over.Get() {
			return 0
		}
		return 1
	}, foldMotion)
	ui.Row().Key("handed").Style(s.Align(s.Start), s.Gap(gapTight), s.Margin(-tileOver, 0, 0, 0), s.Padding(tileOver, padControl, 0, padControl), s.Overflow(s.ScrollX), s.NoShrink(true),
		s.Height(func() float32 { return tileOver + open.Get()*(tileHeight+gapLoose) })).Children(func() {
		h.commentsTile()
		ui.For(files.Get, handed.tileKey, func(f handed) { h.tile(f, names) })
		h.dropSlot()
		ui.Show(undoable, func() {
			textButton("undo-remove", "Undo", nil, nil).OnClick(h.draft.undoRemoval)
		})
	})
}

// tile keeps the name, preview and removal action visible at the same time.
// The name can change without rebuilding the tile or losing focus.
func (h *handing) tile(f handed, names ui.Reader[map[string]string]) {
	name := f.displayName()
	shown := ui.NewMemo(func() string {
		// Keep the last name while the removed tile fades out.
		name = cmp.Or(names.Get()[f.tileKey()], name)
		return name
	})
	row := ui.Row().Key("tile-"+f.Label).Style(s.NoShrink(true), tileMotion, s.Height(tileHeight), s.Radius(radiusControl), s.Background(colors.fill), s.Hover(s.Background(colors.fill2))).
		OnPointerMove(func(_, _ float32) { h.lit.Set(f.Label) }).
		OnHover(func(in bool) {
			if !in && h.lit.Peek() == f.Label {
				h.lit.Set("")
			}
		})
	row.Children(func() {
		open := h.opens(f, shown.Get).TooltipTruncated()
		h.tiles[f.Label] = open
		ui.OnCleanup(func() {
			if h.tiles[f.Label] == open {
				delete(h.tiles, f.Label)
			}
		})
		open.Style(s.Height(tileHeight), s.Radius(radiusControl)).Children(func() {
			ui.Row().Style(s.Gap(gapTight), s.Padding(0, 0, 0, gapTight)).Children(func() {
				if f.Kind() == contract.AttachedImage {
					picture := h.thumbs.of(f)
					ui.Box().Style(s.Width(tilePreviewWidth), s.Height(tilePreviewHeight), s.Overflow(s.Clip), s.Radius(tileOver), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Show(func() bool { return picture.Get() != nil }, func() {
							ui.Image(picture).Fit(ui.Cover).Style(filling)
						}, func() { fileIcon(f) })
					})
				} else {
					fileIcon(f)
				}
				ui.Text(shown).Style(s.SingleLine(true), s.FontSize(sizeUI), s.FontWeight(weightMedium), s.TextColor(colors.text), s.MaxWidth(tileNameWidth)).TruncateMiddle()
			})
		})
		iconButtonOf("unhand-"+f.Label, iconClose, "Remove "+f.Plain(), tileHeight, iconSmall).OnClick(func() { h.unhand(f.Label) })
	})
}

func (f handed) displayName() string {
	switch {
	case f.shownName != "":
		return f.shownName
	case f.name() == "pasted":
		return f.Plain()
	}
	return f.name()
}

func fileIcon(f handed) { iconIn(referenceIcon(f), colors.text2, iconSize) }

// opens previews a file on a click, including a paste with no path yet. shown
// is the name it goes by, which the label says after its number.
func (h *handing) opens(f handed, shown func() string) ui.Element {
	spoken := func() string {
		if name := shown(); name != f.Plain() {
			return f.Plain() + ", " + name
		}
		return f.Plain() + ", " + f.name()
	}
	b := ui.ButtonBase().Label(spoken).Style(s.Overflow(s.Clip))
	if f.Path != "" {
		h.opener.pathMenu(b, f.Path)
	}
	return b.OnClick(func() { h.preview(f, lineRange{}) })
}

// filling lays an element over the whole of its parent.
var filling = s.Of(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(s.Fill))
