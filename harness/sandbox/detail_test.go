package sandbox

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/picture"
	"github.com/jinhuang712/gotato/harness/internal/picture/picturetest"
	"github.com/jinhuang712/gotato/models"
)

// decode returns the pixels of data, the file of an image that a model takes.
func decode(data []byte) (*image.RGBA, error) {
	pic, err := picture.Of(data, picture.Sniff(data))
	if err != nil {
		return nil, err
	}
	return pic.Decode()
}

// A call that sends an image shrunk sends the place of its fine detail after
// it, enlarged, named in percent of the image.
func TestViewSendsFineDetailOfAShrunkImageEnlarged(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "page.png", picturetest.PNG(t, picturetest.Page(4000, 3000, image.Rect(3610, 2890, 3720, 2920))))
	limits := picture.Limits{Edge: 2576, Pixels: 3_750_000}
	r := view(t, s, limits, contract.ViewArgs{Path: "page.png"})
	wantStatus(t, r, models.ToolResultStatusOK)
	want := `page.png: PNG, 4000×3000 pixels.
Image 1, the whole image, sent at 2236×1677 (scale 0.559). A point x, y pixels into it is at left=x/22.36 top=y/16.77 percent of the file.
Image 2, fine detail of image 1: left=88.8 top=94.9 right=95.2 bottom=99.2, sent at 768×384 (scale 3). A point x, y pixels into it is at left=88.8+x/120 top=94.93+y/90 percent of the file.`
	if textOf(r) != want {
		t.Fatalf("text =\n%s\nwant\n%s", textOf(r), want)
	}
	if len(r.Content) != 4 || !strings.HasPrefix(r.Content[2].Text, "Image 2, ") || r.Content[3].Kind != models.ContentKindImage {
		t.Fatalf("view answered %d parts, want the image and its fine detail, each after its line", len(r.Content))
	}
	detail, err := decode(r.Content[3].Data)
	if err != nil || detail.Bounds().Dx() != 768 || detail.Bounds().Dy() != 384 {
		t.Errorf("the fine detail is %v (%v), want 768×384", detail.Bounds(), err)
	}
}

// A picture on a clear background, as a diagram is often exported, is seen as on
// white: its black print is fine detail, and a JPEG of it is not black all over.
func TestAClearBackgroundIsWhite(t *testing.T) {
	t.Parallel()
	onWhite := picturetest.Page(2000, 1500, image.Rect(1610, 1290, 1720, 1320))
	bare := image.NewNRGBA(onWhite.Bounds())
	for y := range 1500 {
		for x := range 2000 {
			if onWhite.RGBAAt(x, y).R == 0 {
				bare.SetNRGBA(x, y, color.NRGBA{A: 255})
			}
		}
	}
	decoded, err := decode(picturetest.PNG(t, bare))
	if err != nil || !bytes.Equal(decoded.Pix, onWhite.Pix) {
		t.Fatalf("a clear picture is not decoded as on white (%v)", err)
	}
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "clear.png", picturetest.PNG(t, bare))
	r := view(t, s, picture.LimitsOf(0, 0), contract.ViewArgs{Path: "clear.png"})
	if sent := images(t, r); len(sent) != 2 {
		t.Errorf("sent %d images, want the picture and its fine detail:\n%s", len(sent), textOf(r))
	}
}

// fineFile is a 1200×900 page with one patch of fine print, which fits
// fineLimits as it is.
var (
	fineLimits = picture.Limits{Edge: 2576, Pixels: 3_750_000}
	finePatch  = image.Rect(900, 700, 1010, 730)
)

// An image sent at scale 1, as its own file, is followed by the place of its
// fine print, enlarged.
func TestViewSendsFineDetailOfAnImageAtScale1Enlarged(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	file := picturetest.PNG(t, picturetest.Page(1200, 900, finePatch))
	writeImage(t, ws, "page.png", file)
	r := view(t, s, fineLimits, contract.ViewArgs{Path: "page.png"})
	sent := images(t, r)
	if len(sent) != 2 || !bytes.Equal(r.Content[1].Data, file) {
		t.Fatalf("sent %d images, want the file as it is and its fine detail:\n%s", len(sent), textOf(r))
	}
	wantContains(t, r, "Image 1, the whole image, sent at 1200×900 (scale 1).", "Image 2, fine detail of image 1: ", "(scale 3).")
	if b := sent[1].Bounds(); b.Dx()%3 != 0 || b.Dy()%3 != 0 || b.Dx() < 3*finePatch.Dx() {
		t.Errorf("the fine detail is %v, want the patch enlarged 3 times", b)
	}
}

// An image sent enlarged is its own detail: no image follows it.
func TestViewSendsNoDetailAfterAnEnlargedImage(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "page.png", picturetest.PNG(t, picturetest.Page(1200, 900, finePatch)))
	r := view(t, s, fineLimits, contract.ViewArgs{Path: "page.png", Region: &contract.ViewRegion{Left: 70, Top: 70, Right: 90, Bottom: 85}})
	if sent := images(t, r); len(sent) != 1 {
		t.Fatalf("sent %d images, want the region alone:\n%s", len(sent), textOf(r))
	}
	wantContains(t, r, "Image 1, the region left=70 top=70 right=90 bottom=85, sent at 720×405 (scale 3).")
}

// Every place of fine detail is sent, however many, when together they are
// small beside what a model reads.
func TestViewSendsEveryPlaceOfFineDetail(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	img := picturetest.Page(4000, 3000, image.Rectangle{})
	for _, at := range []image.Point{{600, 1000}, {1800, 1500}, {3000, 600}, {3400, 2600}, {900, 2500}} {
		fine := image.Rectangle{Min: at, Max: at.Add(image.Pt(110, 30))}
		for y := fine.Min.Y; y < fine.Max.Y; y += 2 {
			draw.Draw(img, image.Rect(fine.Min.X, y, fine.Max.X, y+1), image.Black, image.Point{}, draw.Src)
		}
	}
	writeImage(t, ws, "five.png", picturetest.PNG(t, img))
	r := view(t, s, picture.Limits{Edge: 2576, Pixels: 3_750_000}, contract.ViewArgs{Path: "five.png"})
	if sent := images(t, r); len(sent) != 6 {
		t.Fatalf("sent %d images, want the image and 5 places:\n%s", len(sent), textOf(r))
	}
	wantContains(t, r, "Image 6, fine detail of image 1")
}

// An image whose detail a shrinking loses all over is sent as its parts at
// scale 1, in its place, when they are few: each fits the limits, and
// together they cover the image.
func TestViewSendsAnImageInPartsWhenDetailIsLostAllOver(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "page.png", picturetest.PNG(t, picturetest.Page(1290, 8000, image.Rect(50, 50, 1240, 7950))))
	limits := picture.Limits{Edge: 2576, Pixels: 3_750_000}
	r := view(t, s, limits, contract.ViewArgs{Path: "page.png"})
	sent := images(t, r)
	if len(sent) != 4 {
		t.Fatalf("sent %d images, want the 4 parts:\n%s", len(sent), textOf(r))
	}
	wantContains(t, r, "page.png: PNG, 1290×8000 pixels.\nShrinking loses fine detail all over the whole image, so it is sent in 4 parts.\n"+
		"Image 1, part left=0 top=0 right=100 bottom=27.1, sent at 1290×", "Image 4, part left=0 top=72.9 right=100 bottom=100, sent at 1290×", "(scale 1).")
	if strings.Contains(textOf(r), "the whole image, sent at") || strings.Contains(textOf(r), "{") {
		t.Errorf("the text names an image or a call beside the parts:\n%s", textOf(r))
	}
	rows := 0
	for i, part := range sent {
		b := part.Bounds()
		if b.Dx() != 1290 || !limits.Fits(b.Dx(), b.Dy()) {
			t.Errorf("part %d is %v, want 1290 wide and within the limits", i+1, b)
		}
		rows += b.Dy()
	}
	if rows < 8000 {
		t.Errorf("the parts hold %d rows, want the 8000 of the image", rows)
	}
}

// Parts of too many bytes for one result are not sent: the image goes shrunk,
// with the calls that read it.
func TestViewListsCallsWhenItsPartsTakeTooManyBytes(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "noise.png", picturetest.PNG(t, picturetest.Noise(1290, 8000)))
	r := view(t, s, picture.Limits{Edge: 2576, Pixels: 3_750_000}, contract.ViewArgs{Path: "noise.png"})
	if sent := images(t, r); len(sent) != 1 {
		t.Fatalf("sent %d images, want the image alone:\n%s", len(sent), textOf(r))
	}
	wantContains(t, r, "Image 1, the whole image, sent at 415×2576 (scale 0.322).", "Shrinking lost fine detail. To read it, make these 4 calls:")
}

// An image that takes more than maxSentParts parts to read is sent shrunk:
// the text lists the calls that read it, each one JSON a call takes, with the
// path as given and a region that fits the limits, together covering the
// image.
func TestViewListsCallsWhenDetailIsLostAllOver(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "page.png", picturetest.PNG(t, picturetest.Page(1290, 12000, image.Rect(50, 50, 1240, 11950))))
	limits := picture.Limits{Edge: 2576, Pixels: 3_750_000}
	r := view(t, s, limits, contract.ViewArgs{Path: "page.png"})
	if sent := images(t, r); len(sent) != 1 {
		t.Fatalf("sent %d images, want the image alone", len(sent))
	}
	text := textOf(r)
	head, list, found := strings.Cut(text, "Shrinking lost fine detail. To read it, make these ")
	if !found || head != "page.png: PNG, 1290×12000 pixels.\nImage 1, the whole image, sent at 276×2576 (scale 0.214). "+
		"A point x, y pixels into it is at left=x/2.76 top=y/25.76 percent of the file.\n" {
		t.Fatalf("text =\n%s", text)
	}
	lines := strings.Split(list, "\n")[1:]
	if !strings.HasPrefix(list, fmt.Sprintf("%d calls:", len(lines))) || len(lines) < 2 {
		t.Errorf("listed %d calls:\n%s", len(lines), text)
	}
	covered := image.Rectangle{}
	for _, line := range lines {
		var args contract.ViewArgs
		if err := json.Unmarshal([]byte(line), &args); err != nil || args.Path != "page.png" || args.Region == nil {
			t.Fatalf("the call %s reads as %+v (%v), want the path and a region", line, args, err)
		}
		area := pixelsOf(*args.Region, 1290, 12000)
		if !limits.Fits(area.Dx(), area.Dy()) {
			t.Errorf("the region of %s is %v, past the limits", line, area)
		}
		covered = covered.Union(area)
		viewed := view(t, s, limits, args)
		if !strings.Contains(textOf(viewed), "Image 1, the region "+tenthsOf(area, 1290, 12000).describe()+", sent at "+describeSize(area.Dx(), area.Dy())+" (scale 1).") {
			t.Errorf("the call %s was answered:\n%s", line, textOf(viewed))
		}
	}
	if covered != image.Rect(0, 0, 1290, 12000) {
		t.Errorf("the regions cover %v, want the whole image", covered)
	}
}

// A call sends at most maxDetailPlaces places after its image: an image with
// more is followed by the part that holds them, at scale 1, and by no part
// that holds none.
func TestViewSendsABoundedNumberOfPlaces(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	img := picturetest.Page(4000, 3000, image.Rectangle{})
	// 12 patches, all in the upper left quarter.
	for i := range 12 {
		at := image.Pt(150+(i%4)*450, 500+(i/4)*300)
		for y := at.Y; y < at.Y+30; y += 2 {
			draw.Draw(img, image.Rect(at.X, y, at.X+110, y+1), image.Black, image.Point{}, draw.Src)
		}
	}
	writeImage(t, ws, "many.png", picturetest.PNG(t, img))
	limits := picture.Limits{Edge: 2576, Pixels: 3_750_000}
	r := view(t, s, limits, contract.ViewArgs{Path: "many.png"})
	if sent := images(t, r); len(sent) != 2 {
		t.Fatalf("sent %d images, want the image and the part that holds the patches:\n%s", len(sent), textOf(r))
	}
	want := `many.png: PNG, 4000×3000 pixels.
Image 1, the whole image, sent at 2236×1677 (scale 0.559). A point x, y pixels into it is at left=x/22.36 top=y/16.77 percent of the file.
Image 2, fine detail of image 1: left=0 top=0 right=52.7 bottom=52.7, sent at 2106×1579 (scale 1). A point x, y pixels into it is at left=x/40 top=y/30 percent of the file.`
	if textOf(r) != want {
		t.Fatalf("text =\n%s\nwant\n%s", textOf(r), want)
	}
}

// The calls a result lists are those of the parts that hold lost detail, and
// not of every part of the image.
func TestViewListsOnlyThePartsThatHoldDetail(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "page.png", picturetest.PNG(t, picturetest.Page(1290, 12000, image.Rect(50, 50, 1240, 7000))))
	limits := picture.Limits{Edge: 2576, Pixels: 3_750_000}
	r := view(t, s, limits, contract.ViewArgs{Path: "page.png"})
	all := readingParts(image.Rect(0, 0, 1290, 12000), 1290, 12000, limits)
	_, list, found := strings.Cut(textOf(r), "Shrinking lost fine detail. To read it, make these ")
	listed := strings.Count(list, `{"path"`)
	if sent := images(t, r); len(sent) != 1 || !found || listed != 4 || len(all) != 6 || strings.Contains(list, `"top": 81.8`) {
		t.Fatalf("sent %d images and listed %d calls of %d, want the image and the 4 calls of the upper parts:\n%s", len(sent), listed, len(all), textOf(r))
	}
}

// A place of fine detail too large to enlarge within a tenth of an image is
// sent at its own size after the shrunk image, when it takes no more than an
// image does.
func TestViewSendsALargePlaceAtItsOwnSize(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "page.png", picturetest.PNG(t, picturetest.Page(4000, 3000, image.Rect(2000, 2000, 3400, 2600))))
	r := view(t, s, picture.Limits{Edge: 2576, Pixels: 3_750_000}, contract.ViewArgs{Path: "page.png"})
	if sent := images(t, r); len(sent) != 2 {
		t.Fatalf("sent %d images, want the image and its place:\n%s", len(sent), textOf(r))
	}
	wantContains(t, r, "Image 1, the whole image, sent at 2236×1677 (scale 0.559).", "Image 2, fine detail of image 1: ", "(scale 1).")
}

// enlargeFor enlarges places as far as each stays within the edge and all of
// them within a tenth of the pixels, up to 3 times; past that it sends them at
// their own size while they take no more than an image, and 0 when they take
// more.
func TestEnlargeFor(t *testing.T) {
	t.Parallel()
	l := picture.Limits{Edge: 100, Pixels: 10_000}
	square := func(side int) image.Rectangle { return image.Rect(0, 0, side, side) }
	for _, c := range []struct {
		name   string
		places []image.Rectangle
		want   int
	}{
		{"small", []image.Rectangle{square(10)}, 3},
		{"pixels allow 2", []image.Rectangle{square(15)}, 2},
		{"edge allows 2", []image.Rectangle{image.Rect(0, 0, 40, 1)}, 2},
		{"two together allow 2", []image.Rectangle{square(10), square(10)}, 2},
		{"pixels allow 1", []image.Rectangle{square(25)}, 1},
		{"past a tenth, within an image", []image.Rectangle{square(40)}, 1},
		{"too large together", []image.Rectangle{square(80), square(80)}, 0},
	} {
		if got := enlargeFor(c.places, l); got != c.want {
			t.Errorf("%s: enlargeFor = %d, want %d", c.name, got, c.want)
		}
	}
}

// When reading all of an image takes more than maxTiles regions, the text
// says so and lists none.
func TestViewSaysWhenRegionsWouldBeTooMany(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "dense.png", picturetest.PNG(t, picturetest.Page(500, 500, image.Rect(0, 0, 500, 500))))
	r := view(t, s, picture.Limits{Edge: 50, Pixels: 2500}, contract.ViewArgs{Path: "dense.png"})
	wantContains(t, r, "Shrinking lost fine detail. It takes more than 16 regions to read all of the image: view the region you need.")
	if strings.Contains(textOf(r), "{") {
		t.Errorf("listed regions:\n%s", textOf(r))
	}
}

// An image whose every part is fine detail is sent once: a place is sent
// again only larger than the image shows it.
func TestViewSendsNoCopyOfAnImageThatIsAllFineDetail(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	writeImage(t, ws, "noise.png", picturetest.PNG(t, picturetest.Noise(500, 400)))
	limits := picture.Limits{Edge: 2576, Pixels: 3_750_000}
	for _, args := range []contract.ViewArgs{
		{Path: "noise.png"},
		{Path: "noise.png", Region: &contract.ViewRegion{Right: 100, Bottom: 100}},
	} {
		r := view(t, s, limits, args)
		wantStatus(t, r, models.ToolResultStatusOK)
		if len(r.Content) != 2 {
			t.Errorf("%+v answered %d parts, want the text and one image:\n%s", args, len(r.Content), textOf(r))
		}
	}
}

// A place longer than the longest edge a model reads is not sent as it is.
func TestEnlargeForRefusesAPlacePastTheEdge(t *testing.T) {
	t.Parallel()
	l := picture.Limits{Edge: 2576, Pixels: 3_750_000}
	if got := enlargeFor([]image.Rectangle{image.Rect(0, 0, 3000, 100)}, l); got != 0 {
		t.Errorf("a place 3000 pixels long is enlarged %d times, want 0: it passes the edge of %d", got, l.Edge)
	}
}
