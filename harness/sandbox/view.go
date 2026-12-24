package sandbox

import (
	"context"
	"errors"
	"fmt"
	"image"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/picture"
	"github.com/jinhuang712/gotato/harness/internal/tool"
	"github.com/jinhuang712/gotato/models"
)

// viewTool is the view tool, held to one model's limits.
type viewTool struct {
	s      *Sandbox
	limits picture.Limits
	// blind marks the view of a model that takes no images: it says what
	// the file is and sends no image.
	blind bool
}

// View returns the view tool for a model that takes images, held to the
// longest edge and the most pixels of an image the model reads in full. Zero
// takes 1568 and 1,150,000.
func (s *Sandbox) View(edgePixels, pixels int) models.Tool {
	return viewTool{s: s, limits: picture.LimitsOf(edgePixels, pixels)}
}

// BlindView returns the view tool for a model that takes no images: it
// answers the file's format and size, and that the model cannot see it.
func (s *Sandbox) BlindView() models.Tool {
	return viewTool{s: s, limits: picture.LimitsOf(0, 0), blind: true}
}

// Spec describes view, with the limit of its model in the description.
func (t viewTool) Spec() models.ToolSpec {
	spec := viewSpec
	spec.Description = viewDescription(t.limits, t.s.viewFormats())
	if t.blind {
		spec.Description = blindViewDescription
	}
	return spec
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

// encodeArea is the first image of a call: part, shrunk to fit l when it does
// not, or enlarged factor times, and encoded as mime, or as a JPEG when that
// takes more than the bytes of l.
func encodeArea(part *image.RGBA, factor int, mime string, l picture.Limits) (shot, error) {
	area := part.Bounds()
	width, height := l.Fit(area.Dx(), area.Dy())
	if factor > 1 {
		width, height = area.Dx()*factor, area.Dy()*factor
		part = picture.Enlarge(part, width, height)
	} else {
		part = picture.Shrink(part, width, height)
	}
	data, sent, err := picture.EncodeWithin(part, mime, l.Bytes)
	return shot{area: area, width: width, height: height, mime: sent, data: data}, err
}

// reply is what a call answers: the picture, and the images of it to send.
type reply struct {
	pic   picture.Picture
	shots []shot
	// inParts is set when the image is sent as its parts at scale 1, in
	// place of itself shrunk.
	inParts bool
	// unread is what the shrinking lost and the call does not send, neither as
	// places after the image nor as parts in its place; nil when it lost nothing.
	unread *unread
}

// unread is fine detail a call does not send: the regions to view to read it,
// or none when reading the whole image takes more than maxTiles.
type unread struct{ regions []tenthsRect }

// viewing is one call of view.
type viewing struct {
	t       viewTool
	session models.SessionID
	args    contract.ViewArgs
}

// Execute shows the model one image file.
func (t viewTool) Execute(ctx context.Context, use models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	if err := ctx.Err(); err != nil {
		return models.ToolResult{}, err
	}
	// [SECURITY] a path of another machine must not show the model a file of this one.
	if !t.s.sharesFiles() {
		return tool.Failed("The files of this Session are on another machine, where view cannot open them.", nil), nil
	}
	v := &viewing{t: t, session: use.SessionID}
	ws, failure := t.s.prepare(use, &v.args)
	if failure != "" {
		return tool.Failed(failure, nil), nil
	}
	f := t.s.file(use.SessionID, ws, v.args.Path)
	meta := f.meta()
	answer, failure := v.run(ctx, f)
	if err := ctx.Err(); err != nil {
		return models.ToolResult{}, err
	}
	if failure != "" {
		return tool.Failed(failure, meta), nil
	}
	return v.result(answer, meta), nil
}

// run reads the image of f and returns what to answer, or why it cannot.
func (v *viewing) run(ctx context.Context, f file) (reply, string) {
	pic, failure := v.load(ctx, f)
	if failure != "" {
		return reply{}, failure
	}
	if v.t.blind {
		return reply{pic: pic}, ""
	}
	// [CONTRACT] a region is a part of the image, so one past its edges is refused, not clipped.
	if r := v.args.Region; r != nil && !validRegion(*r) {
		return reply{}, describeInvalidRegion(*r)
	}
	if s, sent := v.passThrough(pic); sent {
		return reply{pic: pic, shots: withDetailOfFile(pic, s, v.t.limits)}, ""
	}
	if pic.Format.MIME == picture.MIMEWebP {
		if pic, failure = v.convert(ctx, f.path, pic.Format.Name); failure != "" {
			return reply{}, failure
		}
	}
	return v.render(pic)
}

// load reads the image of f, converting a format a model does not take. The
// picture has a size.
func (v *viewing) load(ctx context.Context, f file) (picture.Picture, string) {
	path := f.path
	// The head tells what the file is, so a file that is no image, of any size, is not read whole.
	head, err := readHead(path, picture.HeadBytes)
	if err != nil {
		return picture.Picture{}, v.t.s.describeUnreadable(path, err)
	}
	format := picture.Sniff(head)
	switch {
	case format.Foreign:
		return v.convert(ctx, path, format.Name)
	case format.MIME == "":
		return picture.Picture{}, v.t.s.describeNoImage(path)
	}
	data, _, err := readWhole(f.path)
	if err != nil {
		return picture.Picture{}, v.t.s.describeUnreadable(path, err)
	}
	pic, err := picture.Of(data, format)
	switch {
	case err == nil:
		return pic, ""
	case format.MIME == picture.MIMEWebP && v.t.s.converts():
		// The converter may still read a file whose header view cannot.
		return v.convert(ctx, path, format.Name)
	}
	return picture.Picture{}, v.describeUndecodable(format, err)
}

// describeUndecodable says why the image of the call, a file of format, is not
// shown.
func (v *viewing) describeUndecodable(format picture.Format, err error) string {
	return fmt.Sprintf("Cannot decode the %s image %s: %v.", format.Name, v.args.Path, err)
}

// area is the part of pic the call shows, in its pixels: its region, or the
// whole image.
func (v *viewing) area(pic picture.Picture) image.Rectangle {
	if v.args.Region == nil {
		return image.Rect(0, 0, pic.Width, pic.Height)
	}
	return pixelsOf(*v.args.Region, pic.Width, pic.Height)
}

// passThrough sends the file itself, its metadata dropped, when the call
// asks for the whole image, the model reads it as it is stored, and a result
// holds its bytes; sent is false when the image must be decoded first.
func (v *viewing) passThrough(p picture.Picture) (s shot, sent bool) {
	if v.args.Region != nil {
		return shot{}, false
	}
	data, ok := p.AsIs(v.t.limits)
	if !ok {
		return shot{}, false
	}
	return shot{area: v.area(p), width: p.Width, height: p.Height, mime: p.Format.MIME, data: data}, true
}

// render decodes p and returns the images of the call's area to send: the
// area, shrunk to fit the limits when it does not, then the places of its fine
// detail, when they are few; or, when the shrinking loses more, the parts that
// hold the detail at scale 1: in its place when they are all of it, and after
// it otherwise, when those are few.
func (v *viewing) render(p picture.Picture) (reply, string) {
	img, err := p.Decode()
	switch {
	case errors.Is(err, picture.ErrTooManyPixels):
		return reply{}, v.t.s.describeTooManyPixels(v.args.Path, p)
	case err != nil:
		return reply{}, v.describeUndecodable(p.Format, err)
	}
	area, factor := v.area(p), 1
	// A small region is sent enlarged, so a model does not enlarge it with a command; a whole image is sent as it is.
	if v.args.Region != nil {
		factor = regionFactor(area, v.t.limits)
	}
	first, err := encodeArea(picture.PartOf(img, area), factor, p.SendMIME(), v.t.limits)
	if err != nil {
		return reply{}, fmt.Sprintf("Cannot encode %s: %v.", v.args.Path, err)
	}
	// [LIMITATION] the runtime drops a result whose Message passes its limit, and a JPEG below the lower quality reads worse than a smaller region.
	if len(first.data) > v.t.limits.Bytes {
		return reply{}, v.t.s.describeTooManyBytes(v.args.Path, first, v.t.limits.Bytes)
	}
	shots, lost := withDetail(img, first, v.t.limits)
	answer := reply{pic: p, shots: shots}
	if len(lost) > 0 {
		answer = v.withParts(answer, img, lost)
	}
	return answer, ""
}

// withParts returns what the call sends when the one shot of answer, cut from
// img and shrunk, lost detail at lost that no place after it shows: the parts
// of its area at scale 1 in its place, when all of them hold detail and they
// are few; the shot and the parts that hold detail, when those are few; or the
// shot alone, with the regions of those parts to list.
func (v *viewing) withParts(answer reply, img *image.RGBA, lost []image.Rectangle) reply {
	first := answer.shots[0]
	width, height := img.Bounds().Dx(), img.Bounds().Dy()
	parts := readingParts(first.area, width, height, v.t.limits)
	if parts == nil {
		answer.unread = &unread{}
		return answer
	}
	held := holding(parts, lost)
	if len(held) == len(parts) {
		// A shrunk image that lost its detail all over shows a model nothing to read, so its parts are sent in its place.
		if sent := partShots(img, parts, first.mime, v.t.limits); sent != nil {
			answer.shots, answer.inParts = sent, true
			return answer
		}
	} else if len(held) < maxSentParts {
		// With the image before them, the parts that hold detail are then no more images than an image in parts.
		if detail := detailShots(img, held, 1, first.mime, v.t.limits.Bytes-len(first.data)); detail != nil {
			answer.shots = append(answer.shots, detail...)
			return answer
		}
	}
	answer.unread = &unread{regions: regionsOf(held, width, height)}
	return answer
}

// result is the ok result of answer: before each image a text part that
// describes it.
func (v *viewing) result(answer reply, meta map[string]string) models.ToolResult {
	if v.t.blind {
		return tool.OK(describePicture(answer.pic, v.args.Path)+"\n"+blindNotShown, meta)
	}
	lines, shots := v.describe(answer), answer.shots
	// A call that inspects is worked out as the call without it, so its answer is what that call sends.
	if v.args.Inspect {
		return tool.OK(strings.Join(lines, "\n")+describeInspected(shots, callJSON(v.args.Path, v.args.Region)), meta)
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
