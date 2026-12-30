package window

import (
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
	// pictureBytes is the largest file that a reply shows without being asked.
	pictureBytes = 64 << 20
	// pictureWidth and pictureHeight stand for the size of one that says none.
	pictureWidth, pictureHeight = 480, 360
)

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
	row := ui.Row()
	room := row.Size()
	row.Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Start), s.Gap(gapLoose)).Children(func() {
		for _, shot := range shots {
			r.picture(shot, func() float32 { return pictureRoom(room.Get().Width, len(shots)) })
		}
	})
	return true
}

// pictureRoom is the most a picture among count in a row is wide: half of the row,
// or the whole of one that is too narrow for two.
func pictureRoom(row float32, count int) float32 {
	if row <= 0 {
		row = columnWidth
	}
	if half := (row - gapLoose) / 2; count > 1 && half >= pictureNarrow {
		return half
	}
	return row
}

// picture builds one picture of a reply in its own shape, no wider than room, with
// its words under it. A press shows the file.
func (r *replyReferences) picture(shot reference, room func() float32) {
	picture := r.h.thumbs.picture(shot.file)
	thumb := picture.source
	width, height := float32(pictureWidth), float32(pictureHeight)
	size := func() (float32, float32) { return pictureFit(room(), width, height, thumb.Get()) }
	name := shot.name(0)
	ui.Column().Style(s.Gap(gapTight), s.NoShrink(true)).Children(func() {
		ui.Show(func() bool { return picture.failed.Get() && thumb.Get() == nil }, func() {
			ui.Column().Style(s.Width(room), s.Height(reloadHeight), s.Justify(s.Center), s.Align(s.Center), s.Background(colors.fill), s.Radius(radiusShot)).Children(func() {
				label(name).Style(s.MaxWidth(s.Fill), s.SingleLine(true)).TruncateMiddle()
				textButton("reload-"+shot.file.key, "Reload", nil, nil).OnClick(func() {
					if r.known.shows(shot.file.Path) {
						r.h.thumbs.load(shot.file, picture)
					} else {
						r.h.preview(shot.file, 0)
					}
				})
			})
		}, func() {
			ui.ButtonBase().Label(name).Tooltip(shot.place()).
				Style(s.Overflow(s.Clip), s.Radius(radiusShot), s.Background(colors.fill),
					s.Width(func() float32 { w, _ := size(); return w }), s.Height(func() float32 { _, h := size(); return h })).
				OnClick(func() { r.h.preview(shot.file, 0) }).
				ContextMenu(func(m *ui.Menu) { r.h.referenceMenu(r.c, m, shot, timeline.ItemReply) }).
				Children(func() {
					ui.Show(func() bool { return thumb.Get() != nil }, func() { pictureOf(thumb, radiusShot) }, func() {
						ui.Row().Style(filling, s.Justify(s.Center), s.Align(s.Center)).Children(func() { iconIn(shot.icon(), referenceInk, iconSize) })
					})
				})
		})
		if strings.TrimSpace(shot.words) != "" {
			ui.Text(shot.words).Style(s.FontSize(sizeCaption), s.TextColor(colors.text2), s.MaxWidth(room))
		}
	})
}

// pictureFit scales the decoded bitmap to the column, leaving the file read
// and any orientation correction off the window thread.
func pictureFit(room, width, height float32, made ui.ImageSource) (float32, float32) {
	if bitmap, ok := made.(*ui.Bitmap); ok {
		w, h := bitmap.Size()
		width, height = float32(w), float32(h)
	}
	scale := min(1, room/width, pictureTall/height)
	return width * scale, height * scale
}
