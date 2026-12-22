package sandbox

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"os"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// viewTool is the view tool, held to one model's limits.
type viewTool struct {
	s      *Sandbox
	limits imageLimits
	// blind marks the view of a model that takes no images: it says what
	// the file is and sends no image.
	blind bool
}

// View returns the view tool for a model that takes images, held to the
// longest edge and the most pixels of an image the model reads in full. Zero
// takes 1568 and 1,150,000.
func (s *Sandbox) View(edgePixels, pixels int) models.Tool {
	return viewTool{s: s, limits: limitsOf(edgePixels, pixels)}
}

// BlindView returns the view tool for a model that takes no images: it
// answers the file's format and size, and that the model cannot see it.
func (s *Sandbox) BlindView() models.Tool {
	return viewTool{s: s, limits: limitsOf(0, 0), blind: true}
}

// Spec describes view, with the limit of its model in the description.
func (t viewTool) Spec() models.ToolSpec {
	spec := cloneSpec(t.s.viewSpec)
	spec.Description = viewDescription(t.limits, t.s.system, t.s.shellMode())
	if t.blind {
		spec.Description = blindViewDescription
	}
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
	// detail marks an image of a part of the call's area: a place of fine
	// detail sent after the first image, or a part sent in its place.
	detail bool
}

// viewing is one call of view.
type viewing struct {
	t       viewTool
	ctx     context.Context
	session models.SessionID
	args    contract.ViewArgs
	pic     picture
	// lostMost is set when the shrinking lost detail the call does not send,
	// neither as places after the image nor as parts in its place; regions
	// are then what to view to read it, or none when reading the whole image
	// takes more than maxTiles.
	lostMost bool
	regions  []tenthsRect
	// inParts is set when the image is sent as its parts at scale 1, in
	// place of itself shrunk.
	inParts bool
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
	meta := t.s.pathMeta(use.SessionID, path)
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
	if failure := v.load(path); failure != "" {
		return nil, failure
	}
	if v.t.blind {
		return nil, ""
	}
	area, failure := v.area()
	if failure != "" {
		return nil, failure
	}
	if s, sent := v.passThrough(); sent {
		return withDetailOfFile(v.pic, s, v.t.limits), ""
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
	mode := v.t.s.shellMode()
	if failure := checkFile(path, mode); failure != "" {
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
		if mode == shellDisabled {
			return fmt.Sprintf("%s is not an image view shows: it shows PNG, JPEG, GIF and WebP.", path)
		}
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
	p.turn = orientationOf(p.data, p.format.mime)
	p.width, p.height = p.turn.upright(config.Width, config.Height)
	return ""
}

// area is the part of the upright image the call shows, in its pixels: its
// region, or the whole image.
func (v *viewing) area() (image.Rectangle, string) {
	r := v.args.Region
	if r == nil {
		return image.Rect(0, 0, v.pic.width, v.pic.height), ""
	}
	// [CONTRACT] a region is a part of the image, so one past its edges is refused, not clipped.
	if !validRegion(*r) {
		return image.Rectangle{}, describeInvalidRegion(*r)
	}
	// [LIMITATION] a WebP whose size view cannot read has no pixels to cut a region in.
	if v.pic.width <= 0 || v.pic.height <= 0 {
		return image.Rectangle{}, fmt.Sprintf("Cannot read the size of %s, so view cannot cut a region of it. View the whole image.", v.args.Path)
	}
	return pixelsOf(*r, v.pic.width, v.pic.height), ""
}

// passThrough sends the file itself, its metadata dropped, when the call
// asks for the whole image, the model reads it as it is stored, and a result
// holds its bytes; sent is false when the image must be decoded first.
func (v *viewing) passThrough() (s shot, sent bool) {
	p := v.pic
	if v.args.Region != nil || p.turn != orientationUpright || p.format.mime == mimeGIF || !v.t.limits.fits(p.width, p.height) {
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
// area to send: area, shrunk to fit the limits when it does not, then the
// places of its fine detail, when they are few; or, when the shrinking loses
// more, the parts that hold the detail at scale 1: in its place when they are
// all of it, and after it otherwise, when those are few.
func (v *viewing) render(area image.Rectangle) ([]shot, string) {
	p := v.pic
	// [LIVENESS] decoding holds 4 bytes a pixel twice over, so a huge image would take the machine's memory.
	if p.width*p.height > maxDecodePixels {
		if v.t.s.cfg.DisableShell {
			return nil, fmt.Sprintf("%s is %s pixels, more than the %d view decodes.",
				v.args.Path, describeSize(p.width, p.height), maxDecodePixels)
		}
		return nil, fmt.Sprintf("%s is %s pixels, more than the %d view decodes. Shrink it with bash into $%s and view that.",
			v.args.Path, describeSize(p.width, p.height), maxDecodePixels, contract.ScratchpadEnv)
	}
	stored, err := decodeRGBA(p.data)
	if err != nil {
		return nil, fmt.Sprintf("Cannot decode the %s image %s: %v.", p.format.name, v.args.Path, err)
	}
	img := p.turn.turn(stored)
	// A small region is sent enlarged, so a model does not enlarge it with a command; a whole image is sent as it is.
	factor := 1
	if v.args.Region != nil {
		factor = regionFactor(area, v.t.limits)
	}
	first, err := encodeArea(img.SubImage(area).(*image.RGBA), factor, v.sendMIME(), v.t.limits)
	if err != nil {
		return nil, fmt.Sprintf("Cannot encode %s: %v.", v.args.Path, err)
	}
	// [LIMITATION] the runtime drops a result whose Message passes its limit, and a JPEG below the lower quality reads worse than a smaller region.
	if len(first.data) > v.t.limits.bytes {
		return nil, describeTooManyBytes(v.args.Path, first, v.t.limits.bytes, v.t.s.shellMode())
	}
	shots, lost := withDetail(img, first, v.t.limits)
	if len(lost) == 0 {
		return shots, ""
	}
	return v.withParts(img, first, lost), ""
}

// withParts returns what the call sends when first, cut from img and shrunk,
// lost detail at lost that no place after it shows: the parts of its area at
// scale 1 in its place, when all of them hold detail and they are few; first
// and the parts that hold detail, when those are few; or first alone, with
// the regions of those parts for the text to list.
func (v *viewing) withParts(img *image.RGBA, first shot, lost []image.Rectangle) []shot {
	width, height := img.Bounds().Dx(), img.Bounds().Dy()
	parts := readingParts(first.area, width, height, v.t.limits)
	held := holding(parts, lost)
	if len(held) == len(parts) {
		// A shrunk image that lost its detail all over shows a model nothing to read, so its parts are sent in its place.
		if sent := partShots(img, parts, first.mime, v.t.limits); sent != nil {
			v.inParts = true
			return sent
		}
	} else if len(held) < maxSentParts {
		// With the image before them, the parts that hold detail are then no more images than an image in parts.
		if detail := detailShots(img, held, 1, first.mime, v.t.limits.bytes-len(first.data)); detail != nil {
			return append([]shot{first}, detail...)
		}
	}
	v.lostMost, v.regions = true, regionsOf(held, width, height)
	return []shot{first}
}

// sendMIME is the format the call encodes an image in: a PNG for a picture
// without loss, and a JPEG for one with it.
func (v *viewing) sendMIME() string {
	if v.pic.format.mime == mimePNG || v.pic.format.mime == mimeGIF {
		return mimePNG
	}
	return mimeJPEG
}

// result is the ok result of shots: a text part that describes them, then
// each image.
func (v *viewing) result(shots []shot, meta map[string]string) models.ToolResult {
	if v.t.blind {
		return okResult(v.describePicture()+"\n"+blindNotShown, meta)
	}
	lines := v.describe(shots)
	// A call that inspects is worked out as the call without it, so its answer is what that call sends.
	if v.args.Inspect {
		text := strings.Join(lines, "\n") + describeInspected(shots, v.call())
		return models.ToolResult{Status: models.ToolResultStatusOK, Content: []models.ContentPart{{Kind: models.ContentKindText, Text: text}}, Metadata: meta}
	}
	// Each image follows the text that says what it is: a model that reads the lines of several images apart from
	// them places what it sees in the wrong one.
	content := make([]models.ContentPart, 0, 2*len(shots))
	for i, s := range shots {
		text := lines[i]
		if i < len(shots)-1 {
			text += "\n"
		}
		content = append(content, models.ContentPart{Kind: models.ContentKindText, Text: text},
			models.ContentPart{Kind: models.ContentKindImage, MIMEType: s.mime, Data: s.data})
	}
	return models.ToolResult{Status: models.ToolResultStatusOK, Content: content, Metadata: meta}
}
