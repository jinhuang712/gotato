package window

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
)

const (
	costTestWidth  = 1480
	costTestHeight = 1100
	peakRow        = "Request 10: " + raceCommand
)

func recordCostRig(t *testing.T) *cardRig {
	t.Helper()
	return costRig(t, costRecord, costTestWidth, costTestHeight)
}

// lit reports whether a row of the list has the ground of the cursor.
func (r *cardRig) lit(row string) bool {
	r.t.Helper()
	settle(r.tt)
	box := r.mustFind(row)
	at := func(y float32) [3]uint8 {
		c := r.tt.Image().RGBAAt(int(box.X+box.W/2), int(y))
		return [3]uint8{c.R, c.G, c.B}
	}
	ground := at(box.Y + 4)
	lit := lightColors.fill2.Over(lightColors.canvas)
	ink := [3]uint8{lit.R, lit.G, lit.B}
	return ground == ink
}

// inPane reports whether what is labeled stands whole under what stays in view.
func (r *cardRig) inPane(name string, height float32) bool {
	r.t.Helper()
	head, box := r.mustFind("Requests"), r.mustFind(name)
	return box.Y > head.Y && box.Y+box.H <= height-contextInset
}

// The view opens on the whole conversation, the total the same as the card's.
func TestCostViewOpens(t *testing.T) {
	r := recordCostRig(t)
	r.saysAll("By pricing", "By content", money(r.app.usage.cost.Peek().Total), "Total cost", "$2.05 saved", "Cache hit", "773,300 tokens", "Not cached", "Cache write", "Output",
		"Tool results", "User input", "History", "Instructions", "Estimated", "Cost over time $1.00", "Cumulative", "Peak · "+raceCommand, "Newest first", "24", "Check that Escape keeps my draft", "60,030", "$0.033")
	r.saysNone("Compaction", "Price not known", "Cache miss", "Messages")
}

// A conversation that wrote nothing to the cache has no such kind.
func TestCostWithoutWrites(t *testing.T) {
	steps := slices.Clone(costRecord)
	for i := range steps {
		steps[i].fresh, steps[i].write = steps[i].fresh+steps[i].write, 0
	}
	r := costRig(t, steps, costTestWidth, costTestHeight)
	r.saysAll("Not cached")
	r.saysNone("Cache write")
}

// The pointer on either chart moves the cursor of both and lights the row. The
// headings and the legend say that request, and go back as the pointer leaves.
func TestCostCursor(t *testing.T) {
	r := recordCostRig(t)
	series, _ := recordCosts(t, costRecord)
	const row = "Request 20: Run all desktop checks"
	for _, chart := range []string{"Per request chart", "Cumulative chart"} {
		if r.lit(row) {
			t.Errorf("%s: the row is lit without the cursor", chart)
		}
		r.tt.MoveTo(r.costPoint(chart, 20, 24))
		r.saysAll("Cost over time $0.864", "Cumulative · 09:31:00", "Per request $0.103", "$0.015", "$0.048", "$0.013", "$0.028")
		for _, content := range series.contents {
			r.saysAll(content.name, series.text(series.at(20).contents[content.kind]))
		}
		if !r.lit(row) {
			t.Errorf("%s: the row is not lit", chart)
		}
		r.tt.MoveTo(ui.Point{X: 5, Y: 5})
		r.saysAll("Cost over time $1.00")
		r.saysNone("Cumulative · 09:31:00", "Per request $0.103")
	}
	if info, ok := r.tt.AccessNamed("Cost charts"); !ok || info.Value != "Total $1.00" {
		t.Errorf("the charts say %q", info.Value)
	}
}

// The legend of all contents stays in the column at every width, with the amounts
// that the cursor adds to it.
func TestCostLegendFits(t *testing.T) {
	r := costRig(t, compactedRecord(), costTestWidth, costTestHeight)
	for width := float32(rigWidth); width <= costTestWidth; width += 20 {
		r.tt.Resize(width, costTestHeight)
		settle(r.tt)
		r.tt.MoveTo(r.costPoint("Cumulative chart", 10, 26))
		settle(r.tt)
		chart := r.mustFind("Cumulative chart")
		for _, info := range r.tt.AccessAll() {
			box := info.Bounds
			if info.Name != "User input" && info.Value != "User input" {
				continue
			}
			if box.X+box.W+gapTight+costLegend > chart.X+chart.W+1 {
				t.Errorf("at %v the legend ends at %v, the chart at %v", width, box.X+box.W+costLegend, chart.X+chart.W)
			}
		}
	}
}

// inked reports whether a chart shows a color, given as red, green and blue, near
// a height, a fraction of its curve, at request i of n.
func (r *cardRig) inked(name string, i, n int, height float32, want [3]int) bool {
	r.t.Helper()
	at := r.costPoint(name, i, n)
	area := trendRoom{costGutter, costGutter, trendFoot}.area(r.mustFind(name))
	img := r.tt.Image()
	// A dashed line shows within one dash and the room after it.
	const wide, high = compactionDash + compactionApart, 5
	for i := range wide * high {
		c := img.RGBAAt(int(at.X)+i%wide-wide/2, int(area.Y+area.H*(1-height))+i/wide-high/2)
		if max(math.Abs(float64(int(c.R)-want[0])), math.Abs(float64(int(c.G)-want[1])), math.Abs(float64(int(c.B)-want[2]))) < 12 {
			return true
		}
	}
	return false
}

// Under the total runs a line for every content, in the color of its bar, and the
// one of the compactions only when there was one.
func TestCostContentLines(t *testing.T) {
	inks := [contentKinds][3]int{{0x9f, 0x65, 0x7b}, {0x89, 0xb0, 0xdf}, {0xcf, 0x7f, 0x56}, {0x4f, 0x5a, 0x2a}, {0xa8, 0xa8, 0xa8}, {0x54, 0x48, 0xa8}}
	for name, steps := range map[string][]costStep{"record": costRecord, "compacted": compactedRecord()} {
		r := costRig(t, steps, costTestWidth, costTestHeight)
		r.tt.SetScale(1)
		settle(r.tt)
		series, _ := recordCosts(t, steps)
		plot, n := newCostPlot(series), len(series.requests)
		for kind, curve := range plot.contents {
			if (curve == nil) != (kind == contentCompaction && name == "record") {
				t.Fatalf("%s: %s has the line %v", name, contentNames[kind], curve)
			}
			if curve == nil {
				continue
			}
			seen := 0
			for i := n - 6; i < n; i++ {
				if r.inked("Cumulative chart", i, n, curve.ys[i-1], inks[kind]) {
					seen++
				}
			}
			if seen < 4 {
				t.Errorf("%s: the line of %s shows at %d of 6 requests", name, contentNames[kind], seen)
			}
		}
	}
}

// The pointer on a row moves the cursor of the charts, from row to row and off
// the list.
func TestCostRowMovesTheCursor(t *testing.T) {
	r := recordCostRig(t)
	over := func(name string) {
		box := r.mustFind(name)
		r.tt.MoveTo(ui.Point{X: box.X + box.W/2, Y: box.Y + box.H/2})
		settle(r.tt)
	}
	over("Request 24: Check that Escape keeps my draft")
	r.saysAll("Per request $0.033", "Cumulative · 09:35:00")
	over("Request 23: go test ./window -run TestRestoreDraft")
	r.saysAll("Per request $0.028", "Cumulative · 09:34:00")
	r.tt.MoveTo(ui.Point{X: 5, Y: 5})
	r.saysNone("Cumulative · 09:34:00")
}

// A click on a bar unfolds its request, brings it into view under the bars and
// keeps the cursor there, until a second click lets both go.
func TestCostClickReveals(t *testing.T) {
	const height = 760
	r := costRig(t, costRecord, costTestWidth, height)
	r.tt.ClickAt(r.costPoint("Per request chart", 3, 24))
	r.saysAll("Reply #3 · 09:14:00 · "+pricedName, "Read · /dev/gotato/window/conversation.go", "Per request $0.030")
	const row = "Request 3: Read · window/conversation.go"
	if !r.inPane(row, height) || !r.inPane("Reply #3 · 09:14:00 · "+pricedName, height) || !r.lit(row) {
		t.Errorf("the row stands at %v", r.mustFind(row))
	}
	if chart := r.mustFind("Per request chart"); chart.Y < contextHeaderHeight {
		t.Errorf("the bars went out of view, to %v", chart)
	}
	r.tt.MoveTo(r.costPoint("Per request chart", 20, 24))
	r.saysAll("Per request $0.030")
	r.click(row)
	r.saysNone("Reply #3 · 09:14:00 · " + pricedName)
}

// One request is unfolded at a time.
func TestCostUnfoldsOne(t *testing.T) {
	r := recordCostRig(t)
	r.click("Request 24: Check that Escape keeps my draft")
	r.saysAll("Reply #24 · 09:35:00 · "+pricedName, "59,550 tokens")
	r.click("Request 23: go test ./window -run TestRestoreDraft")
	r.saysAll("Reply #23 · 09:34:00 · " + pricedName)
	r.saysNone("Reply #24 · 09:35:00 · " + pricedName)
}

// Peak leads to the request with the highest amount, whatever the length of the
// list, and does not close it again.
func TestCostPeak(t *testing.T) {
	r := recordCostRig(t)
	for range 2 {
		r.click("Peak request")
		r.saysAll("Reply #10 · 09:21:00 · "+pricedName, "Per request $0.139")
		if !r.inPane(peakRow, costTestHeight) {
			t.Errorf("the peak stands at %v", r.mustFind(peakRow))
		}
		r.tt.Scroll(ui.Point{X: 800, Y: 400}, 0, -4000)
		settle(r.tt)
	}
	many := costRig(t, manyCosts(2000), costTestWidth, costTestHeight)
	made := many.tt.Stats().Made
	many.click("Peak request")
	row := "Request 670: go test ./window -run TestAttachments"
	if !many.inPane(row, costTestHeight) || !many.lit(row) {
		t.Errorf("the peak of 2,000 stands at %v", many.mustFind(row))
	}
	if made > 4000 {
		t.Errorf("2,000 requests make %d elements", made)
	}
}

// The button turns the order of the list, and the unfolded request stays in view.
func TestCostSort(t *testing.T) {
	r := recordCostRig(t)
	r.click("Newest first")
	r.saysAll("Highest cost")
	first, second := r.mustFind(peakRow), r.mustFind("Request 20: Run all desktop checks")
	if first.Y >= second.Y || second.Y-first.Y > requestTall+1 {
		t.Errorf("the highest stand at %v and %v", first, second)
	}
	r.click(peakRow)
	r.click("Highest cost")
	r.saysAll("Newest first", "Reply #10 · 09:21:00 · "+pricedName)
	if !r.inPane(peakRow, costTestHeight) {
		t.Errorf("after the turn the request stands at %v", r.mustFind(peakRow))
	}
}

// The tool results unfold to the tools.
func TestCostToolResults(t *testing.T) {
	r := recordCostRig(t)
	r.saysNone("Bash", "Web search")
	r.click("Tool results")
	r.saysAll("Read", "Bash", "Edit", "Web search", "Github review issue")
	r.click("Tool results")
	r.saysNone("Bash")
}

// A compaction has a content, a bar and a row, and one that failed says so.
func TestCostCompactions(t *testing.T) {
	r := costRig(t, compactedRecord(), costTestWidth, 1600)
	r.saysAll(money(r.app.usage.cost.Peek().Total), "Compaction", "Compaction · Segment #1", "Compaction (failed)", "26")
	r.tt.MoveTo(r.costPoint("Per request chart", 19, 26))
	r.saysAll("Per request $0.042")
	r.click("Request 19: Compaction (failed)")
	r.saysAll("Compaction · 09:28:40 · " + pricedName)
}

// The arrows step the cursor from the last request, and Enter unfolds the one it
// is on.
func TestCostKeys(t *testing.T) {
	r := recordCostRig(t)
	r.key(0, ui.KeyLeft)
	r.saysAll("Cumulative · 09:34:00")
	r.key(0, ui.KeyEnter)
	r.saysAll("Reply #23 · 09:34:00 · " + pricedName)
	r.key(0, ui.KeyLeft)
	r.saysAll("Cumulative · 09:33:00")
	r.saysNone("Reply #23 · 09:34:00 · " + pricedName)
	r.key(0, ui.KeyRight)
	r.key(0, ui.KeyEnter)
	r.key(0, ui.KeyEnter)
	r.saysNone("Reply #23 · 09:34:00 · " + pricedName)
}

// Escape closes the notes, then lets the request go, and only then collapses the
// view.
func TestCostEscapeOrder(t *testing.T) {
	r := recordCostRig(t)
	r.click("How it’s measured")
	r.click("Peak request")
	detail := "Reply #10 · 09:21:00 · " + pricedName
	for _, step := range []struct {
		gone string
		open bool
	}{{costNotes[1], true}, {detail, true}, {"Cost charts", false}} {
		r.saysAll(step.gone)
		r.key(0, ui.KeyEscape)
		r.saysNone(step.gone)
		if r.app.panes.showsContext() != step.open {
			t.Fatalf("without %q the view is open: %v", step.gone, !step.open)
		}
	}
}

// Without rates the view counts tokens and shows no amount in dollars.
func TestCostViewWithoutRates(t *testing.T) {
	a, _ := costViewApp(t, costRecord)
	noRates(a)
	r := costRigOf(t, a, costTestWidth, costTestHeight)
	r.saysAll("Price not known", "Tokens over time 929,819", "Total tokens", "773,300", "Peak · Run all desktop checks", "70,100", notKnown)
	r.click("Peak request")
	r.saysAll("Reply #20 · 09:31:00 · " + pricedName + " · price not known")
	r.click("Newest first")
	r.saysAll("Most tokens")
	for _, text := range r.tt.Texts() {
		if strings.Contains(text, "$") {
			t.Errorf("an amount shows: %q", text)
		}
	}
	r.key(0, ui.KeyEscape)
	r.tt.MoveTo(ui.Point{X: 5, Y: 5})
	setCatalogModels(a, func(models []contract.ModelInfo) []contract.ModelInfo {
		for i := range models {
			models[i].Rates = &sonnetRates
		}
		return models
	})
	r.saysAll("Cost over time $1.00", "Highest cost")
	r.saysNone("Price not known")
}

// A conversation with no request says so in place of the charts.
func TestCostEmpty(t *testing.T) {
	r := costRig(t, nil, costTestWidth, costTestHeight)
	r.saysAll("No requests yet")
	r.saysNone("Cost charts", "Requests", "Price not known")
	r.key(0, ui.KeyLeft)
	r.key(0, ui.KeyEnter)
	r.key(0, ui.KeyEscape)
	if r.app.panes.showsContext() {
		t.Error("Escape did not collapse the empty view")
	}
}

// One request alone stands on both charts.
func TestCostOfOneRequest(t *testing.T) {
	r := costRig(t, costRecord[:1], costTestWidth, costTestHeight)
	r.saysAll("Cost over time $0.048", "Nothing saved yet", draftPrompt)
	r.tt.ClickAt(r.costPoint("Per request chart", 1, 1))
	r.saysAll("Reply #1 · 09:12:00 · "+pricedName, "Per request $0.048")
}

// A reply that ends while the view is open joins it, and leaves the unfolded
// request and the order as they are.
func TestCostFollowsReplies(t *testing.T) {
	events := costEvents(costRecord)
	split := slices.IndexFunc(events, func(e core.Event) bool {
		started, ok := e.(core.TurnStarted)
		return ok && started.Turn == 24
	})
	a, cv := usageAppWith(t, events[:split])
	r := costRigOf(t, a, costTestWidth, costTestHeight)
	r.saysAll("23", "Cost over time $0.972")
	r.click("Peak request")
	for _, e := range events[split:] {
		cv.state().Apply(e)
		cv.live.Notify()
		settle(r.tt)
	}
	r.saysAll("24", "Per request $0.139", "Reply #10 · 09:21:00 · "+pricedName, money(a.usage.cost.Peek().Total))
	if _, on := r.tt.Find("Request 24: Check that Escape keeps my draft"); !on {
		t.Error("the new reply has no row")
	}
	r.key(0, ui.KeyEscape)
	r.saysAll("Cost over time $1.00")
}

// Nothing is cut and nothing overlaps at any width, with and without the cursor,
// and the page scrolls when the window is low.
func TestCostFitsTheWindow(t *testing.T) {
	r := recordCostRig(t)
	r.key(0, ui.KeyLeft)
	parts := []string{"By pricing", "$2.05 saved", "773,300 tokens", "By content", "Estimated", "Instructions", "Cost over time $0.972", "Cumulative · 09:34:00", "Peak request", "Cumulative chart", "Per request $0.028", "Per request chart", "Newest first"}
	for _, width := range []float32{480, 560, 660, 700, 860, 1000, 1080, 1480} {
		for _, height := range []float32{420, 900} {
			r.tt.Resize(width, height)
			settle(r.tt)
			r.fits(parts, width, height)
		}
	}
}

// fits checks that the named parts stand inside a window of the given size, clear
// of each other.
func (r *cardRig) fits(parts []string, width, height float32) {
	r.t.Helper()
	boxes := make([]ui.Rect, len(parts))
	for i, name := range parts {
		box := r.mustFind(name)
		boxes[i] = box
		if box.X < 0 || box.X+box.W > width-contextInset {
			r.t.Errorf("%s at %vx%v stands at %v", name, width, height, box)
		}
		for j, other := range boxes[:i] {
			if box.X < other.X+other.W && other.X < box.X+box.W && box.Y < other.Y+other.H && other.Y < box.Y+box.H {
				r.t.Errorf("at %vx%v %s at %v runs into %s at %v", width, height, name, box, parts[j], other)
			}
		}
	}
}
