package window

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// wideCell is the long last cell of wideTable.
const wideCell = "O(φⁿ), about 1.6ⁿ calls, so it grows very fast and is unusable past n = 45"

// wideTable is a reply whose table of three columns is wider than the
// reading column when its cells do not wrap.
const wideTable = "Both give the same numbers.\n\n" +
	"| | Iterative (`fibIter`) | Recursive (`fibRec`) |\n" +
	"|---|---|---|\n" +
	"| Time | O(n) | " + wideCell + " |\n" +
	"| Memory | O(1) | O(n) call-stack depth |\n"

// manyColumns is a reply whose table cannot fit the reading column even
// with its cells wrapped.
const manyColumns = "| A | B | C | D | E | F | G | H | I | J |\n" +
	"|---|---|---|---|---|---|---|---|---|---|\n" +
	"| alpha beta | gamma delta | epsilon zeta | eta theta | iota kappa | lambda mu | nu xi | omicron pi | rho sigma | tau upsilon |\n"

// replyConversation is the sample App with a conversation whose one reply
// is text.
func replyConversation(t *testing.T, text string) *App {
	t.Helper()
	ctx := context.Background()
	session, err := core.NewSession(ctx, core.WithModel(testkit.NewFakeModel(testkit.Text(text))))
	if err != nil {
		t.Fatal(err)
	}
	recorder := testkit.RecordEvents(session)
	if _, err := session.Prompt(ctx, models.UserMessage("Compare the two.")); err != nil {
		t.Fatal(err)
	}
	if err := session.Close(ctx); err != nil {
		t.Fatal(err)
	}
	a := sampleApp()
	cv := newConversation("s2", func() {})
	for _, e := range recorder.Events() {
		cv.live.Peek().Apply(e)
	}
	a.convs.byID["s2"] = cv
	a.convs.selected.Set("s2")
	return a
}

func TestSnapshotWideTable(t *testing.T) {
	for name, text := range map[string]string{"wide-table": wideTable, "many-columns": manyColumns} {
		a := replyConversation(t, text)
		a.room.overviewShown.Set(true)
		snap(t, name, narrowWidth, snapHeight, a.View)
	}
}

// rightOf is the right edge of the box of the text s, in the window.
func rightOf(t *testing.T, tt *ui.Tester, s string) float32 {
	t.Helper()
	r, ok := tt.Find(s)
	if !ok {
		t.Fatalf("%q does not show: %q", s, tt.Texts())
	}
	return r.X + r.W
}

// narrowWidth is the width of a window whose reading column, beside the
// Overview pane, is narrower than columnWidth.
const narrowWidth = 1000

// A table fits the reading column, narrowed by the Overview pane, with its
// cells wrapped; one of too many columns to fit scrolls sideways in it.
func TestATableFitsTheColumn(t *testing.T) {
	for _, c := range []struct {
		text, last string
		fits       bool
	}{{wideTable, wideCell, true}, {manyColumns, "tau upsilon", false}} {
		a := replyConversation(t, c.text)
		a.room.overviewShown.Set(true)
		tt := ui.NewTesterWith(a.View, narrowWidth, snapHeight, ui.TesterOptions{})
		tt.Advance(snapSettle)
		// The person's message ends at the column's right edge. Text cut
		// there ends at the edge; text in a table that fits ends inside its
		// cell's padding.
		edge := rightOf(t, tt, "Compare the two.")
		if got := rightOf(t, tt, c.last); (got < edge) != c.fits {
			t.Errorf("%q ends at %v, the column at %v, want it to fit: %v", c.last, got, edge, c.fits)
		}
	}
}

// A cell is measured with its bold words in the weight they are drawn in, also
// where code stands among them, and what follows them in its own.
func TestABoldCellIsMeasuredBold(t *testing.T) {
	th := markdownTheme()
	width := func(cell string) float32 {
		return measureTables("| A |\n|---|\n| "+cell+" |\n", th)[0][0]
	}
	plain, bold := width("wide words of a cell"), width("**wide words of a cell**")
	if bold <= plain {
		t.Errorf("a bold cell is %v wide, and a plain one %v", bold, plain)
	}
	if part := width("**wide words** of a cell"); part <= plain || part >= bold {
		t.Errorf("a cell that is bold in part is %v wide, want it between %v and %v", part, plain, bold)
	}
}

// lastCellEnds is where the last cell of a table ends in windows of several
// widths, in the first of which the App is open already.
func lastCellEnds(t *testing.T, tt *ui.Tester) []float32 {
	t.Helper()
	var ends []float32
	for _, width := range []int{900, narrowWidth, 1100} {
		tt.Resize(float32(width), snapHeight)
		tt.Advance(snapSettle)
		ends = append(ends, rightOf(t, tt, wideCell))
	}
	return ends
}

// A table that arrived piece by piece is as wide as the same table opened whole.
func TestAStreamedTableFitsTheColumn(t *testing.T) {
	whole := replyConversation(t, wideTable)
	whole.room.overviewShown.Set(true)
	want := lastCellEnds(t, ui.NewTesterWith(whole.View, narrowWidth, snapHeight, ui.TesterOptions{}))

	a := replyConversation(t, wideTable)
	a.room.overviewShown.Set(true)
	done := a.convs.byID["s2"].live.Peek()
	cv := newConversation("s2", func() {})
	a.convs.byID["s2"] = cv
	tt := ui.NewTesterWith(a.View, narrowWidth, snapHeight, ui.TesterOptions{})
	apply := func(e core.Event) {
		cv.live.Peek().Apply(e)
		cv.live.Notify()
		tt.Frame()
	}
	for _, e := range streamedReply(t, done.Items()[0].Text, wideTable) {
		apply(e)
	}
	tt.Advance(snapSettle)
	if got := lastCellEnds(t, tt); !slices.Equal(got, want) {
		t.Errorf("the streamed table ends at %v, and the one opened whole at %v", got, want)
	}
}

// streamedReply is the Events of a Run in which the model answers prompt with
// text, a line at a time.
func streamedReply(t *testing.T, prompt, text string) []core.Event {
	t.Helper()
	ctx := t.Context()
	session, err := core.NewSession(ctx, core.WithModel(testkit.NewFakeModel(testkit.Text(text))))
	if err != nil {
		t.Fatal(err)
	}
	recorder := testkit.RecordEvents(session)
	if _, err := session.Prompt(ctx, models.UserMessage(prompt)); err != nil {
		t.Fatal(err)
	}
	if err := session.Close(ctx); err != nil {
		t.Fatal(err)
	}
	var events []core.Event
	streamed := false
	for _, e := range recorder.Events() {
		delta, ok := e.(core.TextDelta)
		if !ok {
			events = append(events, e)
			continue
		}
		if streamed {
			continue
		}
		streamed = true
		for line := range strings.SplitAfterSeq(text, "\n") {
			delta.Text = line
			events = append(events, delta)
		}
	}
	return events
}

// The tables of an open conversation are fitted anew for another text size.
func TestATableFitsAnotherTextSize(t *testing.T) {
	for _, size := range []string{textSmall, textLarge} {
		opened := replyConversation(t, wideTable)
		opened.prefs.choose(lookText, size)
		want := lastCellEnds(t, ui.NewTesterWith(opened.View, narrowWidth, snapHeight, ui.TesterOptions{}))
		a := replyConversation(t, wideTable)
		tt := ui.NewTesterWith(a.View, narrowWidth, snapHeight, ui.TesterOptions{})
		tt.Advance(snapSettle)
		a.prefs.choose(lookText, size)
		if got := lastCellEnds(t, tt); !slices.Equal(got, want) {
			t.Errorf("in %s text, chosen while it shows, the table ends at %v, and at %v opened so", size, got, want)
		}
	}
}
