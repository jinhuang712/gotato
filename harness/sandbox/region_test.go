package sandbox

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/picture"
	"github.com/jinhuang712/gotato/harness/internal/picture/picturetest"
	"github.com/jinhuang712/gotato/models"
)

// A region in percent covers the pixels it touches: its near edges rounded
// down, its far edges up, and at least one pixel each way.
func TestPixelsOfRoundsOutward(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		region contract.ViewRegion
		want   image.Rectangle
	}{
		{contract.ViewRegion{Left: 10, Top: 25, Right: 40, Bottom: 75}, image.Rect(10, 20, 40, 60)},
		{contract.ViewRegion{Left: 10.5, Top: 33.3, Right: 20.01, Bottom: 66.7}, image.Rect(10, 26, 21, 54)},
		{contract.ViewRegion{Left: 50, Top: 50, Right: 50.001, Bottom: 50.001}, image.Rect(50, 40, 51, 41)},
		{contract.ViewRegion{Left: 0, Top: 0, Right: 100, Bottom: 100}, image.Rect(0, 0, 100, 80)},
	} {
		if got := pixelsOf(c.region, 100, 80); got != c.want {
			t.Errorf("pixelsOf(%+v) = %v, want %v", c.region, got, c.want)
		}
	}
}

// A part of an image given in tenths of a percent still covers it.
func TestTenthsOfRoundsOutward(t *testing.T) {
	t.Parallel()
	r := image.Rect(3552, 2848, 3808, 2976)
	got := tenthsOf(r, 4032, 3024)
	if got.describe() != "left=88 top=94.1 right=94.5 bottom=98.5" {
		t.Errorf("tenths = %s", got.describe())
	}
	back := pixelsOf(regionOf(t, regionJSON(got.region())), 4032, 3024)
	if !r.In(back) {
		t.Errorf("%s reads back as %v, which does not cover %v", regionJSON(got.region()), back, r)
	}
	if whole := regionJSON(tenthsOf(image.Rect(0, 0, 1290, 8000), 1290, 8000).region()); whole != `{"left": 0, "top": 0, "right": 100, "bottom": 100}` {
		t.Errorf("the whole image is %s", whole)
	}
}

// regionOf parses a region as a model copies it into a call.
func regionOf(t *testing.T, text string) contract.ViewRegion {
	t.Helper()
	var r contract.ViewRegion
	if err := json.Unmarshal([]byte(text), &r); err != nil {
		t.Fatalf("the region %q: %v", text, err)
	}
	return r
}

// A small region is cut in percent of the image and sent enlarged 3 times,
// each pixel a blend of the pixels of the image around it.
func TestViewSendsASmallRegionEnlarged(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "grid.png", picturetest.PNG(t, picturetest.Gradient(100, 80)))
	r := view(t, s, picture.LimitsOf(0, 0), contract.ViewArgs{Path: "grid.png", Region: &contract.ViewRegion{Left: 10, Top: 25, Right: 40, Bottom: 75}})
	img := images(t, r)[0]
	red, green, _, _ := img.At(0, 0).RGBA()
	if b := img.Bounds(); b.Dx() != 90 || b.Dy() != 120 || red>>8 != 10 || green>>8 != 20 {
		t.Fatalf("sent %v starting at red %d green %d; want 90×120 from 10, 20", b, red>>8, green>>8)
	}
	// The pixel at 46, 61 lies at 15, 20 of the region, which is 25, 40 of the image.
	if red, green, _, _ := img.At(46, 61).RGBA(); red>>8 != 25 || green>>8 != 40 {
		t.Errorf("the pixel at 46, 61 is red %d green %d, want 25, 40", red>>8, green>>8)
	}
	wantContains(t, r, "grid.png: PNG, 100×80 pixels.\nImage 1, the region left=10 top=25 right=40 bottom=75, sent at 90×120 (scale 3).")
	if len(r.Content) != 2 {
		t.Errorf("view answered %d parts, want the text and the region", len(r.Content))
	}
}

// A region whose enlargement 3 times would pass the longest edge is enlarged
// as far as the edge allows.
func TestViewEnlargesARegionWithinTheEdge(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "wide.png", picturetest.PNG(t, picturetest.Gradient(400, 200)))
	r := view(t, s, picture.Limits{Edge: 100, Pixels: 1_000_000}, contract.ViewArgs{Path: "wide.png", Region: &contract.ViewRegion{Left: 0, Top: 0, Right: 10, Bottom: 5}})
	if b := images(t, r)[0].Bounds(); b.Dx() != 80 || b.Dy() != 20 {
		t.Fatalf("sent %v, want 80×20", b)
	}
	wantContains(t, r, "Image 1, the region left=0 top=0 right=10 bottom=5, sent at 80×20 (scale 2).")
}

// A region that is not a part of the image is refused with the rule and the
// values given, not clipped.
func TestViewRefusesAnInvalidRegion(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "grid.png", picturetest.PNG(t, picturetest.Gradient(100, 80)))
	for _, c := range []struct {
		region contract.ViewRegion
		given  string
	}{
		{contract.ViewRegion{Left: 60, Top: 0, Right: 50, Bottom: 10}, "left=60 top=0 right=50 bottom=10"},
		{contract.ViewRegion{Left: 0, Top: 10, Right: 50, Bottom: 10}, "left=0 top=10 right=50 bottom=10"},
		{contract.ViewRegion{Left: -5, Top: 0, Right: 50, Bottom: 10}, "left=-5 top=0 right=50 bottom=10"},
		{contract.ViewRegion{Left: 0, Top: 0, Right: 120, Bottom: 10.5}, "left=0 top=0 right=120 bottom=10.5"},
	} {
		r := view(t, s, picture.LimitsOf(0, 0), contract.ViewArgs{Path: "grid.png", Region: &c.region})
		wantStatus(t, r, models.ToolResultStatusFailed)
		wantContains(t, r, "The region "+c.given+" is not a part of the image", "0 <= left < right <= 100 and 0 <= top < bottom <= 100")
	}
}

// A region within the limits, too large to enlarge, of an image that is not
// is sent at scale 1, and the whole image shrunk.
func TestViewSendsWhatFitsAtFullScale(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "wide.png", picturetest.PNG(t, picturetest.Gradient(400, 200)))
	limits := picture.Limits{Edge: 100, Pixels: 10_000}
	r := view(t, s, limits, contract.ViewArgs{Path: "wide.png", Region: &contract.ViewRegion{Left: 25, Top: 50, Right: 50, Bottom: 100}})
	if b := images(t, r)[0].Bounds(); b.Dx() != 100 || b.Dy() != 100 {
		t.Fatalf("sent %v, want 100×100", b)
	}
	wantContains(t, r, "Image 1, the region left=25 top=50 right=50 bottom=100, sent at 100×100 (scale 1).")
	whole := view(t, s, limits, contract.ViewArgs{Path: "wide.png"})
	wantContains(t, whole, "Image 1, the whole image, sent at 100×50 (scale 0.25).")
}

// The description states the limit and the rule, and its examples are what a
// call sends under that limit, the region's played on a photo of that size.
func TestViewDescriptionStatesTheLimitAndItsExamplesHold(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "photo.png", picturetest.PNG(t, picturetest.Gradient(exampleWidth, exampleHeight)))
	for _, c := range []struct {
		limits                     picture.Limits
		limit, cost, whole, region string
	}{
		{picture.LimitsOf(0, 0), "1568 pixels on the longer edge, and 1.15 megapixels", "at most 1533 an image, and 6133 a call",
			"sent at 1313×875 (scale 0.219)", "sent at 1468×783 (scale 0.979)"},
		{picture.LimitsOf(2576, 3_750_000), "2576 pixels on the longer edge, and 3.75 megapixels", "at most 5000 an image, and 20000 a call",
			"sent at 2371×1581 (scale 0.395)", "sent at 1500×800 (scale 1)"},
	} {
		description := viewTool{s: s, limits: c.limits}.Spec().Description
		for _, want := range []string{c.limit, c.cost, "The file's format and its size in pixels, then the image, upright",
			"Start with the path alone, whatever the size of the file",
			"Fits your limit: sent as it is, and a small region enlarged.", "Too large: sent shrunk.",
			"Fine detail, such as small print: the few places that hold it follow, enlarged.",
			"Fine detail lost all over a shrunk image: sent in up to 4 parts at scale 1 instead, or, when it takes more, the calls that read it are listed.",
			`{"path": "photo.jpg"}` + "\n  -> the whole image, " + c.whole,
			`{"path": "photo.jpg", "region": ` + regionJSON(exampleRegion) + "}\n  -> the region, " + c.region} {
			if !strings.Contains(description, want) {
				t.Errorf("the description lacks %q:\n%s", want, description)
			}
		}
		// The argument alone tells of inspect: with an example of it, two models inspected before nearly every view.
		if strings.Contains(description, "inspect") {
			t.Errorf("the description names inspect:\n%s", description)
		}
		r := view(t, s, c.limits, contract.ViewArgs{Path: "photo.png", Region: &exampleRegion})
		wantContains(t, r, "Image 1, the region left=75 top=80 right=100 bottom=100, "+c.region+".")
	}
}

// A model that takes no images is told the file's format and size, and that
// it cannot see it, with no image.
func TestBlindViewShowsNothing(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "photo.png", picturetest.PNG(t, picturetest.Gradient(40, 30)))
	tool := s.BlindView()
	if got := tool.Spec().Description; got != blindViewDescription {
		t.Errorf("description = %q", got)
	}
	raw, err := json.Marshal(contract.ViewArgs{Path: "photo.png"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := tool.Execute(context.Background(), models.ToolUse{SessionID: testSession, CallID: "c1", ToolID: contract.ToolView, Arguments: raw}, nil)
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r, models.ToolResultStatusOK)
	want := "photo.png: PNG, 40×30 pixels.\nNot shown: this model takes no images. Tell the person that you cannot see it."
	if len(r.Content) != 1 || textOf(r) != want {
		t.Fatalf("blind view answered %d parts:\n%s\nwant 1 part:\n%s", len(r.Content), textOf(r), want)
	}
}

// A call that inspects sends no image: it answers what the same call sends
// without inspect, in the words of that call, and the tokens that costs. It
// does so for an image sent whole, a region sent enlarged, an image followed
// by its fine detail, and an image sent in parts.
func TestViewInspect(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "photo.jpg", encodeJPEG(t, picturetest.Gradient(4032, 3024)))
	writeImage(t, ws, "fine.png", picturetest.PNG(t, picturetest.Page(1200, 900, finePatch)))
	writeImage(t, ws, "page.png", picturetest.PNG(t, picturetest.Page(1290, 8000, image.Rect(50, 50, 1240, 7950))))
	limits := picture.Limits{Edge: 2576, Pixels: 3_750_000}
	for _, c := range []struct {
		args   contract.ViewArgs
		images int
		call   string
	}{
		{contract.ViewArgs{Path: "photo.jpg"}, 1, `{"path": "photo.jpg"}`},
		{contract.ViewArgs{Path: "photo.jpg", Region: &contract.ViewRegion{Left: 87, Top: 94, Right: 99, Bottom: 98}}, 1,
			`{"path": "photo.jpg", "region": {"left": 87, "top": 94, "right": 99, "bottom": 98}}`},
		{contract.ViewArgs{Path: "fine.png"}, 2, `{"path": "fine.png"}`},
		{contract.ViewArgs{Path: "page.png"}, 4, `{"path": "page.png"}`},
	} {
		sent := view(t, s, limits, c.args)
		pixels, shown := 0, images(t, sent)
		for _, img := range shown {
			pixels += img.Bounds().Dx() * img.Bounds().Dy()
		}
		if len(shown) != c.images {
			t.Fatalf("%+v sent %d images, want %d:\n%s", c.args, len(shown), c.images, textOf(sent))
		}
		c.args.Inspect = true
		r := view(t, s, limits, c.args)
		wantStatus(t, r, models.ToolResultStatusOK)
		want := textOf(sent) + fmt.Sprintf("\nInspected: no image was sent. This one call sends all of the above, about %d tokens:\n%s", pixels/pixelsPerToken, c.call)
		if len(r.Content) != 1 || textOf(r) != want {
			t.Errorf("inspect answered %d parts:\n%s\nwant 1 part:\n%s", len(r.Content), textOf(r), want)
		}
	}
}

// The sentence that places a point of an image sent gives a sum whose result
// is the point's percent of the file: for a part at scale 1, for a part
// enlarged, and for the whole image shrunk.
func TestDescribePointPlacesAPointInTheFile(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		s    shot
		want string
	}{
		{shot{area: image.Rect(0, 1945, 1290, 4108), width: 1290, height: 2163}, "left=x/12.9 top=24.31+y/80"},
		{shot{area: image.Rect(645, 4000, 1290, 4400), width: 1290, height: 800}, "left=50+x/25.8 top=50+y/160"},
		{shot{area: image.Rect(0, 0, 1290, 8000), width: 252, height: 1563}, "left=x/2.52 top=y/15.63"},
	} {
		want := " A point x, y pixels into it is at " + c.want + " percent of the file."
		if got := describePoint(c.s, 1290, 8000); got != want {
			t.Errorf("%v sent at %d×%d:\n%s\nwant\n%s", c.s.area, c.s.width, c.s.height, got, want)
		}
	}
}
