package window

import (
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
)

// A reply reads a picture on its own only when it is an image of the folder, or
// was handed over.
func TestThePicturesAReplyShows(t *testing.T) {
	dir, out := referenceFolder(t, "in.png", "sub/deep.jpg", "note.md"), referenceFolder(t, "secret.png")
	secret := filepath.Join(out, "secret.png")
	for link, to := range map[string]string{"away.png": secret, "sub/up": out, "near.png": filepath.Join(dir, "in.png")} {
		if err := os.Symlink(to, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "folder.png"), 0o700); err != nil {
		t.Fatal(err)
	}
	k := known{folder: dir}
	for name, want := range map[string]bool{
		"in.png": true, "sub/deep.jpg": true, "near.png": true, "away.png": false, "sub/up/secret.png": false, "note.md": false, "folder.png": false, "none.png": false,
	} {
		if got := k.shows(filepath.Join(dir, name)); got != want {
			t.Errorf("%s is shown: %v, want %v", name, got, want)
		}
	}
	if k.shows(secret) {
		t.Error("an image outside the folder is shown")
	}
	k.files = []contract.Attachment{{Label: "Image #1", Path: secret}}
	if !k.shows(secret) {
		t.Error("an image that was handed over is not shown")
	}
	if (known{}).shows(filepath.Join(dir, "in.png")) {
		t.Error("an image is shown with no folder known")
	}
}

// Two pictures share a row that has the room, and none is larger than it is.
func TestThePlaceOfAPicture(t *testing.T) {
	if two, narrow, one := pictureRoom(660, 2), pictureRoom(400, 2), pictureRoom(660, 1); two != (660-gapLoose)/2 || narrow != 400 || one != 660 {
		t.Errorf("the room is %v, %v and %v", two, narrow, one)
	}
	for _, c := range [][5]float32{{660, 80, 40, 80, 40}, {300, 1200, 600, 300, 150}, {660, 400, 640, 200, pictureTall}} {
		if w, h := pictureFit(c[0], c[1], c[2], 0); w != c[3] || h != c[4] {
			t.Errorf("%v by %v in %v shows at %v by %v", c[1], c[2], c[0], w, h)
		}
	}
}

// An image in the cache need not be on screen. Press both pictures and
// check the links in the text before and after them.
func TestPicturesInListsAndTables(t *testing.T) {
	const table = "| Before | After |\n|---|---|\n| ![Old](before.png) | ![New](after.png)"
	for _, text := range []string{
		"- Before: ![Old](before.png)\n- After: ![New](after.png)",
		table + " |",
		table + " |  \n\nSee [notes](notes.md).",
		table + "\n\nSee [notes](notes.md).",
		"> " + strings.ReplaceAll(table, "\n", "\n> ") + " |",
		"- " + strings.ReplaceAll(table, "\n", "\n  ") + " |",
	} {
		k := newReferenceTalk(t, referenceFolder(t, "before.png", "after.png", "notes.md"))
		k.asks("Show both")
		k.answers(text)
		k.untilPictured()
		if !k.isLink("Old") || !k.isLink("New") || (strings.Contains(text, "notes") && !k.isLink("notes")) {
			t.Fatalf("missing a link in %q: %q", text, k.tt.Texts())
		}
		for _, file := range []string{"before.png", "after.png"} {
			k.tt.ClickAt(middle(k.pictured(file)))
			k.wantPreviewed("below the block", file+":0")
		}
	}
}

// A pipe can start another row. Wait for the table to end before showing
// its pictures, so each new row doesn't hide them again.
func TestPicturesWaitForTheTable(t *testing.T) {
	k := newReferenceTalk(t, referenceFolder(t, "chart.png"))
	k.asks("Show the results")
	k.says("| A | B |\n|---|---|\n| ![Old](chart.png) | 1 |\n|", 0)
	if _, ok := k.tt.AccessByRole(ui.RoleButton, "chart.png"); ok {
		t.Fatal("the picture appeared while the next row was still arriving")
	}
	k.feed(core.TextDelta{Header: k.head(), MessageID: "text-1", Text: " New | 2 |\n\nDone."})
	k.rest()
	k.pictured("chart.png")
}

// newPictureTalk is a talk in a folder that holds a picture of each size.
func newPictureTalk(t *testing.T, sizes map[string]image.Point) *referenceTalk {
	t.Helper()
	dir := referenceFolder(t)
	for name, size := range sizes {
		if err := os.WriteFile(filepath.Join(dir, name), pngOf(t, size.X, size.Y, teal), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	k := newReferenceTalk(t, dir)
	k.asks("Show them")
	return k
}

// pictured is where the picture name of a reply shows.
func (k *referenceTalk) pictured(name string) ui.Rect {
	k.t.Helper()
	info, ok := k.tt.AccessByRole(ui.RoleButton, name)
	if !ok {
		k.t.Fatalf("no picture %q in %q", name, k.tt.Texts())
	}
	return info.Bounds
}

// untilPictured waits until the pictures of a reply are made, or could not be.
func (k *referenceTalk) untilPictured() {
	k.t.Helper()
	k.until("the pictures are made", func() bool {
		for _, made := range k.app.thumbs.made {
			if made.source.Peek() == nil && !made.failed.Peek() {
				return false
			}
		}
		return true
	})
	k.rest()
}

// Small and tall pictures keep to two columns as large ones do, while they load
// and after, and to one in a narrow window.
func TestPicturesKeepTheirColumns(t *testing.T) {
	k := newPictureTalk(t, map[string]image.Point{"tiny.png": {X: 80, Y: 40}, "tall.png": {X: 300, Y: 900}, "wide.png": {X: 900, Y: 300}, "icon.png": {X: 32, Y: 32}})
	for range thumbsAtOnce {
		k.app.thumbs.slots <- struct{}{}
	}
	k.says("![](tiny.png) ![](tall.png) ![](wide.png) ![](icon.png)", 0)
	inColumns := func(when string) (left, right float32) {
		t.Helper()
		tiny, tall, wide, small := k.pictured("tiny.png"), k.pictured("tall.png"), k.pictured("wide.png"), k.pictured("icon.png")
		if tiny.Y != tall.Y || wide.Y != small.Y || wide.Y < tall.Y+tall.H || tiny.X != wide.X || tall.X != small.X || tall.X < wide.X+wide.W {
			t.Errorf("%s the pictures are at %v, %v, %v and %v", when, tiny, tall, wide, small)
		}
		return tiny.X, tall.X
	}
	left, right := inColumns("while they load")
	for range thumbsAtOnce {
		<-k.app.thumbs.slots
	}
	k.untilPictured()
	if l, r := inColumns("once made"); l != left || r != right {
		t.Errorf("the columns move from %v and %v to %v and %v", left, right, l, r)
	}
	if tiny := k.pictured("tiny.png"); math.Round(float64(tiny.W)) != 80 || math.Round(float64(tiny.H)) != 40 {
		t.Errorf("a tiny picture shows at %v by %v", tiny.W, tiny.H)
	}
	k.tt.Resize(440, rigHeight)
	k.rest()
	var above ui.Rect
	for i, name := range []string{"tiny.png", "tall.png", "wide.png", "icon.png"} {
		at := k.pictured(name)
		if i > 0 && (at.X != above.X || at.Y < above.Y+above.H) {
			t.Errorf("in a narrow window %s is at %v under %v", name, at, above)
		}
		above = at
	}
}

// A picture that cannot be made leaves the one beside it in its column.
func TestAPictureThatFailsKeepsItsColumn(t *testing.T) {
	k := newPictureTalk(t, map[string]image.Point{"good.png": {X: 80, Y: 40}, "more.png": {X: 80, Y: 40}})
	if err := os.WriteFile(filepath.Join(k.dir, "bad.png"), []byte("no picture"), 0o600); err != nil {
		t.Fatal(err)
	}
	k.says("![](bad.png) ![](good.png) ![](more.png)", 0)
	k.untilPictured()
	good, more, reload := k.pictured("good.png"), k.pictured("more.png"), k.pictured("Reload")
	if good.X != more.X+pictureRoom(columnWidth, 2)+gapLoose || reload.X+reload.W > good.X || more.Y < reload.Y+reload.H {
		t.Errorf("the pictures are at %v and %v, and Reload at %v", good, more, reload)
	}
}

// What stands for a picture is as high as the one beside it in two columns, with
// room for Reload and no higher than a picture is, and has a height of its own else.
func TestThePlaceOfAPictureThatIsNotThere(t *testing.T) {
	made := func(w, h int) *thumbnail { return newThumbnail(ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, w, h)))) }
	failed := newThumbnail(nil)
	failed.failed.Set(true)
	loading, narrow := newThumbnail(nil), float32(2*pictureNarrow)
	column := pictureRoom(columnWidth, 2)
	for name, c := range map[string]struct {
		row          float32
		made         []*thumbnail
		n            int
		wide, height float32
	}{
		"failed on the right":      {columnWidth, []*thumbnail{made(652, 400), failed}, 1, column, 200},
		"failed on the left":       {columnWidth, []*thumbnail{failed, made(652, 400)}, 0, column, 200},
		"loading":                  {columnWidth, []*thumbnail{made(652, 400), loading}, 1, column, 200},
		"beside a tiny one":        {columnWidth, []*thumbnail{made(80, 40), failed}, 1, column, reloadHeight},
		"beside a tall one":        {columnWidth, []*thumbnail{made(100, 790), failed}, 1, column, pictureTall},
		"beside a failed one":      {columnWidth, []*thumbnail{failed, failed}, 1, column, reloadHeight},
		"under another row":        {columnWidth, []*thumbnail{made(652, 400), made(652, 400), failed}, 2, column, reloadHeight},
		"alone":                    {columnWidth, []*thumbnail{failed}, 0, pictureWidth * float32(pictureTall) / pictureHeight, reloadHeight},
		"under one, in one column": {narrow, []*thumbnail{made(652, 400), failed}, 1, narrow, reloadHeight},
	} {
		if w, h := pictureSize(c.row, c.made, c.n); w != c.wide || h != c.height {
			t.Errorf("%s it is %v by %v, want %v by %v", name, w, h, c.wide, c.height)
		}
	}
}

// A picture that failed is as high as the one beside it, so that the words under
// it stay in place while it loads again and once it is there.
func TestReloadBesideAPictureKeepsItsPlace(t *testing.T) {
	size := image.Point{X: 640, Y: 360}
	k := newPictureTalk(t, map[string]image.Point{"good.png": size})
	bad := filepath.Join(k.dir, "bad.png")
	if err := os.WriteFile(bad, []byte("no picture"), 0o600); err != nil {
		t.Fatal(err)
	}
	k.says("![Before](good.png) ![After](bad.png)", 0)
	k.untilPictured()
	good := k.pictured("good.png")
	inPlace := func(when string) {
		t.Helper()
		before, _ := k.tt.Find("Before")
		after, ok := k.tt.Find("After")
		if !ok || after.Y != before.Y || k.pictured("good.png") != good {
			t.Errorf("%s the words are at %v and %v, and the picture at %v, not %v", when, before, after, k.pictured("good.png"), good)
		}
	}
	inPlace("after the failure")
	if err := os.WriteFile(bad, pngOf(t, size.X, size.Y, rust), 0o600); err != nil {
		t.Fatal(err)
	}
	for range thumbsAtOnce {
		k.app.thumbs.slots <- struct{}{}
	}
	if err := k.tt.Click("Reload"); err != nil {
		t.Fatal(err)
	}
	k.rest()
	inPlace("while it loads again")
	if at := k.pictured("bad.png"); at != (ui.Rect{X: at.X, Y: good.Y, W: good.W, H: good.H}) {
		t.Errorf("while it loads again it is at %v beside %v", at, good)
	}
	for range thumbsAtOnce {
		<-k.app.thumbs.slots
	}
	k.untilPictured()
	inPlace("once it is there")
}

// The words of a picture stay in its column, and nearer to it than to the next.
func TestTheWordsOfAPictureStayWithIt(t *testing.T) {
	words := func(of string) string { return strings.TrimSpace(strings.Repeat(of+" words ", 20)) }
	k := newPictureTalk(t, map[string]image.Point{"a.png": {X: 80, Y: 40}, "b.png": {X: 900, Y: 600}, "c.png": {X: 80, Y: 40}})
	k.says(fmt.Sprintf("![%s](a.png) ![%s](b.png) ![](c.png)", words("first"), words("second")), 0)
	k.untilPictured()
	first, ok := k.tt.Find(words("first"))
	second, found := k.tt.Find(words("second"))
	if !ok || !found {
		t.Fatalf("the words do not show: %q", k.tt.Texts())
	}
	a, b, c := k.pictured("a.png"), k.pictured("b.png"), k.pictured("c.png")
	if second := a.X + pictureRoom(columnWidth, 2) + gapLoose; b.X != second || b.Y != a.Y {
		t.Errorf("the second picture is at %v beside %v, want it at %v", b, a, second)
	}
	if first.X != a.X || first.X+first.W > b.X-2*gapLoose || second.X != b.X {
		t.Errorf("the words are at %v and %v, the pictures at %v and %v", first, second, a, b)
	}
	if own, next := second.Y-(b.Y+b.H), c.Y-(second.Y+second.H); next < 2*own {
		t.Errorf("the words are %v under their picture and %v over the next", own, next)
	}
}

// The pointer and the keyboard each mark the picture itself, which stays in place.
func TestAPictureUnderThePointerAndTheKeyboard(t *testing.T) {
	k := newPictureTalk(t, map[string]image.Point{"a.png": {X: 80, Y: 40}, "b.png": {X: 80, Y: 40}})
	k.says("![](a.png) ![](b.png)", 0)
	k.untilPictured()
	at := k.pictured("a.png")
	// over is a strip above the picture, and beside one of the empty room of its column.
	over, beside := ui.Rect{X: at.X + at.W/2, Y: at.Y - 3, W: 1, H: 3}, ui.Rect{X: at.X + at.W + 8, Y: at.Y, W: 80, H: at.H}
	k.tt.MoveTo(ui.Point{X: 1, Y: 1})
	k.tt.Frame()
	rest := k.tt.Image()
	k.tt.MoveTo(middle(at))
	k.tt.Frame()
	if hovered := k.tt.Image(); repainted(rest, hovered, over) == 0 || repainted(rest, hovered, beside) != 0 || k.pictured("a.png") != at {
		t.Errorf("the pointer does not mark the picture alone, at %v", k.pictured("a.png"))
	}
	k.tt.ClickAt(middle(beside))
	k.wantPreviewed("beside a picture")

	k.tt.MoveTo(ui.Point{X: 1, Y: 1})
	focused := func() bool {
		info, _ := k.tt.AccessByRole(ui.RoleButton, "a.png")
		return info.Focused
	}
	for range 60 {
		if focused() {
			break
		}
		k.tt.Key(0, ui.KeyTab)
	}
	k.tt.Frame()
	// The tooltip is over the picture, so the ring is read under it.
	ring := k.tt.Image().RGBAAt(int(over.X), int(at.Y+at.H)+2)
	if want := darkTheme.Resolve(referenceInk); !focused() || ring.R != want.R || ring.G != want.G || ring.B != want.B {
		t.Errorf("the ring is %v, want %v", ring, want)
	}
	k.tt.Key(0, ui.KeyEnter)
	k.wantPreviewed("on Enter", "a.png:0")
}

// Two files of one name show the folder that tells them apart, as soon as the
// second comes, and no more of their path. Copy path gives all of it.
func TestPicturesOfOneNameShowTheirFolders(t *testing.T) {
	k := newReferenceTalk(t, referenceFolder(t, "old/screen.png", "new/screen.png"))
	k.asks("Show both")
	piece := func(text string) {
		k.feed(core.TextDelta{Header: k.head(), MessageID: "shots", Text: text})
		k.rest()
	}
	piece("![](old/screen.png)\n\nAnd now:")
	k.pictured("screen.png")
	piece("\n\n![](new/screen.png)\n\nBoth")
	k.untilPictured()
	for _, name := range []string{"old/screen.png", "new/screen.png"} {
		at, path := middle(k.pictured(name)), filepath.Join(k.dir, name)
		k.tt.MoveTo(at)
		k.tt.Advance(time.Second)
		k.tt.Frame()
		if !k.tt.HasExactText(name) || k.tt.HasExactText(path) {
			t.Errorf("the tooltip of %s is not its name: %q", name, k.tt.Texts())
		}
		k.tt.RightClickAt(at)
		if err := k.tt.ChooseMenuItem("Copy path"); err != nil {
			t.Fatal(err)
		}
		if got := k.tt.Clipboard(); got != path {
			t.Errorf("Copy path gave %q, want %q", got, path)
		}
	}
}

// A log still opens the original file. Its thumbnail shows the beginning,
// without a second link for the same picture after a hard line break.
func TestLongReplyPictureStartsAtTheTop(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "logs.png")
	if err := os.WriteFile(path, []byte(bandedPNG(t, 720, 2400, 180)), 0600); err != nil {
		t.Fatal(err)
	}
	k := newReferenceTalk(t, dir)
	k.asks("Read the report")
	k.answers("Report:  \n![logs.png](logs.png)")
	k.untilPictured()
	at := k.pictured("logs.png")
	if at.W != columnWidth || math.Round(float64(at.H)) != 190 || k.isLink("logs.png") {
		t.Errorf("log at %v, duplicate link: %t", at, k.isLink("logs.png"))
	}
	if got := k.tt.Image().RGBAAt(int(at.X+at.W/2), int(at.Y+15)); got != teal {
		t.Errorf("start of log shows %v, want %v", got, teal)
	}
	k.tt.ClickAt(middle(at))
	k.wantPreviewed("on the log", "logs.png:0")
}

func TestWideReplyPictureUsesTheColumn(t *testing.T) {
	k := newPictureTalk(t, map[string]image.Point{"desk.png": {X: 1440, Y: 900}})
	k.answers("![Desktop](desk.png)")
	k.untilPictured()
	at := k.pictured("desk.png")
	if at.W != columnWidth || math.Round(float64(at.H)) != 212 || !k.tt.HasExactText("Desktop") {
		t.Errorf("large screenshot at %v", at)
	}
}

func TestLongReplyPictureLinesUpWithItsNeighbor(t *testing.T) {
	k := newPictureTalk(t, map[string]image.Point{"log.png": {X: 450, Y: 1500}, "cover.png": {X: 840, Y: 474}})
	k.answers("![Log](log.png) ![Cover](cover.png)")
	k.untilPictured()
	for _, width := range []float32{rigWidth, 560} {
		k.tt.Resize(width, rigHeight)
		k.rest()
		log, cover := k.pictured("log.png"), k.pictured("cover.png")
		if log.Y != cover.Y || log.W != cover.W || log.H != cover.H || math.Abs(float64(cover.H-cover.W*474/840)) > 1 {
			t.Errorf("at %g, log %v and cover %v", width, log, cover)
		}
	}
}

func TestPictureLinksInProseRemain(t *testing.T) {
	k := newPictureTalk(t, map[string]image.Point{"cover.png": {X: 120, Y: 80}})
	k.answers("Check ![cover.png](cover.png) before release.")
	k.untilPictured()
	if !k.isLink("cover.png") {
		t.Error("inline name lost its link")
	}
	k.pictured("cover.png")
}

// Adding a cropped log to a follow-up must not give the draft or the sent
// picture a cropped bitmap, even when the reply has already filled the cache.
func TestReplyCropIsLocalToTheReply(t *testing.T) {
	k := newPictureTalk(t, map[string]image.Point{"log.png": {X: 400, Y: 2000}})
	k.answers("![](log.png)")
	k.untilPictured()
	file := contract.Attachment{Label: "Image #1", Path: filepath.Join(k.dir, "log.png")}
	f := handed{Attachment: file, key: keyOf(file)}
	full := k.app.thumbs.of(f)
	k.until("the attachment thumbnail", func() bool { return full.Peek() != nil })
	if w, h := ui.ImageSize(full.Peek()); h != 5*w {
		t.Errorf("attachment lost its proportions: %g by %g", w, h)
	}
	if got := k.pictured("log.png"); got.W != 400 || math.Round(float64(got.H)) != 190 {
		t.Errorf("reply changed to %v", got)
	}
}

func TestReplyPictureBreaks(t *testing.T) {
	k := known{folder: referenceFolder(t, "a.png")}
	for src, prose := range map[string]string{
		"Report:\\\n![a.png](a.png)":   "Report:",
		"C:\\dir\\  \n![a.png](a.png)": "C:\\dir\\",
		"A\n![a.png](a.png)\nB":        "A\nB",
		"A\\\\\n![a.png](a.png)":       "A\\\\",
	} {
		sc := scan{src: src, refs: k.references(src)}
		if got := sc.markdown(referenceMode{}); !strings.HasPrefix(got, prose+"\n\n![](") {
			t.Errorf("%q became %q, want %q above the picture", src, got, prose)
		}
	}
}

func TestPictureLinksInsideSteps(t *testing.T) {
	k := newPictureTalk(t, map[string]image.Point{"before.png": {X: 640, Y: 360}, "after.png": {X: 640, Y: 360}})
	k.answers("1. Open the list\n\n   ![before.png](before.png)\n\n2. Press Save\n\n   ![after.png](after.png)")
	k.untilPictured()
	for _, name := range []string{"before.png", "after.png"} {
		if !k.isLink(name) {
			t.Errorf("missing %s in its step", name)
		}
		k.pictured(name)
	}
}

func TestPictureBesideChart(t *testing.T) {
	k := newPictureTalk(t, map[string]image.Point{"phone.png": {X: 390, Y: 844}, "chart.png": {X: 900, Y: 300}})
	k.answers("![](phone.png) ![](chart.png)")
	k.untilPictured()
	if at := k.pictured("phone.png"); at.W < 80 || at.H != pictureTall {
		t.Errorf("phone shrank to %v beside a short chart", at)
	}
}
