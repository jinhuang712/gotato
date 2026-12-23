package window

import (
	"regexp"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// handedOf are the files of a message that was sent.
func handedOf(it *timeline.Item) []handed {
	out := make([]handed, len(it.Files))
	for i, f := range it.Files {
		out[i] = handed{Attachment: f, key: keyOf(f), alone: len(it.Files) == 1}
	}
	return out
}

// sentFiles builds the files of a message over its text.
func (h *handing) sentFiles(files []handed) {
	if len(files) == 0 {
		return
	}
	ui.Row().Label("Attached files").Style(s.Wrap(true), s.Justify(s.End), s.Align(s.End), s.Gap(tileGap), s.MaxWidth(bubbleWidth), s.Padding(0, 0, gapTight, 0)).Children(func() {
		for _, f := range files {
			h.sentFile(f)
		}
	})
}

// sentFile builds one file of a message: an image in its own shape, a
// document as its first page, and any other file as a line.
func (h *handing) sentFile(f handed) {
	height := float32(shotHeight)
	if f.alone {
		height = shotAlone
	}
	switch {
	case !h.a.thumbs.pictured(f):
		h.fileLine(f)
	case strings.HasPrefix(f.Label, contract.AttachedImage):
		h.shot(f, height*shapeOf(f.Note), height, h.badge)
	default:
		h.shot(f, shotHeight*pageShape, shotHeight, h.pageFoot)
	}
}

// shot builds the picture of a sent file, with what over lays on it. Its size
// is known from the message, so nothing moves as the picture arrives.
func (h *handing) shot(f handed, width, height float32, over func(handed)) {
	picture := h.a.thumbs.of(f)
	h.opens(f).Key("shot-"+f.Label).Style(s.Width(min(width, bubbleWidth)), s.Height(height), s.Radius(radiusShot), s.Background(h.a.look.fill)).Children(func() {
		ui.Show(func() bool { return picture.Get() != nil }, func() { h.picture(picture, radiusShot) })
		over(f)
	})
}

// pageFoot puts a document's name at the foot of its first page.
func (h *handing) pageFoot(f handed) {
	ui.Row().Style(s.Position(s.Absolute), s.Left(0), s.Bottom(0), s.Width(s.Fill), s.Height(pageName), s.Padding(0, gapLoose), s.Gap(tileInset), s.Background(paper), s.TextColor(paperText)).Children(func() {
		h.numberOf(f)
		ui.Text(f.name()).Style(s.FontSize(sizeBadge), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
	})
}

// fileLine builds a sent file with no picture: its icon, its name and its
// size.
func (h *handing) fileLine(f handed) {
	h.opens(f).Key("shot-"+f.Label).Style(s.Height(controlHeight+gapLoose), s.Padding(0, blockPad), s.Radius(radiusShot), s.Background(h.a.look.fill2), s.MaxWidth(bubbleWidth)).Children(func() {
		ui.Row().Style(s.Gap(gapLoose), s.MinWidth(0), s.TextColor(h.a.look.text2)).Children(func() {
			h.fileIcon(f)
			h.numberOf(f)
			ui.Text(f.name()).Style(s.FontSize(sizeUI), s.TextColor(h.a.look.text), s.SingleLine(true), s.MinWidth(0))
			if _, size, ok := strings.Cut(f.Note, ", "); ok {
				ui.Text(size).Style(s.FontSize(sizeCaption), s.TextColor(h.a.look.muted), s.SingleLine(true), s.NoShrink(true))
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
