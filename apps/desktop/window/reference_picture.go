package window

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

const (
	// pictureTall is the most a picture in a reply is high, and pictureNarrow the
	// least one of two side by side is wide, in points.
	pictureTall   = 320
	pictureNarrow = 200
	// Treat a large screenshot as a preview even if it is not a long log.
	largePictureEdge   = 1200
	logPreviewHeight   = 190
	largePreviewHeight = 212
	// pictureBytes is the largest file that a reply shows without being asked.
	pictureBytes = 64 << 20
	// pictureWidth and pictureHeight stand for the size of one that says none.
	pictureWidth, pictureHeight = 480, 360
	// pictureApart is the room between two rows of pictures: enough more than over
	// the words of a picture that they read as its own.
	pictureApart = 2 * gapLoose
	// pictureHalo is how far the mark of the pointer reaches around a picture, and
	// alphaHalo how strong it is beside the ring of the keyboard.
	pictureHalo = 2
	alphaHalo   = 0.35
)

// pictureOver marks the picture under the pointer around its edge, so that nothing
// moves and its colors stay as they are.
var pictureOver = s.Hover(s.Shadow(s.BoxShadow{Spread: pictureHalo, Color: referenceInk.Alpha(alphaHalo)}))

// shows reports whether a reply shows the picture at path without being asked.
func (k known) shows(path string) bool {
	if !contract.IsImage(path) {
		return false
	}
	if slices.ContainsFunc(k.files, func(f contract.Attachment) bool { return f.Path == path }) {
		return true
	}
	// [SECURITY] the model names the path and nobody pressed it, so only an image of the folder is read, and none that a symlink takes out of it.
	if k.folder == "" || !within(k.folder, path) {
		return false
	}
	root, err := filepath.EvalSymlinks(k.folder)
	if err != nil {
		return false
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil || !within(root, target) || !contract.IsImage(target) {
		return false
	}
	info, err := os.Stat(target)
	// [LIVENESS] a picture is decoded from the whole file in memory.
	return err == nil && info.Mode().IsRegular() && info.Size() <= pictureBytes
}

// within reports whether path is in folder, as the two are written.
func within(folder, path string) bool {
	rest, err := filepath.Rel(folder, path)
	return err == nil && filepath.IsLocal(rest)
}

// pictures builds a paragraph of images alone, which source wrote, and reports
// whether it did: the toolkit builds every other block.
func (r *replyReferences) pictures(doc *parser.Document, i int) bool {
	if doc.Block(i).Kind != parser.Paragraph {
		return false
	}
	in := doc.Inlines(i)
	if !onlyPictures(in) {
		return false
	}
	var shots []reference
	for k := 0; k < len(in); k = in[k].Next {
		if in[k].Kind != parser.Image {
			continue
		}
		path, _, ok := fileDest(in[k].Dest)
		if !ok || !r.known.shows(path) {
			return false
		}
		shots = append(shots, reference{file: r.known.handedAt(path), words: parser.PlainText(in[k+1 : in[k].Next])})
	}
	// [IMPORTANT] each is asked for once: the cache may let one go meanwhile, and would load it again.
	made := make([]*thumbnail, len(shots))
	for n, shot := range shots {
		made[n] = r.h.thumbs.picture(shot.file, replyThumb)
	}
	grid := ui.Box()
	size := grid.Size()
	row := func() float32 { return cmp.Or(size.Get().Width, columnWidth) }
	columns := func() s.TrackList { return s.Repeat(pictureColumns(row(), len(shots)), s.Fr(1)) }
	room := func() float32 { return pictureRoom(row(), len(shots)) }
	grid.Style(s.Width(s.Fill), s.Columns(columns), s.Align(s.Start), s.GapX(gapLoose), s.GapY(pictureApart)).Children(func() {
		for n, shot := range shots {
			r.picture(shot, made[n], room, func() (float32, float32) { return pictureSize(row(), made, n) })
		}
	})
	return true
}

// pictureColumns is how many columns count pictures stand in: two, or one where the
// row is too narrow for that.
func pictureColumns(row float32, count int) int {
	if count > 1 && (row-gapLoose)/2 >= pictureNarrow {
		return 2
	}
	return 1
}

// pictureRoom is the most a picture among count in a row is wide: its column.
func pictureRoom(row float32, count int) float32 {
	if pictureColumns(row, count) > 1 {
		return (row - gapLoose) / 2
	}
	return row
}

// replyCropHeight leaves small pictures whole. A long log and a large
// desktop capture show the top of the file, at most this many points high.
func replyCropHeight(width, height int) float32 {
	switch {
	case height > pictureTall && height >= longPicture*width:
		return logPreviewHeight
	case max(width, height) >= largePictureEdge:
		if height >= width {
			return logPreviewHeight
		}
		return largePreviewHeight
	}
	return 0
}

// pictureSize aligns a pair without stretching a small picture. A failed
// or loading picture takes the height of its neighbor, with room for Reload.
func pictureSize(row float32, made []*thumbnail, n int) (float32, float32) {
	room := pictureRoom(row, len(made))
	p := made[n]
	width, height := p.fit(room)
	beside := pictureBeside(row, made, n)
	if p.source.Get() == nil {
		if beside > 0 {
			return room, max(beside, reloadHeight)
		}
		if p.failed.Get() {
			height = reloadHeight
		}
		return width, height
	}
	if beside < reloadHeight || height <= beside {
		return width, height
	}
	// Only a preview can be cut. Keep a whole picture at its own
	// height if matching a short neighbor would make it too narrow.
	if p.cropHeight > 0 {
		return width, beside
	}
	if scaled := width * beside / height; scaled >= reloadHeight {
		return scaled, beside
	}
	return width, height
}

// pictureBeside returns zero for an unpaired picture or a neighbor not yet loaded.
func pictureBeside(row float32, made []*thumbnail, n int) float32 {
	other := n ^ 1
	if pictureColumns(row, len(made)) == 1 || other >= len(made) || made[other].source.Get() == nil {
		return 0
	}
	_, height := made[other].fit(pictureRoom(row, len(made)))
	return height
}

func (p *thumbnail) fit(room float32) (float32, float32) {
	if bitmap, ok := p.source.Get().(*ui.Bitmap); ok {
		w, h := bitmap.Size()
		return pictureFit(room, float32(w), float32(h), p.cropHeight)
	}
	return pictureFit(room, pictureWidth, pictureHeight, 0)
}

// picture builds one picture of a reply at size, with its words under it no wider
// than room, at the left of its column. A press shows the file.
func (r *replyReferences) picture(shot reference, picture *thumbnail, room func() float32, size func() (float32, float32)) {
	thumb := picture.source
	wide := func() float32 { w, _ := size(); return w }
	high := func() float32 { _, h := size(); return h }
	// A file of the same name may come later in the reply, which tells the two apart
	// by their folders.
	name := ui.NewMemo(func() string {
		r.cv.state()
		return shot.distinctName(r.scan.refs)
	})
	ui.Column().Style(s.Align(s.Start), s.Gap(gapTight)).Children(func() {
		ui.Show(func() bool { return picture.failed.Get() && thumb.Get() == nil }, func() {
			ui.Column().Style(s.Width(wide), s.Height(high), s.Gap(gapTight), s.Justify(s.Center), s.Align(s.Center), s.Background(colors.fill), s.Radius(radiusShot)).Children(func() {
				labelOf(name.Get).Style(s.MaxWidth(s.Fill), s.SingleLine(true)).TruncateMiddle()
				textButton("reload-"+shot.file.key, "Reload", nil, nil).Style(s.Background(colors.fill2), s.Hover(s.Background(colors.line2))).OnClick(func() {
					if r.known.shows(shot.file.Path) {
						r.h.thumbs.load(shot.file, picture)
					} else {
						r.h.preview(shot.file, lineRange{})
					}
				})
			})
		}, func() {
			ui.ButtonBase().Label(name).Tooltip(name).
				Style(s.Overflow(s.Clip), s.Radius(radiusShot), s.Background(colors.fill), pictureOver,
					s.Width(wide), s.Height(high)).
				FocusRingColor(referenceInk).
				OnClick(func() { r.h.preview(shot.file, lineRange{}) }).
				ContextMenu(func(m *ui.Menu) { r.h.referenceMenu(r.c, m, shot, timeline.ItemReply) }).
				Children(func() {
					ui.Show(func() bool { return thumb.Get() != nil }, func() { pictureOf(thumb, ui.Cover) }, func() {
						ui.Row().Style(filling, s.Justify(s.Center), s.Align(s.Center)).Children(func() { iconIn(shot.icon(), referenceInk, iconSize) })
					})
				})
		})
		if strings.TrimSpace(shot.words) != "" {
			ui.Text(shot.words).Style(s.FontSize(sizeCaption), s.TextColor(colors.text2), s.MaxWidth(room), s.Margin(0, gapLoose, 0, 0))
		}
	})
}

// pictureFit limits height by shrinking a whole picture or cropping a preview.
func pictureFit(room, width, height, crop float32) (float32, float32) {
	if crop > 0 {
		scale := min(1, room/width)
		return width * scale, min(crop, height*scale)
	}
	scale := min(1, room/width, pictureTall/height)
	return width * scale, height * scale
}
