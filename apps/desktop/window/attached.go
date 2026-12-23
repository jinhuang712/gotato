package window

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The sizes of the files in the composer and in a message, in points.
const (
	// tileSize is the side of a file in the composer, and tileGap the room
	// between two.
	tileSize = 64
	tileGap  = 8
	// tilePad is the room inside a tile that shows a name.
	tilePad = 7
	// tileClose is the size of the button that takes a file out, and
	// tileCloseIcon that of its icon.
	tileClose     = 20
	tileCloseIcon = 12
	// tileInset is the room between a tile's edge and what lies on it.
	tileInset = 4
	// badgeSize is the height of a file's number, and the least its width is.
	badgeSize = 16
	sizeBadge = 10.5
	sizeTile  = 10.5
	tileLine  = 1.2
	// shotAlone is the height of an image that is a message's only file, and
	// shotHeight that of each of several.
	shotAlone  = 200
	shotHeight = 132
	radiusShot = 12
	// shotNarrow and shotWide are the least and the most an image's width is
	// to its height: one of another shape is cut, at its end.
	shotNarrow = 0.5
	shotWide   = 2.4
	// pageShape is a page's width to its height, and pageName the height of
	// the line with its name.
	pageShape = 0.72
	pageName  = 26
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

// handedStrip builds the files the next message carries, over its text: one
// small tile each, in a row that scrolls when it is too long. The row opens
// and closes the composer as the first file comes and the last one leaves. It
// stays made while it is closed, since a tile moves only in a row that showed
// before it.
func (h *handing) handedStrip() {
	files := ui.NewMemoFunc(func() []handed { return namedIn(h.a.draft.Get(), h.files.Get()) }, nil)
	several := func() bool { return len(files.Get()) > 1 }
	open := ui.AnimateTo(func() float32 {
		if len(files.Get()) == 0 {
			return 0
		}
		return 1
	}, foldMotion)
	ui.Row().Key("handed").Style(s.Align(s.Start), s.Gap(tileGap), s.Margin(-tileOver, 0, 0, 0), s.Padding(tileOver, padControl, 0, padControl), s.Overflow(s.ScrollX), s.NoShrink(true),
		s.Height(func() float32 { return tileOver + open.Get()*(tileSize+gapLoose) })).Children(func() {
		ui.For(files.Get, func(f handed) string { return f.Label }, func(f handed) { h.tile(f, several) })
	})
}

// tile builds one file of the composer, with the button that takes it out.
// It shows its number while there are several, to tell which chip is which.
// A pointer that moves on it lights its chip; one at rest, under which the tile
// slid, points at nothing.
func (h *handing) tile(f handed, several func() bool) {
	ui.Box().Key("tile-"+f.Label).Group().Style(s.NoShrink(true), tileMotion).
		OnPointerMove(func(_, _ float32) { h.lit.Set(f.Label) }).
		OnHover(func(in bool) {
			if !in && h.lit.Peek() == f.Label {
				h.lit.Set("")
			}
		}).Children(func() {
		h.opens(f).Style(s.Width(tileSize), s.Height(tileSize), s.Radius(radiusControl)).Children(func() {
			picture := h.a.thumbs.of(f)
			ui.Show(func() bool { return picture.Get() != nil }, func() {
				h.picture(picture, radiusControl)
				ui.Show(several, func() { h.badge(f) })
			}, func() { h.namedTile(f, several) })
		})
		ui.ButtonBase().Key("unhand-"+f.Label).Label("Remove "+f.Plain()).
			Style(s.Position(s.Absolute), s.Top(tileInset), s.Right(tileInset), s.Width(tileClose), s.Height(tileClose), s.Radius(tileClose/2),
				s.Align(s.Center), s.Justify(s.Center), s.Background(onPicture), s.TextColor(onPictureText),
				s.Opacity(0), s.GroupHover(s.Opacity(1)), s.GroupFocusWithin(s.Opacity(1))).
			Children(func() { ui.Icon(iconClose).Style(s.Width(tileCloseIcon), s.Height(tileCloseIcon)) }).
			OnClick(func() { h.unhand(f.Label) })
	})
}

// namedTile fills a tile with the file's name, for a file with no picture. One
// whose picture is being made shows its ground alone at first, since most
// pictures are there before a name could be read.
func (h *handing) namedTile(f handed, several func() bool) {
	named := ui.NewAnimated(1, ui.Animation{Duration: fadeTime, Delay: nameWait, NonMotion: true})
	if h.a.thumbs.pictured(f) {
		named.Jump(0)
		named.Set(1)
	}
	ui.Box().Style(filling, s.Background(h.a.look.fill2))
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(tilePad), s.Align(s.Start), ui.LiveOpacity(named)).Children(func() {
		ui.Row().Style(s.Gap(tileInset), s.TextColor(h.a.look.text2)).Children(func() {
			h.fileIcon(f)
			ui.Show(several, func() { h.numberOf(f) })
		})
		ui.Spacer()
		ui.Text(f.name()).Style(s.FontSize(sizeTile), s.LineHeight(tileLine), s.MaxLines(2), s.TextColor(h.a.look.text))
	})
}

// nameWait is how long a tile waits for a picture before it shows the name.
const nameWait = 400 * time.Millisecond

// fileIcon builds the icon of a file with no picture.
func (h *handing) fileIcon(f handed) {
	mark := iconFile
	if strings.HasPrefix(f.Label, contract.AttachedFolder) {
		mark = iconFolder
	}
	ui.Icon(mark).Style(s.Width(iconSize), s.Height(iconSize), s.NoShrink(true))
}

// numberOf builds a file's number, the one its chip in the text has, unless
// the file is alone.
func (h *handing) numberOf(f handed) {
	if f.alone {
		return
	}
	ui.Text(f.number()).Style(s.FontSize(sizeBadge), s.FontWeight(s.Weight(weightMedium)), s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true))
}

// opens builds the button that a file shows as. A press opens an image or a
// document in the app the system picks for it, and shows any other file in
// Finder; a right click offers its path.
func (h *handing) opens(f handed) ui.Element {
	b := ui.ButtonBase().Label(f.Plain() + ", " + f.name()).Tooltip(f.name()).Style(s.Overflow(s.Clip))
	if f.Path == "" {
		return b
	}
	h.a.pathMenu(b, f.Path)
	return b.OnClick(func() { h.openFile(f) })
}

// openFile opens a file the person handed over.
func (h *handing) openFile(f handed) {
	open := h.a.cfg.Reveal
	// [SECURITY] opening a script or an app would run it, so only what the system shows is opened.
	if h.a.thumbs.pictured(f) {
		open = h.a.cfg.OpenPath
	}
	if open != nil && f.Path != "" {
		open(f.Path)
	}
}

// picture fills its parent, rounded by radius, with a file's picture, cut at
// its end when its shape is another. A hairline over it keeps a white page
// apart from a white window.
func (h *handing) picture(of *ui.Signal[ui.ImageSource], radius float32) {
	ui.Image(of).Fit(ui.Cover).ObjectPosition(0, 0).Style(filling, pictureMotion)
	ui.Box().Style(filling, s.ZIndex(1), s.Radius(radius), s.Shadow(s.BoxShadow{Spread: hairline, Color: h.a.look.line2, Inset: true}))
}

// pictureMotion fades in a picture that was made after its place showed.
var pictureMotion = s.Of(s.Enter(s.Opacity(0)), ui.Animate(&ui.Transition{Animation: fadeMotion, Opacity: true}))

// filling lays an element over the whole of its parent.
var filling = s.Of(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(s.Fill))

// badge puts a file's number on its picture, unless the file is alone.
func (h *handing) badge(f handed) {
	if f.alone {
		return
	}
	ui.Row().Style(s.Position(s.Absolute), s.Left(tileInset), s.Bottom(tileInset), s.Height(badgeSize), s.MinWidth(badgeSize), s.Padding(0, tileInset),
		s.Radius(badgeSize/2), s.Justify(s.Center), s.Background(onPicture), s.TextColor(onPictureText)).Children(func() { h.numberOf(f) })
}
