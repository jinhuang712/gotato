package window

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// A file shows over a new conversation too, and Escape and its button give the
// draft back as it was: its words, what was selected in them, and the keyboard.
func TestAPreviewGivesTheDraftBack(t *testing.T) {
	for name, leave := range map[string]func(p *previewed){
		"Escape":     func(p *previewed) { p.tt.Key(0, ui.KeyEscape); settle(p.tt) },
		"its button": func(p *previewed) { p.press("Close preview") },
	} {
		t.Run(name, func(t *testing.T) {
			p := newPreviewed(t)
			if p.app.convs.currentPeek() != nil {
				t.Fatal("a conversation is open")
			}
			p.tt.Type("compare these two")
			p.app.draft.field.SetTextSelection(8, 13)
			p.preview(p.file("notes.md", "# Lease\n\nSigned in *May*."), 0, "Signed in May.")
			if p.typing() {
				t.Error("the composer has the focus under the file")
			}
			p.tt.Type("lost")
			leave(p)
			if got := p.app.panes.shown(); got != paneBody || !p.typing() {
				t.Fatalf("the window shows %v, with the focus in the composer %v", got, p.typing())
			}
			if from, to := p.app.draft.field.TextSelection(); p.app.draft.Peek() != "compare these two" || from != 8 || to != 13 {
				t.Errorf("the draft is %q with %d to %d selected", p.app.draft.Peek(), from, to)
			}
			if len(p.opened)+len(p.revealed) != 0 {
				t.Errorf("the system was given %q and %q", p.opened, p.revealed)
			}
		})
	}
}

// A file over a conversation leaves it where the person read, and Escape, also one
// that is held, closes the file and stops no Run.
func TestAPreviewLeavesTheConversationAlone(t *testing.T) {
	p := newPreviewed(t)
	p.tt.Resize(rigWidth, shortHeight)
	p.alone()
	p.sampleUntil(lastToolResult)
	p.tt.Scroll(ui.Point{X: rigWidth / 2, Y: headerHeight + scrollUp}, 0, -scrollUp)
	p.tt.Advance(ended)
	cv := p.app.convs.byID["s1"]
	if cv.view.list.AtEnd() || !cv.live.Peek().Run().Running {
		t.Fatal("the conversation is at its end, or no Run goes on")
	}
	first, _ := cv.view.list.Visible()
	p.preview(p.file("main.go", "package main\n"), 1, "package main")
	p.tt.KeyPress(0, ui.KeyEscape)
	for range 3 {
		p.tt.KeyRepeat(0, ui.KeyEscape)
	}
	p.tt.KeyRelease(0, ui.KeyEscape)
	settle(p.tt)
	if got := p.app.panes.shown(); got != paneBody {
		t.Fatalf("the window shows %v", got)
	}
	if got, _ := cv.view.list.Visible(); got != first || cv.view.list.AtEnd() {
		t.Errorf("the conversation is at row %d, want %d", got, first)
	}
	if stops := p.daemon.count(func() int { return p.daemon.aborts }); stops != 0 || !cv.live.Peek().Run().Running {
		t.Errorf("the Run was stopped %d times", stops)
	}
}

// An Escape that is held past the menu it dismissed leaves the file open.
func TestAHeldEscapeLeavesThePreviewOpen(t *testing.T) {
	p := newPreviewed(t)
	p.preview(p.file("main.go", "package main\n"), 0, "package main")
	// The system takes the press that dismisses its menu, and the window hears the rest.
	p.tt.KeyRepeat(0, ui.KeyEscape)
	p.tt.KeyRelease(0, ui.KeyEscape)
	settle(p.tt)
	if got := p.app.panes.shown(); got != paneInspection {
		t.Fatalf("the window shows %v", got)
	}
	p.tt.Key(0, ui.KeyEscape)
	p.wantPane("another Escape", paneBody)
}

// A card opens from a file as from anywhere, with its own heading and way back.
func TestACardOpensOverAPreview(t *testing.T) {
	p := newPreviewed(t)
	p.running()
	p.preview(p.file("main.go", "package main\n"), 0, "package main")
	p.app.ToggleContext()
	settle(p.tt)
	if !p.shows("Context") || p.shows("package main") {
		t.Fatalf("the window shows %q", p.tt.Texts())
	}
	if _, ok := p.tt.AccessNamed("Collapse to card"); !ok {
		t.Error("the card has no way back")
	}
	p.tt.Key(0, ui.KeyEscape)
	p.wantPane("Escape on the card", paneBody)
}

// Markdown shows as a page, and as it is written on demand. It fetches nothing, and a
// press on a link opens an address of the web alone.
func TestAPreviewOfMarkdown(t *testing.T) {
	p := newPreviewed(t)
	p.preview(p.file("notes.md", strings.Join([]string{
		"# Lease", "", "Signed in *May*.", "", "![a plan](https://example.org/plan.png)", "",
		"[script](file:///bin/ls) [app](javascript:alert(1)) [site](https://example.org/)", "",
	}, "\n")), 0, "Signed in May.")
	if p.shows("# Lease") || !p.shows("a plan") {
		t.Errorf("the page shows %q", p.tt.Texts())
	}
	for _, link := range []string{"script", "app", "site"} {
		p.press(link)
	}
	if got := p.tt.OpenedURLs(); !slices.Equal(got, []string{"https://example.org/"}) {
		t.Errorf("the links opened %q", got)
	}
	p.press("View source")
	if !p.shows("Signed in *May*.") || !p.shows("# Lease") {
		t.Errorf("the source shows %q", p.tt.Texts())
	}
	p.press("View rendered")
	if !p.shows("Signed in May.") || p.shows("# Lease") {
		t.Errorf("the page shows %q again", p.tt.Texts())
	}
}

// HTML shows as it is written, and only a press gives it to the browser, unless it is
// gone by then.
func TestAPreviewOfHTML(t *testing.T) {
	p := newPreviewed(t)
	page := p.file("report.html", "<h1>Report</h1>\n<script>alert(1)</script>\n")
	p.preview(page, 0, "<script>alert(1)</script>")
	if len(p.opened) != 0 {
		t.Fatalf("the browser was given %q", p.opened)
	}
	p.press("Open in browser")
	p.until("the browser", func() bool { return len(p.opened) > 0 })
	if !slices.Equal(p.opened, []string{page.Path}) || len(p.revealed) != 0 || !p.shows("<h1>Report</h1>") {
		t.Errorf("opened %q and revealed %q under %q", p.opened, p.revealed, p.tt.Texts())
	}
	if err := os.Remove(page.Path); err != nil {
		t.Fatal(err)
	}
	p.press("Open in browser")
	p.until("the problem", func() bool { return p.shows("Could not open report.html: it was moved or deleted.") })
	if len(p.opened) != 1 {
		t.Errorf("the browser was given %q", p.opened)
	}
	p.preview(p.file("page.vue", "<template></template>"), 0, "<template></template>")
	if _, ok := p.tt.AccessNamed("Open in browser"); ok {
		t.Error("a source that is no page offers the browser")
	}
}

// numberedSource is a source of lines that say their number.
func numberedSource(lines int) string {
	var text strings.Builder
	for i := range lines {
		text.WriteString("line " + strconv.Itoa(i+1) + "\n")
	}
	return text.String()
}

// A file opens at the line it was asked for, marked, and says so when it has none.
// A line is one of the source, so it shows a page of Markdown as it is written.
func TestAPreviewOpensAtALine(t *testing.T) {
	for _, name := range []string{"main.go", "notes.md", "page.html", "task.log"} {
		t.Run(name, func(t *testing.T) {
			p := newPreviewed(t)
			p.preview(p.file(name, numberedSource(900)), 640, "line 640")
			if p.shows("line 1\n") {
				t.Error("the file shows its start")
			}
			row, ok := p.tt.AccessNamed("Line 640")
			if !ok || row.Bounds.H != codePitch {
				t.Fatalf("the line has no mark: %+v", row)
			}
			middle := row.Bounds.Y + row.Bounds.H/2
			if middle < rigHeight/3 || middle > rigHeight*2/3 {
				t.Errorf("the line is at %v of %v", middle, rigHeight)
			}
			img, x := p.tt.Image(), int(row.Bounds.X+row.Bounds.W/2)
			if img.At(x, int(middle)) == img.At(x, int(middle)+codePitch) {
				t.Error("the line looks as the one under it")
			}
		})
	}
	p := newPreviewed(t)
	f := p.file("main.go", numberedSource(3))
	p.preview(f, 9, "Line 9 is past the last line here")
	if !p.shows("line 1") {
		t.Errorf("the file shows %q", p.tt.Texts())
	}
	for _, line := range []int{0, -4} {
		p.preview(f, line, "line 3")
		if p.shows("past the last line") || p.shows("Line ") {
			t.Errorf("line %d: the file shows %q", line, p.tt.Texts())
		}
	}
}

// The lines of a source are copied as they are written, without their numbers.
func TestASourceIsCopiedAsWritten(t *testing.T) {
	p := newPreviewed(t)
	p.preview(p.file("main.go", "func a() {\n\treturn // 界\n\n}\n"), 0, "func a() {")
	box, ok := p.tt.Find("func a() {")
	if !ok {
		t.Fatal("no first line")
	}
	p.tt.Press(ui.Point{X: box.X + 2, Y: box.Y + box.H/2}, 0)
	p.tt.Release(ui.Point{X: box.X + 2, Y: box.Y + box.H/2})
	p.tt.Key(ui.Cmd, ui.KeyA)
	p.tt.Key(ui.Cmd, ui.KeyC)
	if got := p.tt.Clipboard(); got != "func a() {\n\treturn // 界\n\n}" {
		t.Errorf("copied %q", got)
	}
}

// A long text shows its start and says so, a line of it that is longer than can be
// laid out is cut, and Markdown too long to lay out shows as it is written.
func TestAPreviewOfALongText(t *testing.T) {
	p := newPreviewed(t)
	p.preview(p.file("task.log", strings.Repeat("a line of the log\n", previewText/9)), 0, "Showing the start of 4.2 MB")
	p.preview(p.file("bundle.js", strings.Repeat("x", 3*outputLine)), 0, strings.Repeat("x", outputLine)+"…")
	if p.shows("Showing the start") {
		t.Error("a file that was read whole shows as a part")
	}
	p.preview(p.file("book.md", strings.Repeat("some *words* here\n\n", previewRendered/16)), 0, "some *words* here")
	if _, ok := p.tt.AccessNamed("View rendered"); ok || !p.shows("Too long to show rendered") {
		t.Error("Markdown that is too long offers to be laid out")
	}
}

// A cover that fills a reply must not shrink when opened on a 2x display.
func TestFitAndActualSizeOnRetina(t *testing.T) {
	p := newPreviewed(t)
	p.tt.SetScale(2)
	const width, height = 840, 474
	shot := p.file("cover.png", string(pngOf(t, width, height, rust)))
	p.opens(shot, "cover.png")
	fit := painted(p.tt.Image(), rust)
	if fit.Dx() <= width || fit.Dx() > 2*width || fit.Dy() <= height || fit.Dy() > 2*height {
		t.Fatalf("the fitted cover occupies %v pixels", fit)
	}
	p.press("Actual size")
	if got := painted(p.tt.Image(), rust); got.Dx() != width || got.Dy() != height {
		t.Errorf("actual size occupies %v pixels", got)
	}
	p.press("Fit to window")
	if got := painted(p.tt.Image(), rust); got != fit {
		t.Errorf("fit changed from %v to %v", fit, got)
	}
}
