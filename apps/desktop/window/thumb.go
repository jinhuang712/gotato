package window

import (
	"bytes"
	"context"
	"errors"
	"image"
	_ "image/gif" // a picture may be made from a GIF
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"

	"github.com/jinhuang712/gotato/harness/contract"
)

const (
	// thumbPixels is the longest edge of a file's picture: what the largest
	// one shows at two pixels to a point.
	thumbPixels = 800
	// thumbsKept is how many pictures are kept for the next time they show,
	// and thumbsAtOnce how many are made at a time.
	thumbsKept   = 60
	thumbsAtOnce = 2
	// thumbSource is the most pixels of an image that is decoded for a
	// picture, at 4 bytes each.
	thumbSource = 100_000_000
)

// previewEndings are the endings of the files Config.Preview draws, beside
// the images: it is not asked for others, since the system's previewer may
// never answer for them.
var previewEndings = []string{
	".pdf", ".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx", ".pages", ".numbers", ".key", ".rtf", ".csv", ".mov", ".mp4",
}

// errNoPicture is the error of a file that no picture is made of.
var errNoPicture = errors.New("window: no picture of this file")

// previewer draws a file as a picture whose longest edge is as given.
type previewer = func(ctx context.Context, path string, pixels int) (image.Image, error)

// thumbs are the pictures of files, made off the UI thread and kept for as
// long as there is room.
type thumbs struct {
	// ctx ends with the window, preview draws a file that is not an image, nil
	// where nothing can, and post runs a func on the UI thread.
	ctx     context.Context
	preview previewer
	post    func(fn func())

	// made holds the pictures by the key of their file, order those keys from
	// the oldest, which goes first, and slots a place for each picture that is
	// being made.
	made  map[string]*thumbnail
	order []string
	slots chan struct{}
}

func newThumbs(ctx context.Context, preview previewer, post func(fn func())) thumbs {
	return thumbs{ctx: ctx, preview: preview, post: post, made: map[string]*thumbnail{}, slots: make(chan struct{}, thumbsAtOnce)}
}

// pictured reports whether a picture can be made of a file.
func (t *thumbs) pictured(f handed) bool {
	return f.Path == "" || contract.IsImage(f.Path) || (t.preview != nil && slices.Contains(previewEndings, strings.ToLower(filepath.Ext(f.Path))))
}

// A thumbnail survives the transition from a pasted image to a saved file.
// Loading and failure are distinct so a failed read can be retried in place.
type thumbnail struct {
	source *ui.Signal[ui.ImageSource]
	failed *ui.Signal[bool]
}

func newThumbnail(src ui.ImageSource) *thumbnail {
	return &thumbnail{source: ui.NewSignalFunc(src, nil), failed: ui.NewSignal(false)}
}

func (t *thumbs) of(f handed) *ui.Signal[ui.ImageSource] {
	return t.picture(f).source
}

func (t *thumbs) picture(f handed) *thumbnail {
	if held, ok := t.made[f.key]; ok {
		return held
	}
	picture := newThumbnail(nil)
	if !t.pictured(f) {
		return picture
	}
	if len(t.order) >= thumbsKept {
		// [LIVENESS] a window open for weeks holds a bounded number of pictures.
		delete(t.made, t.order[0])
		t.order = t.order[1:]
	}
	t.made[f.key], t.order = picture, append(t.order, f.key)
	t.load(f, picture)
	return picture
}

// load keeps a usable picture visible throughout a retry.
func (t *thumbs) load(f handed, picture *thumbnail) {
	picture.failed.Set(false)
	go func() {
		t.slots <- struct{}{}
		img, err := makeThumb(t.ctx, f, t.preview)
		<-t.slots
		if err != nil {
			t.post(func() { picture.failed.Set(true) })
			return
		}
		src := ui.NewBitmap(img)
		t.post(func() { picture.source.Set(src) })
	}()
}

// rename keeps a picture under another key, when there is none under it yet.
func (t *thumbs) rename(from, to string) {
	at := slices.Index(t.order, from)
	if _, taken := t.made[to]; at < 0 || taken {
		return
	}
	t.made[to], t.order[at] = t.made[from], to
	delete(t.made, from)
}

// makeThumb makes the picture of a file. The system draws what it can, which
// turns a photo upright and knows the first page of a document; a PNG and a
// GIF need no help.
func makeThumb(ctx context.Context, f handed, preview previewer) (image.Image, error) {
	ending := strings.ToLower(filepath.Ext(f.Path))
	plain := f.Path == "" || ending == ".png" || ending == ".gif"
	if !plain && preview != nil {
		img, err := preview(ctx, f.Path, thumbPixels)
		if err == nil {
			return shrunk(img), nil
		}
	}
	data, err := imageData(f)
	if err != nil {
		return nil, err
	}
	return decoded(data)
}

// imageData is the bytes of a file that is an image.
func imageData(f handed) ([]byte, error) {
	if f.Path == "" {
		return f.Data, nil
	}
	if !contract.IsImage(f.Path) {
		return nil, errNoPicture
	}
	return os.ReadFile(f.Path)
}

// decoded is the image in data, shrunk.
func decoded(data []byte) (image.Image, error) {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	// [LIVENESS] a small file can claim an image that takes the machine's memory.
	if config.Width*config.Height > thumbSource {
		return nil, errNoPicture
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return shrunk(img), nil
}

// shrunk is img with its longest edge no longer than thumbPixels.
func shrunk(img image.Image) image.Image {
	b := img.Bounds()
	long := max(b.Dx(), b.Dy())
	if long <= thumbPixels {
		return img
	}
	out := image.NewRGBA(image.Rect(0, 0, max(1, b.Dx()*thumbPixels/long), max(1, b.Dy()*thumbPixels/long)))
	draw.BiLinear.Scale(out, out.Bounds(), img, b, draw.Src, nil)
	return out
}
