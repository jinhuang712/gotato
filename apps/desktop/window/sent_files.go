package window

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// The fallback leaves room for a filename and the reload action.
const (
	reloadWidth  = 180
	reloadHeight = 80
)

// handedOf are the files of a message that was sent.
func handedOf(it *timeline.Item) []handed {
	out := make([]handed, len(it.Files))
	for i, f := range it.Files {
		out[i] = handed{Attachment: f, key: keyOf(f), alone: len(it.Files) == 1}
	}
	if len(out) > 1 {
		for i, name := range namesWithFiles(nil, out) {
			out[i].shownName = name
		}
	}
	return out
}

// sentWords is shared by the bubble and Find so hidden attachment marks
// cannot turn into search results.
func sentWords(it *timeline.Item) string {
	text := it.Text
	for _, f := range it.Files {
		rest, ok := strings.CutPrefix(text, f.Mark())
		if !ok {
			break
		}
		text = strings.TrimLeft(rest, " \t\n\r")
	}
	return text
}

// sentContents separates the leading marks from the sentence for display
// only. A mark inside a code block is literal text, so its file still needs
// an opening action above the message.
func sentContents(it *timeline.Item, files []handed) (*timeline.Item, []handed) {
	if len(files) == 0 {
		return it, nil
	}
	body := *it
	body.Text = sentWords(it)
	if strings.TrimSpace(body.Text) == "" {
		body.Text = ""
		return &body, files
	}
	var shown []handed
	var refs []reference
	if strings.Contains(body.Text, "[") {
		refs = known{files: it.Files}.references(body.Text)
	}
	for _, f := range files {
		if f.Kind() == contract.AttachedImage || !slices.ContainsFunc(refs, func(r reference) bool { return r.file.Label == f.Label }) {
			shown = append(shown, f)
		}
	}
	return &body, shown
}

// sentFiles keeps the pictures above the sentence, in attachment order.
func (h *handing) sentFiles(files []handed, viewport ui.Reader[ui.Size]) {
	if len(files) == 0 {
		return
	}
	available := ui.NewMemo(func() float32 {
		width := viewport.Get().Width
		if width <= 2*dockPad {
			return bubbleWidth
		}
		return min(bubbleWidth, width-2*dockPad)
	})
	ui.Row().Label("Attached files").Style(s.Wrap(true), s.Justify(s.End), s.Align(s.End), s.Gap(gapLoose), s.MaxWidth(available.Get), s.Padding(0, 0, gapTight, 0)).Children(func() {
		for _, f := range files {
			if f.Kind() == contract.AttachedImage {
				h.shot(f, available.Get)
			} else {
				h.fileLine(f)
			}
		}
	})
}

// shot uses the stored dimensions before the picture is ready. The bitmap
// supplies them when an older message has no dimensions.
func (h *handing) shot(f handed, available func() float32) {
	picture := h.thumbs.picture(f, attachmentThumb)
	height := float32(shotHeight)
	if f.alone {
		height = shotAlone
	}
	ratio := shapeOf(f.Note)
	unavailable := func() bool { return picture.failed.Get() && picture.source.Get() == nil }
	ui.Box().Key("shot-"+f.Label).Style(s.Dynamic(func() s.Attr {
		shape := ratio
		if src, ok := picture.source.Get().(*ui.Bitmap); ok {
			w, h := src.Size()
			shape = float32(w) / float32(h)
		}
		width := min(height*shape, available())
		if unavailable() {
			return s.Of(s.Width(min(available(), reloadWidth)), s.Height(reloadHeight))
		}
		return s.Of(s.Width(width), s.Height(width/shape))
	}), s.MaxWidth(s.Fill), s.Radius(radiusShot), s.Overflow(s.Clip), s.Background(colors.fill)).Children(func() {
		ui.Show(unavailable, func() {
			ui.Column().Style(filling, s.Align(s.Center), s.Justify(s.Center), s.Padding(gapTight)).Children(func() {
				ui.Text(f.displayName()).Style(s.FontSize(sizeUI), s.TextColor(colors.text2), s.MaxWidth(s.Fill), s.SingleLine(true)).TruncateMiddle()
				textButton("reload-"+f.Label, "Reload", nil, nil).OnClick(func() { h.thumbs.load(f, picture) })
			})
		}, func() {
			h.opens(f, f.displayName).Tooltip(f.displayName()).Style(filling, s.Radius(radiusShot)).Children(func() {
				ui.Show(func() bool { return picture.source.Get() != nil }, func() {
					pictureOf(picture.source, ui.Contain)
				}, func() {
					shown := ui.NewAnimated(0, ui.Animation{Duration: fadeTime, Delay: nameWait, NonMotion: true})
					shown.Set(1)
					ui.Row().Style(filling, s.Justify(s.Center), s.Padding(gapTight), ui.LiveOpacity(shown)).Children(func() {
						label(f.displayName()).Style(s.SingleLine(true), s.MinWidth(0)).TruncateMiddle()
					})
				})
			})
		})
	})
}

// pictureOf keeps the top visible when a reply crops the picture.
func pictureOf(src *ui.Signal[ui.ImageSource], fit ui.Fit) {
	img := ui.Image(src).Fit(fit)
	if fit == ui.Cover {
		img.ObjectPosition(0, 0)
	}
	img.Style(filling)
	ui.Box().Style(filling, s.Radius(radiusShot), s.Shadow(s.BoxShadow{Spread: hairline, Color: colors.line2, Inset: true}))
}

// fileLine keeps a name available when there is no sentence to carry it.
func (h *handing) fileLine(f handed) {
	h.opens(f, f.displayName).TooltipTruncated().Key("shot-"+f.Label).Style(s.Height(controlHeight), s.MaxWidth(bubbleWidth)).Children(func() {
		ui.Row().Style(s.Gap(gapTight), s.MinWidth(0)).Children(func() {
			iconIn(referenceIcon(f), referenceInk, iconSize)
			ui.Text(f.displayName()).Style(s.FontSize(sizeBody), s.TextColor(referenceInk), s.SingleLine(true), s.MinWidth(0)).TruncateMiddle()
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
	return float32(max(1, width)) / float32(max(1, height))
}
