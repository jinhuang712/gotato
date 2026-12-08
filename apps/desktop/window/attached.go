package window

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/timeline"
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

// alphaOnPicture is the opacity of the ground of what lies on a picture.
const alphaOnPicture = 0.78

// onPicture is the ground of what lies on a picture, which may be of any
// color, and onPictureText the text on it. paper and paperText are the line
// at the foot of a page. They are the same in both appearances, as the
// picture is.
var (
	onPicture     = s.Hex("#141415").Alpha(alphaOnPicture)
	onPictureText = s.Hex("#ffffff")
	paper         = s.Hex("#ffffff")
	paperText     = s.Hex("#1a1a1b")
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
func (a *App) handedStrip() {
	files := ui.NewMemoFunc(func() []handed { return namedIn(a.draft.Get(), a.handing.files.Get()) }, nil)
	several := func() bool { return len(files.Get()) > 1 }
	open := ui.AnimateTo(func() float32 {
		if len(files.Get()) == 0 {
			return 0
		}
		return 1
	}, foldMotion)
	ui.Row().Key("handed").Style(s.Align(s.Start), s.Gap(tileGap), s.Margin(-tileOver, 0, 0, 0), s.Padding(tileOver, padControl, 0, padControl), s.Overflow(s.ScrollX), s.NoShrink(true),
		s.Height(func() float32 { return tileOver + open.Get()*(tileSize+gapLoose) })).Children(func() {
		ui.For(files.Get, func(f handed) string { return f.Label }, func(f handed) { a.tile(f, several) })
	})
}

// tile builds one file of the composer, with the button that takes it out.
// It shows its number while there are several, to tell which chip is which.
// A pointer that moves on it lights its chip; one at rest, under which the tile
// slid, points at nothing.
func (a *App) tile(f handed, several func() bool) {
	ui.Box().Key("tile-"+f.Label).Group().Style(s.NoShrink(true), tileMotion).
		OnPointerMove(func(_, _ float32) { a.handing.lit.Set(f.Label) }).
		OnHover(func(in bool) {
			if !in && a.handing.lit.Peek() == f.Label {
				a.handing.lit.Set("")
			}
		}).Children(func() {
		a.opens(f).Style(s.Width(tileSize), s.Height(tileSize), s.Radius(radiusControl)).Children(func() {
			picture := a.thumb(f)
			ui.Show(func() bool { return picture.Get() != nil }, func() {
				a.picture(picture, radiusControl)
				ui.Show(several, func() { a.badge(f) })
			}, func() { a.namedTile(f, several) })
		})
		ui.ButtonBase().Key("unhand-"+f.Label).Label("Remove "+f.Plain()).
			Style(s.Position(s.Absolute), s.Top(tileInset), s.Right(tileInset), s.Width(tileClose), s.Height(tileClose), s.Radius(tileClose/2),
				s.Align(s.Center), s.Justify(s.Center), s.Background(onPicture), s.TextColor(onPictureText),
				s.Opacity(0), s.GroupHover(s.Opacity(1)), s.GroupFocusWithin(s.Opacity(1))).
			Children(func() { ui.Icon(iconClose).Style(s.Width(tileCloseIcon), s.Height(tileCloseIcon)) }).
			OnClick(func() { a.unhand(f.Label) })
	})
}

// namedTile fills a tile with the file's name, for a file with no picture. One
// whose picture is being made shows its ground alone at first, since most
// pictures are there before a name could be read.
func (a *App) namedTile(f handed, several func() bool) {
	named := ui.NewAnimated(1, ui.Animation{Duration: fadeTime, Delay: nameWait, NonMotion: true})
	if a.pictured(f) {
		named.Jump(0)
		named.Set(1)
	}
	ui.Box().Style(filling, s.Background(a.look.fill2))
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(tilePad), s.Align(s.Start), ui.LiveOpacity(named)).Children(func() {
		ui.Row().Style(s.Gap(tileInset), s.TextColor(a.look.text2)).Children(func() {
			a.fileIcon(f)
			ui.Show(several, func() { a.numberOf(f) })
		})
		ui.Spacer()
		ui.Text(f.name()).Style(s.FontSize(sizeTile), s.LineHeight(tileLine), s.MaxLines(2), s.TextColor(a.look.text))
	})
}

// nameWait is how long a tile waits for a picture before it shows the name.
const nameWait = 400 * time.Millisecond

// fileIcon builds the icon of a file with no picture.
func (a *App) fileIcon(f handed) {
	mark := iconFile
	if strings.HasPrefix(f.Label, contract.AttachedFolder) {
		mark = iconFolder
	}
	ui.Icon(mark).Style(s.Width(iconSize), s.Height(iconSize), s.NoShrink(true))
}

// numberOf builds a file's number, the one its chip in the text has, unless
// the file is alone.
func (a *App) numberOf(f handed) {
	if f.alone {
		return
	}
	ui.Text(f.number()).Style(s.FontSize(sizeBadge), s.FontWeight(s.Weight(weightMedium)), s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true))
}

// opens builds the button that a file shows as. A press opens an image or a
// document in the app the system picks for it, and shows any other file in
// Finder; a right click offers its path.
func (a *App) opens(f handed) ui.Element {
	b := ui.ButtonBase().Label(f.Plain() + ", " + f.name()).Tooltip(f.name()).Style(s.Overflow(s.Clip))
	if f.Path == "" {
		return b
	}
	a.pathMenu(b, f.Path)
	return b.OnClick(func() { a.openFile(f) })
}

// openFile opens a file the person handed over.
func (a *App) openFile(f handed) {
	open := a.cfg.Reveal
	// [SECURITY] opening a script or an app would run it, so only what the system shows is opened.
	if a.pictured(f) {
		open = a.cfg.OpenPath
	}
	if open != nil && f.Path != "" {
		open(f.Path)
	}
}

// picture fills its parent, rounded by radius, with a file's picture, cut at
// its end when its shape is another. A hairline over it keeps a white page
// apart from a white window.
func (a *App) picture(of *ui.Signal[ui.ImageSource], radius float32) {
	ui.Image(of).Fit(ui.Cover).ObjectPosition(0, 0).Style(filling, pictureMotion)
	ui.Box().Style(filling, s.ZIndex(1), s.Radius(radius), s.Shadow(s.BoxShadow{Spread: hairline, Color: a.look.line2, Inset: true}))
}

// pictureMotion fades in a picture that was made after its place showed.
var pictureMotion = s.Of(s.Enter(s.Opacity(0)), ui.Animate(&ui.Transition{Animation: fadeMotion, Opacity: true}))

// filling lays an element over the whole of its parent.
var filling = s.Of(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(s.Fill))

// badge puts a file's number on its picture, unless the file is alone.
func (a *App) badge(f handed) {
	if f.alone {
		return
	}
	ui.Row().Style(s.Position(s.Absolute), s.Left(tileInset), s.Bottom(tileInset), s.Height(badgeSize), s.MinWidth(badgeSize), s.Padding(0, tileInset),
		s.Radius(badgeSize/2), s.Justify(s.Center), s.Background(onPicture), s.TextColor(onPictureText)).Children(func() { a.numberOf(f) })
}

// dropHint says, while files are dragged over the window, that letting go
// attaches them: a small pill on the composer's upper edge and a thin ring
// around it. What the composer holds stays in view, and nothing moves.
func (a *App) dropHint() {
	ui.Show(a.handing.over, func() {
		ui.Box().Key("drop-ring").Style(filling, s.Radius(radiusComposer), s.Shadow(s.BoxShadow{Spread: dropRing, Color: a.look.muted, Inset: true}), dropMotion)
		ui.Row().Key("drop-hint").Style(s.Position(s.Absolute), s.Top(-dropPill/2), s.Left(0), s.Width(s.Fill), s.Justify(s.Center), pillUp).Children(func() {
			ui.Row().Style(s.Height(dropPill), s.Padding(0, dropPad), s.Radius(dropPill/2), s.Background(a.look.solid), s.TextColor(a.look.onSolid)).Children(func() {
				ui.Text("Drop to attach").Style(s.FontSize(sizeCaption), s.FontWeight(s.Weight(weightMedium)), s.SingleLine(true))
			})
		})
	})
}

// dropRing is the width of the ring around the composer while files are
// dragged over the window, dropPill the height of the pill on it, and dropPad
// the room at each end of the pill.
const (
	dropRing = 1
	dropPill = 22
	dropPad  = 10
)

// dropMotion is how the ring of the drop hint comes, and pillUp how its pill
// comes and goes, which rises a little onto the ring. The ring leaves at once:
// one on its way out would keep its height while a drop opens the composer.
var (
	dropMotion = s.Of(s.Enter(s.Opacity(0)), ui.Animate(&ui.Transition{Animation: fadeMotion, Opacity: true}))
	pillUp     = s.Of(s.Enter(s.Opacity(0), s.Y(dropRise)), s.Exit(s.Opacity(0), s.Y(dropRise)), ui.Animate(&ui.Transition{Animation: fadeMotion, Opacity: true, Pose: true}))
)

// dropRise is how far the pill rises, in points.
const dropRise = 4

// handedOf are the files of a message that was sent.
func handedOf(it *timeline.Item) []handed {
	out := make([]handed, len(it.Files))
	for i, f := range it.Files {
		out[i] = handed{Attachment: f, key: keyOf(f), alone: len(it.Files) == 1}
	}
	return out
}

// sentFiles builds the files of a message over its text.
func (a *App) sentFiles(files []handed) {
	if len(files) == 0 {
		return
	}
	ui.Row().Label("Attached files").Style(s.Wrap(true), s.Justify(s.End), s.Align(s.End), s.Gap(tileGap), s.MaxWidth(bubbleWidth), s.Padding(0, 0, gapTight, 0)).Children(func() {
		for _, f := range files {
			a.sentFile(f)
		}
	})
}

// sentFile builds one file of a message: an image in its own shape, a
// document as its first page, and any other file as a line.
func (a *App) sentFile(f handed) {
	height := float32(shotHeight)
	if f.alone {
		height = shotAlone
	}
	switch {
	case !a.pictured(f):
		a.fileLine(f)
	case strings.HasPrefix(f.Label, contract.AttachedImage):
		a.shot(f, height*shapeOf(f.Note), height, a.badge)
	default:
		a.shot(f, shotHeight*pageShape, shotHeight, a.pageFoot)
	}
}

// shot builds the picture of a sent file, with what over lays on it. Its size
// is known from the message, so nothing moves as the picture arrives.
func (a *App) shot(f handed, width, height float32, over func(handed)) {
	picture := a.thumb(f)
	a.opens(f).Key("shot-"+f.Label).Style(s.Width(min(width, bubbleWidth)), s.Height(height), s.Radius(radiusShot), s.Background(a.look.fill)).Children(func() {
		ui.Show(func() bool { return picture.Get() != nil }, func() { a.picture(picture, radiusShot) })
		over(f)
	})
}

// pageFoot puts a document's name at the foot of its first page.
func (a *App) pageFoot(f handed) {
	ui.Row().Style(s.Position(s.Absolute), s.Left(0), s.Bottom(0), s.Width(s.Fill), s.Height(pageName), s.Padding(0, gapLoose), s.Gap(tileInset), s.Background(paper), s.TextColor(paperText)).Children(func() {
		a.numberOf(f)
		ui.Text(f.name()).Style(s.FontSize(sizeBadge), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
	})
}

// fileLine builds a sent file with no picture: its icon, its name and its
// size.
func (a *App) fileLine(f handed) {
	a.opens(f).Key("shot-"+f.Label).Style(s.Height(controlHeight+gapLoose), s.Padding(0, blockPad), s.Radius(radiusShot), s.Background(a.look.fill2), s.MaxWidth(bubbleWidth)).Children(func() {
		ui.Row().Style(s.Gap(gapLoose), s.MinWidth(0), s.TextColor(a.look.text2)).Children(func() {
			a.fileIcon(f)
			a.numberOf(f)
			ui.Text(f.name()).Style(s.FontSize(sizeUI), s.TextColor(a.look.text), s.SingleLine(true), s.MinWidth(0))
			if _, size, ok := strings.Cut(f.Note, ", "); ok {
				ui.Text(size).Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.SingleLine(true), s.NoShrink(true))
			}
		})
	})
}

// noteSize finds the size of an image in what the Daemon says of it.
var noteSize = regexp.MustCompile(`(\d+)×(\d+)`)

// shapeOf is the width to the height that an image shows at, from the size in
// its note, or a square for one with no size.
func shapeOf(note string) float32 {
	m := noteSize.FindStringSubmatch(note)
	if m == nil {
		return 1
	}
	width, _ := strconv.Atoi(m[1])
	height, _ := strconv.Atoi(m[2])
	return min(max(float32(width)/float32(max(1, height)), shotNarrow), shotWide)
}
