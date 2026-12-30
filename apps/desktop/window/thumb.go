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
	// Keep two pixels per point for an attachment or a full reply column.
	thumbPixels = 800
	replyPixels = 2 * columnWidth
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

// A reply can show just the top. The same file in the draft and sent
// message must keep its full proportions.
type thumbUse int

const (
	attachmentThumb thumbUse = iota
	replyThumb
)

// A thumbnail survives the transition from a pasted image to a saved file.
// Loading and failure are distinct so a failed read can be retried in place.
type thumbnail struct {
	use        thumbUse
	cropHeight float32 // maximum visible height in points, zero for a whole picture
	source     *ui.Signal[ui.ImageSource]
	failed     *ui.Signal[bool]
}

func newThumbnail(src ui.ImageSource) *thumbnail {
	return &thumbnail{source: ui.NewSignalFunc(src, nil), failed: ui.NewSignal(false)}
}

func (t *thumbs) of(f handed) *ui.Signal[ui.ImageSource] {
	return t.picture(f, attachmentThumb).source
}

func (t *thumbs) picture(f handed, use thumbUse) *thumbnail {
	key := f.key
	if use == replyThumb {
		key = "reply:" + key
	}
	if held, ok := t.made[key]; ok {
		return held
	}
	picture := newThumbnail(nil)
	picture.use = use
	if !t.pictured(f) {
		return picture
	}
	if len(t.order) >= thumbsKept {
		// [LIVENESS] a window open for weeks holds a bounded number of pictures.
		delete(t.made, t.order[0])
		t.order = t.order[1:]
	}
	t.made[key], t.order = picture, append(t.order, key)
	t.load(f, picture)
	return picture
}

// load keeps a usable picture visible throughout a retry.
func (t *thumbs) load(f handed, picture *thumbnail) {
	picture.failed.Set(false)
	go func() {
		t.slots <- struct{}{}
		img, crop, err := picture.use.makeThumb(t.ctx, f, t.preview)
		<-t.slots
		if err != nil {
			t.post(func() { picture.failed.Set(true) })
			return
		}
		src := ui.NewBitmap(img)
		t.post(func() {
			picture.cropHeight = crop
			picture.source.Set(src)
		})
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

// makeThumb bounds the stored bitmap before it reaches the window. A long
// screenshot scaled to fit the old square would be too narrow to read.
func (use thumbUse) makeThumb(ctx context.Context, f handed, preview previewer) (image.Image, float32, error) {
	edge := thumbPixels
	if use == replyThumb {
		edge = replyPixels
	}
	img, err := readThumb(ctx, f, preview, edge)
	if err != nil {
		return nil, 0, err
	}
	b := img.Bounds()
	var crop float32
	if use == replyThumb {
		crop = replyCropHeight(b.Dx(), b.Dy())
		if crop > 0 {
			// Retain enough rows for the narrowest column without
			// scaling a whole log down to the thumbnail height.
			b.Max.Y = b.Min.Y + min(max(b.Dx(), int(crop)), b.Dy())
		}
	}
	return shrunk(img, b, edge), crop, nil
}

// readThumb reads the file. The system draws what it can, which
// turns a photo upright and knows the first page of a document; a PNG and a
// GIF need no help.
func readThumb(ctx context.Context, f handed, preview previewer, edge int) (image.Image, error) {
	ending := strings.ToLower(filepath.Ext(f.Path))
	plain := f.Path == "" || ending == ".png" || ending == ".gif"
	if !plain && preview != nil {
		img, err := preview(ctx, f.Path, edge)
		if err == nil {
			if edge == replyPixels {
				img = replyPreview(ctx, f.Path, preview, img)
			}
			return img, nil
		}
	}
	data, err := imageData(f)
	if err != nil {
		return nil, err
	}
	return decoded(data)
}

// Quick Look limits the longer edge. For a long screenshot, request
// enough pixels across the short edge before cropping the top.
func replyPreview(ctx context.Context, path string, preview previewer, img image.Image) image.Image {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if h < replyPixels || w >= columnWidth {
		return img
	}
	edge := min(pictureEdge, replyPixels*h/max(w, 1))
	larger, err := preview(ctx, path, edge)
	// [LIVENESS] Keep the first preview if Quick Look cannot finish the larger one.
	if err != nil {
		return img
	}
	return larger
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

// decoded is the image in data.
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
	return img, err
}

// shrunk copies just the requested area, with neither edge longer than limit.
func shrunk(img image.Image, b image.Rectangle, limit int) image.Image {
	long := max(b.Dx(), b.Dy())
	if long <= limit && b == img.Bounds() {
		return img
	}
	edge := min(limit, long)
	out := image.NewRGBA(image.Rect(0, 0, max(1, b.Dx()*edge/long), max(1, b.Dy()*edge/long)))
	draw.BiLinear.Scale(out, out.Bounds(), img, b, draw.Src, nil)
	return out
}
