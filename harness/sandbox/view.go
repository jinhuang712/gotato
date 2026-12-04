package sandbox

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// The photo, the region and the zoom the examples of view's description are
// worked on. They are of no image a task holds, so a model that copies an
// example lands on nothing, and the enlarged region fits a model that states
// no limit.
const (
	exampleWidth, exampleHeight             = 6000, 4000
	exampleRegion                           = `{"x": 1200, "y": 900, "width": 400, "height": 150}`
	exampleRegionWidth, exampleRegionHeight = 400, 150
	exampleZoom                             = 2.5
)

// megapixel is the pixels in a megapixel.
const megapixel = 1_000_000

// pixelsPerToken is the pixels of an image a token stands for, in the
// estimate the description gives a model.
const pixelsPerToken = 750

// viewDescription is the description of view that a model held to l reads:
// what a call returns, the limit and the cost, then 3 calls on one photo with
// what each sends, worked out as a call works it out.
func viewDescription(l imageLimits, system string) string {
	formats := "PNG, JPEG, GIF or WebP"
	// The formats view converts are named only where it converts them.
	if system == "darwin" {
		formats += ", and HEIC, TIFF or BMP, converted first"
	}
	example := func(args string, what string, areaWidth, areaHeight int, zoom float64) string {
		width, height := l.sent(areaWidth, areaHeight, zoom)
		return "\n  {\"path\": \"photo.jpg\"" + args + "}\n  -> " + what + ", " + describeSent(areaWidth, width, height)
	}
	region := `, "region": ` + exampleRegion
	return "Shows you an image file: " + formats + ".\n\n" +
		"Returns  The image, upright, and a line for each image sent: its rectangle of the file, the size sent, " +
		"and the scale (pixels sent per pixel of the file).\n" +
		fmt.Sprintf("Limit    %d pixels on the longer edge, and %g megapixels. A larger image is sent shrunk to fit, "+
			"at a scale below 1.\n", l.edge, float64(l.pixels)/megapixel) +
		"Cost     About width×height/750 tokens, at the size sent.\n\n" +
		fmt.Sprintf("Examples, on a photo of %s pixels:", describeSize(exampleWidth, exampleHeight)) +
		"\n  {\"path\": \"photo.jpg\", \"inspect\": true}\n  -> no image: the format, the size in pixels, and what the call would send" +
		example("", "the whole image", exampleWidth, exampleHeight, 1) +
		example(region, "the region", exampleRegionWidth, exampleRegionHeight, 1) +
		example(region+fmt.Sprintf(`, "zoom": %g`, exampleZoom), "the region", exampleRegionWidth, exampleRegionHeight, exampleZoom)
}

// viewTool is the view tool, held to one model's limits.
type viewTool struct {
	s      *Sandbox
	limits imageLimits
}

// View returns the view tool for a model that takes images, held to the
// longest edge and the most pixels of an image the model reads in full. Zero
// takes 1568 and 1,150,000.
func (s *Sandbox) View(edgePixels, pixels int) models.Tool {
	return viewTool{s: s, limits: limitsOf(edgePixels, pixels)}
}

// Spec describes view, with the limit of its model in the description.
func (t viewTool) Spec() models.ToolSpec {
	spec := cloneSpec(t.s.viewSpec)
	spec.Description = viewDescription(t.limits, t.s.system)
	return spec
}

// picture is an image file as view reads it.
type picture struct {
	data   []byte
	format imageFormat
	// from names the format the file was converted from, or is "".
	from string
	turn orientation
	// width and height are the upright image's size; 0 when unknown.
	width, height int
}

// shot is one image a view sends: the part of the upright image it shows,
// the size it is sent at, and its encoding.
type shot struct {
	area          image.Rectangle
	width, height int
	mime          string
	data          []byte
}

// viewing is one call of view.
type viewing struct {
	t       viewTool
	ctx     context.Context
	session models.SessionID
	args    contract.ViewArgs
	pic     picture
}

// Execute shows the model one image file.
func (t viewTool) Execute(ctx context.Context, use models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	if err := ctx.Err(); err != nil {
		return models.ToolResult{}, err
	}
	v := &viewing{t: t, ctx: ctx, session: use.SessionID}
	ws, failure := t.s.prepare(use, &v.args)
	if failure != "" {
		return failedResult(failure, nil), nil
	}
	path := t.s.resolvePath(use.SessionID, ws, v.args.Path)
	meta := map[string]string{contract.MetaPath: path}
	shots, failure := v.run(path)
	if err := ctx.Err(); err != nil {
		return models.ToolResult{}, err
	}
	if failure != "" {
		return failedResult(failure, meta), nil
	}
	return v.result(shots, meta), nil
}

// run reads the image at path and returns the images to send, or why it
// cannot.
func (v *viewing) run(path string) ([]shot, string) {
	// [CONTRACT] zoom enlarges the one image a call shows, so it is refused with tiles, which show several at full detail.
	if v.args.Tiles && v.args.Zoom > 1 {
		return nil, "zoom enlarges one image, and tiles show several at full detail. View one region with zoom, or the tiles without it."
	}
	if failure := v.load(path); failure != "" {
		return nil, failure
	}
	area, failure := v.area()
	if failure != "" {
		return nil, failure
	}
	if v.args.Inspect {
		areas, failure := v.areas(area)
		return planShots(areas, v.t.limits, v.args.Zoom), failure
	}
	if s, sent := v.passThrough(); sent {
		return []shot{s}, ""
	}
	if v.pic.format.mime == mimeWebP {
		if failure := v.convert(path, "WebP"); failure != "" {
			return nil, failure
		}
	}
	return v.render(area)
}

// load reads and measures the image at path, converting a format a model
// does not take.
func (v *viewing) load(path string) string {
	if failure := checkFile(path); failure != "" {
		return failure
	}
	// The head tells what the file is, so a file that is no image, of any size, is not read whole.
	head, err := readHead(path)
	if err != nil {
		return fmt.Sprintf("Cannot read %s: %v.", path, err)
	}
	format := sniffImage(head)
	switch {
	case format.foreign:
		return v.convert(path, format.name)
	case format.mime == "":
		return fmt.Sprintf("%s is not an image view shows: it shows PNG, JPEG, GIF and WebP, and converts HEIC, TIFF and BMP. "+
			"Inspect it with bash, for example: file %s", path, path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Sprintf("Cannot read %s: %v.", path, err)
	}
	v.pic = picture{data: data, format: format}
	return v.measure()
}

// convert turns the file at path, in the format name, into a JPEG with sips,
// in the Session's Scratchpad, and reads that.
func (v *viewing) convert(path, name string) string {
	// [LIMITATION] only macOS ships a converter view can count on, so elsewhere the model is told how to convert.
	if v.t.s.system != "darwin" {
		base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		return fmt.Sprintf("%s is a %s image, and view converts one only on macOS. Convert it to JPEG or PNG first, "+
			"for example with ImageMagick: magick %s \"$%s/%s.jpg\", then view that.", path, name, shellQuote(path), contract.ScratchpadEnv, base)
	}
	data, err := v.sips(path)
	if err != nil {
		return fmt.Sprintf("%s is a %s image, and converting it to JPEG failed: %v.", path, name, err)
	}
	v.pic = picture{data: data, format: imageFormat{mime: mimeJPEG, name: imageFormatNames[mimeJPEG]}, from: name}
	return v.measure()
}

// shellQuote quotes s for a POSIX shell.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// sips converts the image at path to a JPEG in the Session's Scratchpad and
// returns its bytes; the copy is removed once read.
func (v *viewing) sips(path string) ([]byte, error) {
	dir, err := v.t.s.makeScratchpad(v.session)
	if err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(dir, "view-*.jpg")
	if err != nil {
		return nil, err
	}
	out := f.Name()
	defer func() { _ = os.Remove(out) }()
	if err := f.Close(); err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(v.ctx, "sips", "-s", "format", "jpeg", path, "--out", out)
	if output, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("%w: %s", err, bytes.TrimSpace(output))
	}
	return os.ReadFile(out)
}

// measure reads the size and orientation of the picture.
func (v *viewing) measure() string {
	p := &v.pic
	p.turn = orientationUpright
	if p.format.mime == mimeWebP {
		p.width, p.height = webpSize(p.data)
		return ""
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(p.data))
	if err != nil {
		return fmt.Sprintf("Cannot decode the %s image %s: %v.", p.format.name, v.args.Path, err)
	}
	if p.format.mime == mimeJPEG {
		p.turn = jpegOrientation(p.data)
	}
	p.width, p.height = p.turn.upright(config.Width, config.Height)
	return ""
}

// area is the part of the upright image the call shows: its region, or the
// whole image.
func (v *viewing) area() (image.Rectangle, string) {
	whole := image.Rect(0, 0, v.pic.width, v.pic.height)
	r := v.args.Region
	if r == nil {
		return whole, ""
	}
	area := image.Rect(r.X, r.Y, r.X+r.Width, r.Y+r.Height)
	// [CONTRACT] a region is a part of the image, so one that leaves it is refused, not clipped.
	if r.Width <= 0 || r.Height <= 0 || !area.In(whole) {
		return image.Rectangle{}, fmt.Sprintf("The region x=%d y=%d width=%d height=%d is not inside %s, which is %s pixels upright.",
			r.X, r.Y, r.Width, r.Height, v.args.Path, describeSize(v.pic.width, v.pic.height))
	}
	return area, ""
}

// areas is the parts of the upright image the call sends: area, and with
// tiles each tile of it after it.
func (v *viewing) areas(area image.Rectangle) ([]image.Rectangle, string) {
	areas := []image.Rectangle{area}
	if !v.args.Tiles {
		return areas, ""
	}
	tiles := planTiles(area, v.t.limits)
	if tiles == nil {
		return nil, fmt.Sprintf("%s would take more than %d tiles at full detail. View a region of it with tiles.", v.args.Path, maxTiles)
	}
	if len(tiles) > 1 {
		areas = append(areas, tiles...)
	}
	return areas, ""
}

// passThrough sends the file itself, its metadata dropped, when the call
// asks for the whole image, the model reads it as it is stored, and a result
// holds its bytes; sent is false when the image must be decoded first.
func (v *viewing) passThrough() (s shot, sent bool) {
	p := v.pic
	if v.args.Region != nil || v.args.Tiles || v.args.Zoom > 1 || p.turn != orientationUpright || p.format.mime == mimeGIF || !v.t.limits.fits(p.width, p.height) {
		return shot{}, false
	}
	data, ok := stripMetadata(p.data, p.format.mime)
	// A JPEG or PNG it cannot walk is decoded instead, which drops its metadata too, and so is one of too many bytes.
	if !ok || len(data) > v.t.limits.bytes {
		return shot{}, false
	}
	return shot{area: image.Rect(0, 0, p.width, p.height), width: p.width, height: p.height, mime: p.format.mime, data: data}, true
}

// render decodes the picture, turns it upright and returns the images of
// area the call asks for.
func (v *viewing) render(area image.Rectangle) ([]shot, string) {
	p := v.pic
	// [LIVENESS] decoding holds 4 bytes a pixel twice over, so a huge image would take the machine's memory.
	if p.width*p.height > maxDecodePixels {
		return nil, fmt.Sprintf("%s is %s pixels, more than the %d view decodes. Shrink it with bash into $%s and view that.",
			v.args.Path, describeSize(p.width, p.height), maxDecodePixels, contract.ScratchpadEnv)
	}
	stored, err := decodeRGBA(p.data)
	if err != nil {
		return nil, fmt.Sprintf("Cannot decode the %s image %s: %v.", p.format.name, v.args.Path, err)
	}
	areas, failure := v.areas(area)
	if failure != "" {
		return nil, failure
	}
	return v.encodeAll(p.turn.turn(stored), areas)
}

// encodeAll encodes each area of img, the first shrunk to fit the limits, or
// enlarged by the call's zoom, and the rest at full scale.
func (v *viewing) encodeAll(img *image.RGBA, areas []image.Rectangle) ([]shot, string) {
	mime := mimeJPEG
	if v.pic.format.mime == mimePNG || v.pic.format.mime == mimeGIF {
		mime = mimePNG
	}
	// A result holds the images of a call together, so each has an equal share of its bytes.
	budget := v.t.limits.bytes / len(areas)
	shots := make([]shot, len(areas))
	for i, area := range areas {
		s, err := v.encode(img, area, mime, budget)
		if err != nil {
			return nil, fmt.Sprintf("Cannot encode %s: %v.", v.args.Path, err)
		}
		// [LIMITATION] the runtime drops a result whose Message passes its limit, and a JPEG below the lower quality reads worse than a smaller region.
		if len(s.data) > budget {
			return nil, describeTooManyBytes(v.args.Path, s, budget, len(areas))
		}
		shots[i] = s
	}
	return shots, ""
}

// encode is one image of the call: area of img, shrunk to fit the limits or
// enlarged by the call's zoom, and encoded as mime, or as a JPEG when that
// takes more than budget bytes.
func (v *viewing) encode(img *image.RGBA, area image.Rectangle, mime string, budget int) (shot, error) {
	fitWidth, fitHeight := v.t.limits.fit(area.Dx(), area.Dy())
	part := shrink(img.SubImage(area).(*image.RGBA), fitWidth, fitHeight)
	width, height := v.t.limits.sent(area.Dx(), area.Dy(), v.args.Zoom)
	if width > fitWidth {
		part = enlarge(part, width, height)
	}
	data, sent, err := encodeWithin(part, mime, budget)
	return shot{area: area, width: width, height: height, mime: sent, data: data}, err
}

// result is the ok result of shots: a text part that describes them, then
// each image.
func (v *viewing) result(shots []shot, meta map[string]string) models.ToolResult {
	content := []models.ContentPart{{Kind: models.ContentKindText, Text: v.describe(shots)}}
	if v.args.Inspect {
		content[0].Text += describeInspected(shots)
		return models.ToolResult{Status: models.ToolResultStatusOK, Content: content, Metadata: meta}
	}
	for _, s := range shots {
		content = append(content, models.ContentPart{Kind: models.ContentKindImage, MIMEType: s.mime, Data: s.data})
	}
	return models.ToolResult{Status: models.ToolResultStatusOK, Content: content, Metadata: meta}
}

// describe is the text of a result: the image, then each image sent, with
// its place in the upright image and the scale it was sent at.
func (v *viewing) describe(shots []shot) string {
	var b strings.Builder
	b.WriteString(v.describePicture())
	for i, s := range shots {
		fmt.Fprintf(&b, "\nImage %d, %s: x=%d y=%d width=%d height=%d, %s.",
			i+1, v.label(i, len(shots)), s.area.Min.X, s.area.Min.Y, s.area.Dx(), s.area.Dy(),
			describeSent(s.area.Dx(), s.width, s.height))
	}
	if len(shots) > 1 {
		b.WriteString("\nNeighboring tiles share a band a tenth of a tile wide.")
	}
	if zoom := v.args.Zoom; zoom > 1 && float64(shots[0].width+1) < float64(shots[0].area.Dx())*zoom {
		fmt.Fprintf(&b, "\nA zoom of %g would pass your limit, so it is sent at this scale. "+
			"View a smaller region to enlarge it more.", zoom)
	}
	return b.String()
}

// describePicture is the first line of a result: the path as given, the
// format, and the upright size.
func (v *viewing) describePicture() string {
	p := v.pic
	line := v.args.Path + ": " + p.format.name
	if p.from != "" {
		line += " converted from " + p.from
	}
	if p.width > 0 {
		line += ", " + describeSize(p.width, p.height) + " pixels"
	}
	if p.turn != orientationUpright {
		line += fmt.Sprintf(", turned upright by its EXIF orientation %d", p.turn)
	}
	return line + "."
}

// label names image i of n.
func (v *viewing) label(i, n int) string {
	what := "the whole image"
	if v.args.Region != nil {
		what = "the region"
	}
	switch {
	case n == 1:
		return what
	case i == 0:
		return "overview of " + what
	}
	return fmt.Sprintf("tile %d of %d", i, n-1)
}
