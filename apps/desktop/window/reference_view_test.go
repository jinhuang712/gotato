package window

import (
	"image"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// iconed is a reference as the toolkit's texts hold it: its icon and its name.
func iconed(name string) string { return iconRune + iconJoiner + name }

// referenceTalk is a talk in a folder that keeps what the window was asked to do
// with a file: its path under the folder, with the line.
type referenceTalk struct {
	*talk
	dir              string
	previewed, added []string
}

func newReferenceTalk(t *testing.T, dir string) *referenceTalk {
	t.Helper()
	k := &referenceTalk{talk: newTalk(t), dir: dir}
	k.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task", Workspace: dir}})
	under := func(f handed) string { return strings.TrimPrefix(f.Path, dir+"/") }
	k.app.handing.previewFile = func(f handed, lines lineRange) { k.previewed = append(k.previewed, under(f)+lines.said()) }
	k.app.handing.addFile = func(f handed) { k.added = append(k.added, under(f)) }
	k.tt.Resize(rigWidth, rigHeight)
	k.alone()
	return k
}

// hands sends a message with files, which starts a Run.
func (k *referenceTalk) hands(text string, files ...contract.Attachment) {
	k.t.Helper()
	k.feed(core.RunStarted{Header: k.head()})
	message := committed(text, files...)
	message.Header = k.head()
	k.feed(message)
	k.rest()
}

// link is where the link name shows.
func (k *referenceTalk) link(name string) ui.Rect {
	k.t.Helper()
	at, ok := k.tt.AccessByRole(ui.RoleLink, name)
	if !ok {
		k.t.Fatalf("no link %q in %q", name, k.tt.Texts())
	}
	return at.Bounds
}

func (k *referenceTalk) isLink(name string) bool {
	_, ok := k.tt.AccessByRole(ui.RoleLink, name)
	return ok
}

func middle(r ui.Rect) ui.Point { return ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2} }

func (k *referenceTalk) wantPreviewed(when string, want ...string) {
	k.t.Helper()
	if !slices.Equal(k.previewed, want) {
		k.t.Errorf("%s the window previews %q, want %q", when, k.previewed, want)
	}
	k.previewed = nil
}

// A path of a reply shows as its name, and a press shows the file at its line in
// the window. An address opens in the browser, whole.
func TestAReplyOpensItsReferences(t *testing.T) {
	dir := referenceFolder(t, "window/chip.go", "site/index.html", "shot.png")
	k := newReferenceTalk(t, dir)
	k.hands("Look at [Image #1]", contract.Attachment{Label: "Image #1", Path: filepath.Join(dir, "shot.png")})
	k.says("改了window/chip.go:12，见[Image #1]、[the page](site/index.html)和 https://example.com/a?b=1。\n\n[guide](https://example.com/g#x) [run](javascript:alert(1))", 0)
	for _, name := range []string{"chip.go" + chipGlue + lineMark + "12", "the page"} {
		k.tt.ClickAt(middle(k.link(name)))
	}
	k.wantPreviewed("on a press", "window/chip.go, line 12", "site/index.html")
	k.tt.ClickAt(middle(k.link("https://example.com/a?b=1")))
	k.tt.ClickAt(middle(k.link("guide")))
	k.tt.ClickAt(middle(k.link("run")))
	if got := k.tt.OpenedURLs(); !slices.Equal(got, []string{"https://example.com/a?b=1", "https://example.com/g#x"}) {
		t.Errorf("the browser opens %q", got)
	}
	k.wantPreviewed("on an address")

	k.tt.RightClickAt(middle(k.link("chip.go" + chipGlue + lineMark + "12")))
	if got := k.tt.Menu(); !slices.Contains(got, "Add to follow-up") {
		t.Fatalf("the menu has %q", got)
	}
	if err := k.tt.ChooseMenuItem("Add to follow-up"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(k.added, []string{"window/chip.go"}) {
		t.Errorf("the window adds %q", k.added)
	}
	k.tt.RightClickAt(middle(k.link("chip.go" + chipGlue + lineMark + "12")))
	if err := k.tt.ChooseMenuItem("Copy path"); err != nil {
		t.Fatal(err)
	}
	if got := k.tt.Clipboard(); got != filepath.Join(dir, "window/chip.go") {
		t.Errorf("Copy path gave %q", got)
	}
}

// The keyboard reaches a reference, which shows that it has the focus, and opens it.
func TestTheKeyboardOpensAReference(t *testing.T) {
	k := newReferenceTalk(t, referenceFolder(t, "a.go"))
	k.asks("Which?")
	k.says("It is `a.go:3`.", 0)
	focused := func() bool {
		at, ok := k.tt.AccessByRole(ui.RoleLink, "a.go"+chipGlue+lineMark+"3")
		return ok && at.Focused
	}
	for range 60 {
		if focused() {
			break
		}
		k.tt.Key(0, ui.KeyTab)
	}
	if !focused() {
		t.Fatal("Tab does not reach the reference")
	}
	k.tt.Key(0, ui.KeyEnter)
	k.wantPreviewed("on Enter", "a.go, line 3")
}

// A drag that starts on a reference selects words, which are copied without the
// icon, and opens nothing.
func TestADragOverAReferenceSelects(t *testing.T) {
	// nameWidth is a little less than how wide "a.go" is.
	const nameWidth = 26
	k := newReferenceTalk(t, referenceFolder(t, "a.go"))
	k.hands("Read a.go now, please")
	k.says("Changed a.go as **asked** for", 0)
	for _, at := range []ui.Rect{k.linkUnder("a.go", 0), k.linkUnder("a.go", 1)} {
		k.tt.SetClipboard("")
		// The place of a link in a reply starts at its icon.
		y, start := middle(at).Y, at.X+at.W-nameWidth
		k.tt.Drag(ui.Point{X: start, Y: y}, ui.Point{X: at.X + at.W + 40, Y: y})
		if !k.tt.Command("copy") {
			t.Errorf("nothing is selected at %v", at)
		}
		if got := k.tt.Clipboard(); !strings.HasPrefix(got, "a.go ") || strings.ContainsAny(got, iconRune+iconJoiner) {
			t.Errorf("the drag copies %q", got)
		}
	}
	k.wantPreviewed("on a drag")
}

// Code is copied as it stands, with the room before its first line.
func TestACopyKeepsCodeAsItStands(t *testing.T) {
	k := newReferenceTalk(t, referenceFolder(t, "a.go"))
	k.asks("Which?")
	k.says("```\n    if a {\n\n        b\n```\n\nIn a.go now", 0)
	at := middle(k.link("a.go"))
	k.tt.Drag(ui.Point{X: at.X + 40, Y: at.Y}, ui.Point{X: at.X + 41, Y: at.Y + 1})
	if !k.tt.Command("selectAll") || !k.tt.Command("copy") {
		t.Fatal("nothing is selected")
	}
	if got, want := k.tt.Clipboard(), "    if a {\n\n        b\nIn a.go now"; got != want {
		t.Errorf("the copy is %q, want %q", got, want)
	}
}

// linkUnder is the nth of the links name, from the top.
func (k *referenceTalk) linkUnder(name string, nth int) ui.Rect {
	k.t.Helper()
	var at []ui.Rect
	for _, info := range k.tt.AccessAll() {
		if info.Role == ui.RoleLink && info.Name == name {
			at = append(at, info.Bounds)
		}
	}
	slices.SortFunc(at, func(a, b ui.Rect) int { return int(a.Y - b.Y) })
	if nth >= len(at) {
		k.t.Fatalf("%d links %q in %q", len(at), name, k.tt.Texts())
	}
	return at[nth]
}

// A reference has the ink of a link and no line, box or ground, at rest and under
// the pointer, whose ink changes. Text struck through keeps its line.
func TestAReferenceHasNoUnderline(t *testing.T) {
	k := newReferenceTalk(t, referenceFolder(t, "iiii.go"))
	k.hands("iiii.go")
	k.says("iiii.go\n\nhttps://example.com/i\n\n~~nnnn~~", 0)
	for name, at := range map[string]ui.Rect{"message": k.linkUnder("iiii.go", 0), "reply": k.linkUnder("iiii.go", 1), "address": k.link("https://example.com/i")} {
		k.tt.MoveTo(ui.Point{X: 1, Y: 1})
		k.tt.Advance(time.Second)
		rest := k.tt.Image()
		k.tt.MoveTo(middle(at))
		k.tt.Frame()
		// The letters change their ink, and a line would fill the room between them.
		hovered := k.tt.Image()
		for y := range int(at.H) {
			if n := repainted(rest, hovered, ui.Rect{X: at.X, Y: at.Y + float32(y), W: at.W, H: 1}); float32(n) > at.W*0.9 {
				t.Errorf("%s: a line shows %d under the top of the name with the pointer on it", name, y)
			}
		}
		k.tt.Advance(time.Second)
		if n := repainted(rest, k.tt.Image(), at); n == 0 {
			t.Errorf("%s: the ink stays the same under the pointer", name)
		}
	}
	struck, ok := k.tt.Find("nnnn")
	if !ok {
		t.Fatal("no text is struck through")
	}
	img, y := k.tt.Image(), struck.Y+struck.H/2
	dark := 0
	for x := struck.X; x < struck.X+30; x++ {
		row := 0
		for dy := float32(-3); dy <= 4; dy++ {
			row = max(row, int(img.RGBAAt(int(x), int(y+dy)).R))
		}
		if row > 120 {
			dark++
		}
	}
	if dark < 29 {
		t.Errorf("the line through a text covers %d of 30 columns", dark)
	}
}

// repainted counts the pixels of r that differ between two frames.
func repainted(a, b *image.RGBA, r ui.Rect) int {
	n := 0
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			if a.RGBAAt(x, y) != b.RGBAAt(x, y) {
				n++
			}
		}
	}
	return n
}

// A name is a reference once its last letter is there, and what stood over it
// stays. Code in a fence and the words of Markdown stay what they were.
func TestReferencesOfAReplyThatStreams(t *testing.T) {
	k := newReferenceTalk(t, referenceFolder(t, "a.go", "a.gob", "b.go"))
	k.asks("Which?")
	id := models.MessageID("streams")
	piece := func(text string) {
		k.feed(core.TextDelta{Header: k.head(), MessageID: id, Text: text})
		k.rest()
	}
	piece("First **b.go** here.\n\nThen a.go")
	if !k.isLink("b.go") || k.isLink("a.go") {
		t.Errorf("a name that is not whole is a link: %q", k.tt.Texts())
	}
	piece("b, and `a.go")
	if !k.isLink("a.gob") || k.isLink("a.go") {
		t.Errorf("the name that was read is not a link, or half of one is: %q", k.tt.Texts())
	}
	piece("b`.\n\n```\nb.go\n```\n\nLast a.go")
	if k.isLink("a.go") || !k.shows("\nb.go") {
		t.Errorf("the window shows %q", k.tt.Texts())
	}
	k.feed(core.ReplyEnded{Header: k.head(), Message: models.Message{ID: id, Role: models.RoleAssistant, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "First **b.go** here.\n\nThen a.gob, and `a.gob`.\n\n```\nb.go\n```\n\nLast a.go"}}}})
	k.feed(core.RunEnded{Header: k.head(), Status: core.RunStatusCompleted})
	k.rest()
	if !k.isLink("a.go") {
		t.Errorf("the last name of a reply that ended is no link: %q", k.tt.Texts())
	}
	n := 0
	for _, info := range k.tt.AccessAll() {
		if info.Role == ui.RoleLink && info.Name == "b.go" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("b.go is %d links, want one and the code", n)
	}
}

// The source that is written block by block is the one written at once.
func TestAReplyIsWrittenOnceForEachBlock(t *testing.T) {
	dir := referenceFolder(t, "a.go", "b/a.go", "one.png", "two.png")
	k := newReferenceTalk(t, dir)
	const text = "See a.go and [it](a.go).\n\n![one](one.png)\n\n![two](two.png)\n\n- b/a.go\n- `a.go:2`\n\nIn ![one](one.png) prose.\n\n```\na.go\n```\n\nEnd a.go"
	cv := k.app.convs.byID["s1"]
	k.asks("Which?")
	it := cv.live.Peek().Items()[0]
	var parts, whole *replyReferences
	ui.NewTester(func() { parts, whole = k.app.handing.replyReferences(cv, it), k.app.handing.replyReferences(cv, it) }, 10, 10)
	for end := range len(text) {
		parts.source(text[:end], referenceMode{live: true})
	}
	if got, want := parts.source(text, referenceMode{live: true}), whole.source(text, referenceMode{live: true}); got != want {
		t.Errorf("in parts:\n%s\nat once:\n%s", got, want)
	}
	link := func(name, path string) string {
		return "[" + escaped(name) + "](<file://" + path + "> \"" + escaped(path) + "\")"
	}
	a, picture := filepath.Join(dir, "a.go"), func(name string) string { return "(<file://" + filepath.Join(dir, name) + ">)" }
	want := "See " + link(filepath.Base(dir)+"/a.go", a) + " and [it](<file://" + a + "> \"" + escaped(a) + "\").\n\n" +
		"![one]" + picture("one.png") + "\n![two]" + picture("two.png") + "\n\n- " + link("b/a.go", filepath.Join(dir, "b/a.go"))
	if got := parts.source(text, referenceMode{}); !strings.HasPrefix(got, want) || !strings.Contains(got, " prose.\n\n![]"+picture("one.png")+"\n") || !strings.Contains(got, "```\na.go\n```") {
		t.Errorf("the reply is written as\n%s\nwant it to start with\n%s", got, want)
	}
}

// The find field looks in the words as they were written, so it finds the folder
// of a file whose name alone shows, and marks it.
func TestFindReadsTheWholePath(t *testing.T) {
	dir := referenceFolder(t, "window/chip.go", "shot.png")
	k := newReferenceTalk(t, dir)
	k.hands("In [Image #1] and window/chip.go", contract.Attachment{Label: "Image #1", Path: filepath.Join(dir, "shot.png")})
	k.says("Changed window/chip.go today", 0)
	if !k.isLink("shot.png") || k.isLink("window/chip.go") {
		t.Fatalf("the window shows %q", k.tt.Texts())
	}
	k.tt.Key(ui.Cmd, ui.KeyF)
	k.tt.Type("window/")
	k.rest()
	if !k.shows("of 2") {
		t.Errorf("the field shows %q", k.tt.Texts())
	}
	for nth := range 2 {
		k.linkUnder("window/chip.go", nth)
	}
	if !k.isLink("Image" + chipGlue + "1") {
		t.Errorf("a file does not show the words the field reads: %q", k.tt.Texts())
	}
	k.tt.Key(0, ui.KeyEscape)
	k.rest()
	if !k.isLink("chip.go") || k.isLink("window/chip.go") {
		t.Errorf("the names did not come back: %q", k.tt.Texts())
	}
}

// The line of a file stands after its name in smaller letters, in a reply as in a message
// of the person, and is copied as a path writes it.
func TestTheLineOfAReference(t *testing.T) {
	k := newReferenceTalk(t, referenceFolder(t, "a.go"))
	const words = "See a.go:3 and a.go#L12-L20 now"
	k.asks(words)
	k.says(words, 0)
	const lines = chipGlue + lineMark + "12" + lineTo + "20"
	var drawn []ui.Rect
	for _, a := range k.tt.AccessAll() {
		if a.Role == ui.RoleLink && a.Name == "a.go"+lines {
			drawn = append(drawn, a.Bounds)
		}
	}
	if len(drawn) != 2 {
		t.Fatalf("the links are %v in %q", drawn, k.tt.Texts())
	}
	em := k.app.prefs.bodySize()
	wide := func(text string, size float32) float32 {
		return ui.ShapeText(text, s.Of(chipFont, s.FontSize(size)), 0).Width
	}
	// The place of a link in a reply starts at its icon.
	icon := (inlineIconLead + inlineIcon + inlineIconGap) * em
	for i, want := range []float32{0, icon} {
		want += wide("a.go", em) + wide(lines, em*lineSize)
		if got := drawn[i].W; got < want-2 || got > want+2 {
			t.Errorf("link %d is %v wide, want %v", i, got, want)
		}
	}
	for _, at := range drawn {
		k.tt.SetClipboard("")
		beside := ui.Point{X: at.X + at.W + 20, Y: middle(at).Y}
		k.tt.Drag(beside, ui.Point{X: beside.X + 10, Y: beside.Y})
		if !k.tt.Command("selectAll") || !k.tt.Command("copy") {
			t.Fatal("nothing is selected")
		}
		if got := k.tt.Clipboard(); strings.TrimSpace(got) != "See a.go:3 and a.go:12-20 now" {
			t.Errorf("copied %q", got)
		}
	}
}

// A copy has none of the marks of a reference, also where the selection cuts one in two.
func TestACopyOfAPartOfAReference(t *testing.T) {
	const text = "See a.go" + chipGlue + lineMark + "12" + lineTo + "20 now"
	for from, want := range map[int]string{0: "See a.go:12-20 now", len("See a.go" + "_"): "12–20 now"} {
		data := copyWords([]ui.SelectedText{{Text: text, Start: from, End: len([]rune(text))}})
		if got, err := data.Read(transfer.Text); err != nil || string(got) != want {
			t.Errorf("copied %q from %d with %v, want %q", got, from, err, want)
		}
	}
}

// The name of a file and the lines after it stay on one line at every width of the window,
// in a reply as in a message of the person.
func TestTheLinesOfAReferenceStayWithItsName(t *testing.T) {
	const narrow, wide, step = 400, 640, 4
	k := newReferenceTalk(t, referenceFolder(t, "routes.go"))
	const words = "The routes of the orders end at routes.go:150-152, which is near the end of the file"
	k.asks(words)
	k.says(words, 0)
	for width := float32(narrow); width < wide; width += step {
		k.tt.Resize(width, 700)
		k.rest()
		links := 0
		for _, a := range k.tt.AccessAll() {
			if a.Role != ui.RoleLink {
				continue
			}
			links++
			if a.Bounds.H > 2*k.app.prefs.bodySize() {
				t.Errorf("%q is on two lines in a window %v wide", a.Name, width)
			}
		}
		if links != 2 {
			t.Fatalf("%d links in a window %v wide, want 2", links, width)
		}
	}
}

// The person's message names its files and addresses as a reply does.
func TestAMessageOpensItsReferences(t *testing.T) {
	dir := referenceFolder(t, "window/chip.go", "report.html")
	k := newReferenceTalk(t, dir)
	k.hands("请看[File #1]、window/chip.go:9和 https://example.com/x，[here](https://example.com/y)。", contract.Attachment{Label: "File #1", Path: filepath.Join(dir, "report.html")})
	for _, name := range []string{"report.html", "chip.go" + chipGlue + lineMark + "9", "https://example.com/x", "here"} {
		k.tt.ClickAt(middle(k.link(name)))
	}
	k.wantPreviewed("on a press", "report.html", "window/chip.go, line 9")
	if got := k.tt.OpenedURLs(); !slices.Equal(got, []string{"https://example.com/x", "https://example.com/y"}) {
		t.Errorf("the browser opens %q", got)
	}
	k.tt.RightClickAt(middle(k.link("report.html")))
	if got := k.tt.Menu(); slices.Contains(got, "Add to follow-up") || !slices.Contains(got, "Copy path") {
		t.Errorf("the menu of a file that was sent has %q", got)
	}
}

// Pictures of the folder show under the words of a reply, two side by side where
// there is room, and a press shows the file. One from the web is a link.
func TestAReplyShowsItsPictures(t *testing.T) {
	k := newReferenceTalk(t, referenceFolder(t, "before.png", "after.png"))
	k.asks("Show me")
	k.says("Here:\n\n![Before it](before.png)\n\n![](after.png)\n\n![far](https://example.com/far.png) ![gone](gone.png)", 0)
	at := func(name string) ui.Rect {
		t.Helper()
		info, ok := k.tt.AccessByRole(ui.RoleButton, name)
		if !ok {
			t.Fatalf("no picture %q in %q", name, k.tt.Texts())
		}
		return info.Bounds
	}
	k.until("the pictures are made", func() bool {
		return len(k.app.thumbs.made) == 2 && !slices.ContainsFunc(k.app.thumbs.order, func(key string) bool { return k.app.thumbs.made[key].source.Peek() == nil })
	})
	before, after := at("before.png"), at("after.png")
	if before.Y != after.Y || before.X+before.W > after.X || before.W != 80 || before.H != 40 {
		t.Errorf("the pictures are at %v and %v", before, after)
	}
	if !k.shows("Before it") {
		t.Errorf("the words of a picture do not show: %q", k.tt.Texts())
	}
	k.tt.ClickAt(middle(after))
	k.wantPreviewed("on a press", "after.png")
	k.tt.RightClickAt(middle(before))
	if err := k.tt.ChooseMenuItem("Add to follow-up"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(k.added, []string{"before.png"}) {
		t.Errorf("the window adds %q", k.added)
	}
	if !k.isLink("far") || !k.isLink("gone") || len(k.app.thumbs.made) != 2 {
		t.Errorf("the window made %d pictures and shows %q", len(k.app.thumbs.made), k.tt.Texts())
	}
}

// Large pictures stand over each other in a narrow window.
func TestPicturesStackInANarrowWindow(t *testing.T) {
	dir := referenceFolder(t)
	for _, name := range []string{"a.png", "b.png"} {
		writePNG(t, filepath.Join(dir, name), image.NewRGBA(image.Rect(0, 0, 900, 600)))
	}
	k := newReferenceTalk(t, dir)
	k.asks("Show me")
	k.says("![](a.png) ![](b.png)", 0)
	sides := func() (a, b ui.Rect) {
		for name, to := range map[string]*ui.Rect{"a.png": &a, "b.png": &b} {
			info, ok := k.tt.AccessByRole(ui.RoleButton, name)
			if !ok {
				t.Fatalf("no picture %q", name)
			}
			*to = info.Bounds
		}
		return a, b
	}
	if a, b := sides(); a.Y != b.Y || a.X+a.W > b.X {
		t.Errorf("with room the pictures are at %v and %v", a, b)
	}
	k.tt.Resize(440, rigHeight)
	k.rest()
	if a, b := sides(); a.Y+a.H > b.Y || a.X != b.X || a.W < pictureNarrow {
		t.Errorf("in a narrow window the pictures are at %v and %v", a, b)
	}
}

// TestSnapshotReferences draws references in both appearances.
func TestSnapshotReferences(t *testing.T) {
	dir := referenceFolder(t, "site/index.html", "docs/README.md", "window/chip.go", "cmd/chip.go", "before.png", "after.png", "data.json", "style.css", "app.ts")
	k := newReferenceTalk(t, dir)
	k.hands("请对比[Image #1]和[File #2]，参考 docs/README.md:12 与 https://example.com/design。",
		contract.Attachment{Label: "Image #1", Path: filepath.Join(dir, "before.png"), Note: "PNG image, 80×40 pixels"}, contract.Attachment{Label: "File #2", Path: filepath.Join(dir, "site/index.html")})
	k.says("Changed `window/chip.go:12` and cmd/chip.go, see [the page](site/index.html) and [Image #1].\n\n- **docs/README.md** says why\n- data.json, style.css and app.ts\n- [guide](https://example.com/guide), `go test ./...`\n\n![Before](before.png)\n\n![After](after.png)", 0)
	k.until("the pictures are made", func() bool { return len(k.app.thumbs.made) > 1 })
	snap(t, "references", rigWidth, rigHeight, k.app.View)
}

func TestReferenceKeepsItsOriginalFolder(t *testing.T) {
	k := newReferenceTalk(t, referenceFolder(t, "same.md"))
	k.asks("Check same.md")
	k.says("See [the file](same.md)", 0)
	other := referenceFolder(t, "same.md")
	k.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task", Workspace: other}})
	k.rest()
	k.tt.ClickAt(middle(k.link("the file")))
	k.wantPreviewed("after changing folders", "same.md")
}
