package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// The photo and the region the examples of view's description are worked on.
// They are of no image a task holds, so a model that copies an example lands
// on nothing.
const (
	exampleWidth, exampleHeight = 6000, 4000
	exampleLeft, exampleTop     = 75, 80
)

// exampleRegion is the region of the description's second example: the
// lower right corner of the photo.
var exampleRegion = contract.ViewRegion{Left: exampleLeft, Top: exampleTop, Right: percent, Bottom: percent}

// megapixel is the pixels in a megapixel.
const megapixel = 1_000_000

// pixelsPerToken is the pixels of an image a token stands for, in the
// estimate the description gives a model.
const pixelsPerToken = 750

// viewDescription is the description of view that a model held to l reads:
// what a call returns, the limit and the cost, then 2 calls on one photo with
// what each sends, worked out as a call works it out.
func viewDescription(l imageLimits, system string, mode shellMode) string {
	formats := "PNG, JPEG, GIF or WebP"
	// The formats view converts are named only where it converts them.
	if system == "darwin" && mode == shellEnabled {
		formats += ", and HEIC, TIFF or BMP, which it converts itself"
	}
	example := func(args, what string, area image.Rectangle, factor int) string {
		width, height := l.fit(area.Dx(), area.Dy())
		if factor > 1 {
			width, height = area.Dx()*factor, area.Dy()*factor
		}
		return "\n  {\"path\": \"photo.jpg\"" + args + "}\n  -> " + what + ", " + describeSent(area.Dx(), width, height)
	}
	whole := image.Rect(0, 0, exampleWidth, exampleHeight)
	part := pixelsOf(exampleRegion, exampleWidth, exampleHeight)
	return "Shows you an image file: " + formats + ". Start with the path alone, whatever the size of the file: " +
		"view works out how to send it so that you can read it, and nothing needs checking or cutting first.\n\n" +
		"Returns  The file's format and its size in pixels, then the image, upright, with a line before each image sent: its size, its scale in pixels sent per pixel of the file, and the sum that turns a point of it into percent of the file, for a region.\n" +
		"  Fits your limit: sent as it is, and a small region enlarged.\n" +
		"  Too large: sent shrunk.\n" +
		"  Fine detail, such as small print: the few places that hold it follow, enlarged.\n" +
		fmt.Sprintf("  Fine detail lost all over a shrunk image: sent in up to %d parts at scale 1 instead, or, when it takes more, the calls that read it are listed.\n", maxSentParts) +
		"  To see a part larger, view a smaller region: nothing else is needed to enlarge it.\n" +
		fmt.Sprintf("Limit    %d pixels on the longer edge, and %g megapixels.\n", l.edge, float64(l.pixels)/megapixel) +
		fmt.Sprintf("Cost     About width×height/%d tokens, at the size sent: at most %d an image, and %d a call.\n\n",
			pixelsPerToken, l.pixels/pixelsPerToken, maxSentParts*l.pixels/pixelsPerToken) +
		fmt.Sprintf("Examples, on a photo of %s pixels:", describeSize(exampleWidth, exampleHeight)) +
		example("", "the whole image", whole, 1) +
		example(`, "region": `+regionJSON(exampleRegion), "the region", part, regionFactor(part, l))
}

// regionJSON is r as a call writes it.
func regionJSON(r contract.ViewRegion) string {
	return fmt.Sprintf(`{"left": %g, "top": %g, "right": %g, "bottom": %g}`, r.Left, r.Top, r.Right, r.Bottom)
}

// The description and the answer of view for a model that takes no images.
const (
	blindViewDescription = "Tells you what an image file is: its format and its size in pixels. " +
		"This model takes no images, so view shows you none: tell the person that you cannot see it."
	blindNotShown = "Not shown: this model takes no images. Tell the person that you cannot see it."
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

// convert turns the file at path, in the format name, into a JPEG with sips,
// in the Session's Scratchpad, and reads that.
func (v *viewing) convert(path, name string) string {
	if v.t.s.cfg.DisableShell {
		return fmt.Sprintf("%s is a %s image; only PNG, JPEG, GIF and WebP are supported without host image conversion.", path, name)
	}
	// [LIMITATION] only macOS ships a converter view can count on, so elsewhere the model is told how to convert.
	if v.t.s.system != "darwin" {
		base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		return fmt.Sprintf("%s is a %s image, and view converts one only on macOS. Convert it to JPEG or PNG first, "+
			"for example with ImageMagick: magick %s \"$%s/%s.jpg\", then view that.", path, name, shellQuote(path), contract.ScratchpadEnv, base)
	}
	dir, err := v.t.s.MakeScratchpad(v.session)
	if err != nil {
		return fmt.Sprintf("%s is a %s image, and converting it to JPEG failed: %v.", path, name, err)
	}
	data, err := convertWithSips(v.ctx, dir, path)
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

// convertWithSips converts the image at path to a JPEG inside dir and returns
// its bytes; the temporary copy is removed once read.
func convertWithSips(ctx context.Context, dir, path string) ([]byte, error) {
	f, err := os.CreateTemp(dir, "view-*.jpg")
	if err != nil {
		return nil, err
	}
	out := f.Name()
	defer func() { _ = os.Remove(out) }()
	if err := f.Close(); err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, "sips", "-s", "format", "jpeg", path, "--out", out)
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

// call is the call without inspect, as the JSON a call takes.
func (v *viewing) call() string {
	name, _ := json.Marshal(v.args.Path)
	if v.args.Region == nil {
		return fmt.Sprintf(`{"path": %s}`, name)
	}
	return fmt.Sprintf(`{"path": %s, "region": %s}`, name, regionJSON(*v.args.Region))
}

// describe is the text of a result, a piece for each image of shots: the
// picture, then each image sent with the size and scale it was sent at, and
// the regions to view when the shrinking lost detail all over it and its
// parts were not sent.
func (v *viewing) describe(shots []shot) []string {
	head := v.describePicture()
	what, part := "the whole image", "fine detail of image 1: "
	if v.args.Region != nil {
		what = "the region"
	}
	if v.inParts {
		part = "part "
		head += fmt.Sprintf("\nShrinking loses fine detail all over %s, so it is sent in %d parts.", what, len(shots))
	}
	lines := make([]string, len(shots))
	for i, s := range shots {
		label := what
		// A model that views several regions at once tells them apart, and places what it sees, by where each lies.
		if v.args.Region != nil {
			label += " " + tenthsOf(s.area, v.pic.width, v.pic.height).describe()
		}
		if s.detail {
			label = part + tenthsOf(s.area, v.pic.width, v.pic.height).describe()
		}
		lines[i] = fmt.Sprintf("Image %d, %s, %s.", i+1, label, describeSent(s.area.Dx(), s.width, s.height)) +
			describePoint(s, v.pic.width, v.pic.height)
	}
	lines[0] = head + "\n" + lines[0]
	if v.lostMost {
		lines[len(lines)-1] += describeLostMost(v.args.Path, v.regions)
	}
	return lines
}

// describePoint says where a point of s, an image sent of a width×height
// file, lies in percent of the file, as a sum a model fills in: a model places
// a point in the pixels of the image it sees, and works the percent of a
// region out wrong from a part's edges.
func describePoint(s shot, width, height int) string {
	if width <= 0 || height <= 0 || s.area.Empty() {
		return ""
	}
	axis := func(name, letter string, start, span, sent, whole int) string {
		from := ""
		if start > 0 {
			from = fmt.Sprintf("%.4g+", float64(start)*percent/float64(whole))
		}
		return fmt.Sprintf("%s=%s%s/%.4g", name, from, letter, float64(sent)*float64(whole)/float64(span)/percent)
	}
	return fmt.Sprintf(" A point x, y pixels into it is at %s %s percent of the file.",
		axis("left", "x", s.area.Min.X, s.area.Dx(), s.width, width), axis("top", "y", s.area.Min.Y, s.area.Dy(), s.height, height))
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
