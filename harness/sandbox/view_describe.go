package sandbox

import (
	"encoding/json"
	"fmt"
	"image"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/picture"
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

// viewFormats names the formats view shows, with those it converts only where
// it converts them.
func (s *Sandbox) viewFormats() string {
	const shown = "PNG, JPEG, GIF or WebP"
	if !s.converts() {
		return shown
	}
	return shown + ", and HEIC, TIFF or BMP, which it converts itself"
}

// viewDescription is the description of view that a model held to l reads:
// what a call returns, the limit and the cost, then 2 calls on one photo with
// what each sends, worked out as a call works it out.
func viewDescription(l picture.Limits, formats string) string {
	example := func(args, what string, area image.Rectangle, factor int) string {
		width, height := l.Fit(area.Dx(), area.Dy())
		if factor > 1 {
			width, height = area.Dx()*factor, area.Dy()*factor
		}
		return "\n  {\"path\": \"photo.jpg\"" + args + "}\n  -> " + what + ", " + describeSent(area.Dx(), width, height)
	}
	whole := image.Rect(0, 0, exampleWidth, exampleHeight)
	part := pixelsOf(exampleRegion, exampleWidth, exampleHeight)
	return "Shows you an image file: " + formats + ". Start with the path alone, whatever the size of the file: " +
		"view works out how to send it so that you can read it, and nothing needs checking or cutting first.\n\n" +
		"Returns  The file's format and its size in pixels, then the image, upright, " +
		"with a line before each image sent: its size, its scale in pixels sent per pixel of the file, " +
		"and the sum that turns a point of it into percent of the file, for a region.\n" +
		"  Fits your limit: sent as it is, and a small region enlarged.\n" +
		"  Too large: sent shrunk.\n" +
		"  Fine detail, such as small print: the few places that hold it follow, enlarged.\n" +
		fmt.Sprintf("  Fine detail lost all over a shrunk image: sent in up to %d parts at scale 1 instead, or, when it takes more, the calls that read it are listed.\n", maxSentParts) +
		"  To see a part larger, view a smaller region: nothing else is needed to enlarge it.\n" +
		fmt.Sprintf("Limit    %d pixels on the longer edge, and %g megapixels.\n", l.Edge, float64(l.Pixels)/megapixel) +
		fmt.Sprintf("Cost     About width×height/%d tokens, at the size sent: at most %d an image, and %d a call.\n\n",
			pixelsPerToken, l.Pixels/pixelsPerToken, maxSentParts*l.Pixels/pixelsPerToken) +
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

// callJSON is a call of view on path, of the whole image when region is nil.
func callJSON(path string, region *contract.ViewRegion) string {
	name, _ := json.Marshal(path)
	if region == nil {
		return fmt.Sprintf(`{"path": %s}`, name)
	}
	return fmt.Sprintf(`{"path": %s, "region": %s}`, name, regionJSON(*region))
}

// describe is the text of answer, a piece for each of its images: the picture,
// then each image sent with the size and scale it was sent at, and the regions
// to view when the shrinking lost detail that was not sent.
func (v *viewing) describe(answer reply) []string {
	pic, shots := answer.pic, answer.shots
	head := describePicture(pic, v.args.Path)
	what, part := "the whole image", "fine detail of image 1: "
	if v.args.Region != nil {
		what = "the region"
	}
	if answer.inParts {
		part = "part "
		head += fmt.Sprintf("\nShrinking loses fine detail all over %s, so it is sent in %d parts.", what, len(shots))
	}
	lines := make([]string, len(shots))
	for i, s := range shots {
		label := what
		// A model that views several regions at once tells them apart, and places what it sees, by where each lies.
		if v.args.Region != nil {
			label += " " + tenthsOf(s.area, pic.Width, pic.Height).describe()
		}
		if s.detail {
			label = part + tenthsOf(s.area, pic.Width, pic.Height).describe()
		}
		lines[i] = fmt.Sprintf("Image %d, %s, %s.", i+1, label, describeSent(s.area.Dx(), s.width, s.height)) +
			describePoint(s, pic.Width, pic.Height)
	}
	lines[0] = head + "\n" + lines[0]
	if answer.unread != nil {
		lines[len(lines)-1] += describeUnread(v.args.Path, answer.unread.regions)
	}
	return lines
}

// describePoint says where a point of s, an image sent of a width×height
// file, lies in percent of the file, as a sum a model fills in: a model places
// a point in the pixels of the image it sees, and works the percent of a
// region out wrong from a part's edges.
func describePoint(s shot, width, height int) string {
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

// describePicture is the first line of a result about p, the file at path: the
// format and the upright size.
func describePicture(p picture.Picture, path string) string {
	line := path + ": " + p.Format.Name
	if p.From != "" {
		line += " converted from " + p.From
	}
	line += ", " + describeSize(p.Width, p.Height) + " pixels"
	if p.Orientation != picture.Upright {
		line += fmt.Sprintf(", turned upright by its EXIF orientation %d", p.Orientation)
	}
	return line + "."
}

// describeNoImage says that the file at path is none view shows.
func (s *Sandbox) describeNoImage(path string) string {
	text := path + " is not an image view shows: it shows PNG, JPEG, GIF and WebP"
	if !s.hasShell() {
		return text + "."
	}
	return text + ", and converts HEIC, TIFF and BMP. Inspect it with bash, for example: file " + path
}

// describeTooManyPixels says why p, the image of a call on path, is not
// decoded.
func (s *Sandbox) describeTooManyPixels(path string, p picture.Picture) string {
	return s.withShell(fmt.Sprintf("%s is %s pixels, more than the %d view decodes.", path, describeSize(p.Width, p.Height), picture.MaxDecodePixels),
		" Shrink it with bash into $"+contract.ScratchpadEnv+" and view that.")
}

// describeInspected ends the answer of a call that inspects: that nothing was
// sent, the tokens the images would cost, and call, the one call that sends
// them all, so a model does not ask for each of them.
func describeInspected(shots []shot, call string) string {
	pixels := 0
	for _, s := range shots {
		pixels += s.width * s.height
	}
	return fmt.Sprintf("\nInspected: no image was sent. This one call sends all of the above, about %d tokens:\n%s",
		pixels/pixelsPerToken, call)
}

// describeSent says the size a part areaWidth pixels wide was sent at, and
// its scale: the pixels sent for each pixel of the image.
func describeSent(areaWidth, width, height int) string {
	return fmt.Sprintf("sent at %s (scale %.3g)", describeSize(width, height), float64(width)/float64(max(1, areaWidth)))
}

// describeTooManyBytes says why sent, the image of a call on path, is not sent:
// it takes more than the budget bytes a result holds.
func (s *Sandbox) describeTooManyBytes(path string, sent shot, budget int) string {
	return s.withShell(fmt.Sprintf("%s is %d bytes as sent at %s, even as a JPEG, over the %d a result holds. View a smaller region of it",
		path, len(sent.data), describeSize(sent.width, sent.height), budget),
		", or shrink it with bash into $"+contract.ScratchpadEnv+" and view that") + "."
}

// describeSize is "W×H".
func describeSize(width, height int) string { return fmt.Sprintf("%d×%d", width, height) }

// describeUnread is the text of a result whose image lost fine detail that
// the call did not send: the calls that read it, one per line, or that
// reading all of the image takes more than maxTiles regions.
func describeUnread(path string, regions []tenthsRect) string {
	const head = "\nShrinking lost fine detail."
	if len(regions) == 0 {
		return fmt.Sprintf("%s It takes more than %d regions to read all of the image: view the region you need.", head, maxTiles)
	}
	var b strings.Builder
	if len(regions) == 1 {
		b.WriteString(head + " To read it, make this call:")
	} else {
		fmt.Fprintf(&b, "%s To read it, make these %d calls:", head, len(regions))
	}
	for _, r := range regions {
		region := r.region()
		b.WriteString("\n" + callJSON(path, &region))
	}
	return b.String()
}
