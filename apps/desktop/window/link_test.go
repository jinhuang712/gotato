package window

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

// A click on a link of a reply, written as Markdown or as a bare address,
// opens it in the browser.
func TestAClickOnALinkOpensTheBrowser(t *testing.T) {
	a := replyConversation(t, "Read [the guide](https://example.com/guide).\n\nhttps://example.com/bare\n")
	tt := ui.NewTesterWith(a.View, rigWidth, rigHeight, ui.TesterOptions{})
	settle(tt)
	for _, text := range []string{"Read " + iconed("the guide."), iconed("https://example.com/bare")} {
		box, ok := tt.Find(text)
		if !ok {
			t.Fatalf("%q does not show: %q", text, tt.Texts())
		}
		// Past the word "Read", on the link's own text.
		tt.ClickAt(ui.Point{X: box.X + linkInset, Y: box.Y + box.H/2})
	}
	want := []string{"https://example.com/guide", "https://example.com/bare"}
	if got := tt.OpenedURLs(); !slices.Equal(got, want) {
		t.Errorf("the clicks opened %q, want %q", got, want)
	}
}

// linkInset is how far into the paragraphs of the test a click lands, in
// points: past the word "Read" and before the end of either link.
const linkInset = 60
