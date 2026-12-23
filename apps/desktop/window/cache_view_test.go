package window

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/contract"
)

func recordCacheRig(t *testing.T) *cardRig {
	t.Helper()
	return cacheRig(t, recordInputs(), speedTestWidth, speedTestHeight)
}

// saysAll checks that the window shows all the texts.
func (r *cardRig) saysAll(texts ...string) {
	r.t.Helper()
	settle(r.tt)
	for _, want := range texts {
		if !r.shows(want) {
			r.t.Errorf("no %q: %q", want, r.tt.Texts())
		}
	}
}

// saysNone checks that the window shows none of the texts.
func (r *cardRig) saysNone(texts ...string) {
	r.t.Helper()
	settle(r.tt)
	for _, not := range texts {
		if r.shows(not) {
			r.t.Errorf("%q shows: %q", not, r.tt.Texts())
		}
	}
}

// The view opens on the whole conversation, and says nothing of writes that were
// not reported.
func TestCacheViewOpens(t *testing.T) {
	r := recordCacheRig(t)
	r.saysAll("Hit rate 81.2%", "7 misses", "All 67 replies", "Total input", "874,054", "Cache hit", "710,144", "Not cached", "163,910", "Cache misses", "7", "Cache expires in", "42m", "Saved")
	if line, rate := r.mustFind("Cache expires in"), r.mustFind("Hit rate 81.2%"); line.Y+line.H > rate.Y {
		t.Errorf("the line of the cache stands at %v, under the hit rate at %v", line, rate)
	}
	r.saysNone("Cache write", "Nothing saved yet")
	written := cacheRig(t, writtenInputs(), speedTestWidth, speedTestHeight)
	written.saysAll("Hit rate 81.2%", "Cache write", "710,144")
}

// The pointer on either chart moves the cursor of both. The headings say that
// reply, and go back to the range as the pointer leaves.
func TestCacheCursor(t *testing.T) {
	r := recordCacheRig(t)
	r.tt.MoveTo(r.cachePoint("Hit rate chart", 28, 67))
	r.saysAll("Hit rate 39.1%", "Input tokens 9,160", "3,584", "5,576", "07:10:50 · Compacted")
	r.tt.MoveTo(r.cachePoint("Input tokens chart", 67, 67))
	r.saysAll("Hit rate 90.9%", "Input tokens 30,565", "27,776", "2,789", "07:22:03")
	r.tt.MoveTo(ui.Point{X: 5, Y: 5})
	r.saysAll("Hit rate 81.2%", "Input tokens")
	if info, ok := r.tt.AccessNamed("Cache charts"); !ok || info.Value != "Hit rate 81.2%" {
		t.Errorf("the charts say %q", info.Value)
	}
}

// A click pins the cursor until a second one there, or Escape, lets it go, and
// the arrows step it.
func TestCacheCursorPins(t *testing.T) {
	r := recordCacheRig(t)
	at := r.cachePoint("Hit rate chart", 7, 67)
	r.tt.ClickAt(at)
	r.tt.MoveTo(r.cachePoint("Input tokens chart", 1, 67))
	r.saysAll("Hit rate 26.3%", "Input tokens 6,805")
	r.key(0, ui.KeyRight)
	r.saysAll("Hit rate 82.3%")
	r.key(0, ui.KeyLeft)
	r.tt.ClickAt(at)
	r.tt.MoveTo(r.cachePoint("Input tokens chart", 1, 67))
	r.saysAll("Hit rate 11.9%")
	r.tt.MoveTo(ui.Point{X: 5, Y: 5})
	r.key(0, ui.KeyLeft)
	r.saysAll("Hit rate 92.9%")
	r.key(0, ui.KeyEscape)
	r.saysAll("Hit rate 81.2%")
	if !r.app.panes.showsContext() {
		t.Error("Escape with a pinned cursor collapsed the view")
	}
}

// Every figure follows the range, which the menu marks.
func TestCacheRange(t *testing.T) {
	r := recordCacheRig(t)
	r.click("Range: All 67 replies")
	r.saysAll("All 67 replies", "Last 24 replies", "Last 12 replies", "Last 5 replies")
	if !r.tt.Checked("All 67 replies") || r.tt.Checked("Last 24 replies") {
		t.Error("the menu does not mark the range")
	}
	r.click("Last 12 replies")
	shown := recordCache(t, recordInputs()).within(12)
	r.saysAll("Range: Last 12 replies", "Hit rate "+rateText(shown.rate()), "1 miss", grouped(int(shown.input)), grouped(int(shown.split[kindRead].Tokens)), grouped(int(shown.split[kindFresh].Tokens)))
	r.saysNone("Last 24 replies", "874,054")
	r.tt.MoveTo(r.cachePoint("Hit rate chart", 1, 12))
	r.saysAll("Hit rate 85.9%")
}

// amber counts the points of the ring's color around a reply on the curve.
func (r *cardRig) amber(i int) int {
	r.t.Helper()
	settle(r.tt)
	x := r.cachePoint("Hit rate chart", i, 67).X
	area := trendRoom{cacheGutter, cacheGutter, trendFoot}.area(r.mustFind("Hit rate chart"))
	y := area.Y + area.H*(1-float32(recordInputs()[i-1].CacheReadTokens)/float32(recordInputs()[i-1].InputTokens))
	img, n := r.tt.Image(), 0
	for dy := -6; dy <= 6; dy++ {
		for dx := -6; dx <= 6; dx++ {
			if c := img.RGBAAt(int(x)+dx, int(y)+dy); int(c.R) > int(c.B)+40 {
				n++
			}
		}
	}
	return n
}

// The toggle takes the rings off the curve, and keeps the count.
func TestCacheRings(t *testing.T) {
	r := recordCacheRig(t)
	if r.amber(28) == 0 || r.amber(29) != 0 {
		t.Fatalf("the rings paint %d points on a miss and %d beside it", r.amber(28), r.amber(29))
	}
	r.click("Mark misses")
	if n := r.amber(28); n != 0 || r.tt.Checked("Mark misses") {
		t.Errorf("without the rings a miss has %d points", n)
	}
	r.saysAll("7 misses")
}

// The list has the misses newest first. Choosing one pins it on both charts and
// brings them into view.
func TestCacheMissList(t *testing.T) {
	r := cacheRig(t, recordInputs(), speedTestWidth, 560)
	r.tt.Scroll(ui.Point{X: 800, Y: 300}, 0, 2000)
	settle(r.tt)
	r.click("Cache misses")
	r.saysAll("Back to charts", "Compacted", "88.9%", "26.3%")
	if newest, oldest := r.mustFind("Miss 07:21:20"), r.mustFind("Miss 07:07:25"); newest.Y >= oldest.Y {
		t.Errorf("the newest miss stands at %v, and the oldest at %v", newest, oldest)
	}
	r.click("Miss 07:21:20")
	r.saysNone("Back to charts")
	r.saysAll("Hit rate 35.7%", "Input tokens 10,033", "07:21:20 · Compacted")
	if head := r.mustFind("Hit rate 35.7%"); head.Y < contextHeaderHeight || head.Y > 560/2 {
		t.Errorf("the charts stand at %v", head)
	}
}

// A range with no miss says so, and a miss with no known reason too.
func TestCacheMissListWords(t *testing.T) {
	r := recordCacheRig(t)
	r.click("Range: All 67 replies")
	r.click("Last 5 replies")
	r.click("Cache misses")
	r.saysAll("No misses in this range", "0 misses")
	unknown := cacheRig(t, []models.Usage{{InputTokens: 1000, CacheReadTokens: 900}, {InputTokens: 1000}}, speedTestWidth, speedTestHeight)
	unknown.click("Cache misses")
	unknown.saysAll("Cause unknown", "1 miss", "All 2 replies")
}

// Escape closes what opened over the charts, then lets the cursor go, and only
// then collapses the view.
func TestCacheEscapeOrder(t *testing.T) {
	r := recordCacheRig(t)
	r.click("How it’s measured")
	r.tt.ClickAt(r.cachePoint("Hit rate chart", 7, 67))
	r.click("Cache misses")
	r.tt.Scroll(ui.Point{X: 800, Y: 400}, 0, -4000)
	settle(r.tt)
	r.click("Range: All 67 replies")
	for _, step := range []struct {
		gone string
		open bool
	}{{"Last 5 replies", true}, {"Back to charts", true}, {cacheNotes[0], true}, {"Hit rate 26.3%", true}, {"Cache charts", false}} {
		r.saysAll(step.gone)
		r.key(0, ui.KeyEscape)
		r.saysNone(step.gone)
		if r.app.panes.showsContext() != step.open {
			t.Fatalf("without %q the view is open: %v", step.gone, !step.open)
		}
	}
}

// A reply that ends joins the charts, and leaves the pinned cursor and the range
// as they are.
func TestCacheFollowsReplies(t *testing.T) {
	events := cacheEvents(recordInputs())
	split := slices.IndexFunc(events, func(e core.Event) bool {
		started, ok := e.(core.TurnStarted)
		return ok && started.Turn == 67
	})
	a, cv := usageAppWith(t, events[:split])
	r := cacheRigOf(t, a, speedTestWidth, speedTestHeight)
	r.saysAll("All 66 replies")
	r.click("Range: All 66 replies")
	r.click("Last 12 replies")
	r.tt.ClickAt(r.cachePoint("Hit rate chart", 6, 12))
	r.saysAll("Hit rate 35.7%")
	for _, e := range events[split:] {
		cv.state().Apply(e)
	}
	cv.live.Notify()
	r.saysAll("Hit rate 35.7%", "Range: Last 12 replies", grouped(int(recordCache(t, recordInputs()).within(12).input)))
	r.key(0, ui.KeyEscape)
	r.saysAll("Hit rate " + rateText(recordCache(t, recordInputs()).within(12).rate()))
}

// A minute of the countdown changes its words alone.
func TestCacheCountdownRebuildsNoPage(t *testing.T) {
	a, _ := cacheApp(t, recordInputs())
	now := a.cfg.Now()
	a.cfg.Now = func() time.Time { return now }
	r := cacheRigOf(t, a, speedTestWidth, speedTestHeight)
	r.saysAll("42m")
	chart, before := r.mustFind("Hit rate chart"), r.tt.Stats().Made
	now = now.Add(time.Minute)
	a.usage.tick.Set(a.usage.tick.Peek() + 1)
	r.saysAll("41m")
	if made := r.tt.Stats().Made - before; made > 6 || r.mustFind("Hit rate chart") != chart {
		t.Errorf("a minute made %d elements", made)
	}
	now = now.Add(time.Hour)
	a.usage.tick.Set(a.usage.tick.Peek() + 1)
	r.saysAll("Cache expired")
}

// The line under the figures leaves out what is not known, and goes when nothing
// is.
func TestCacheEndingIsLeftOut(t *testing.T) {
	r := recordCacheRig(t)
	edit := func(change func(m *contract.ModelInfo)) {
		setCatalogModels(r.app, func(models []contract.ModelInfo) []contract.ModelInfo {
			for i := range models {
				change(&models[i])
			}
			return models
		})
	}
	edit(func(m *contract.ModelInfo) { m.Rates = nil })
	r.saysAll("Cache expires in")
	r.saysNone("Saved")
	edit(func(m *contract.ModelInfo) { m.CacheMinutes = 0 })
	r.saysNone("Cache expires in", "Saved")
}

// A conversation that used no cache says so in place of the charts.
func TestCacheEmpty(t *testing.T) {
	r := cacheRig(t, []models.Usage{{InputTokens: 1000}, {InputTokens: 2000}}, speedTestWidth, speedTestHeight)
	r.saysAll("No cache use yet")
	r.saysNone("Hit rate chart", "Cache misses", "Cache expires in")
	r.key(0, ui.KeyLeft)
	r.key(0, ui.KeyEscape)
	if r.app.panes.showsContext() {
		t.Error("Escape did not collapse the empty view")
	}
}

// Compactions alone can use the cache, as when every reply was stopped before it
// reported its usage. The charts have no reply to draw then, and the totals show.
func TestCacheOfACompactionAlone(t *testing.T) {
	a, _ := usageAppWith(t, []core.Event{core.CompactionEnded{
		Number: 1, Time: speedStart,
		Compaction: &core.Compaction{Segment: 1, At: speedStart, TokensBefore: 90_000, TokensAfter: 9000,
			RecapUsage: &models.Usage{InputTokens: 90_000, CacheReadTokens: 80_000, OutputTokens: 900}},
	}})
	r := &cardRig{t, a, ui.NewTester(a.View, speedTestWidth, speedTestHeight)}
	a.panes.openInspection(inspectionTarget{card: cardCache})
	r.saysAll("Total input", "90,000", "Cache hit", "80,000", "Not cached", "10,000")
	r.saysNone("Hit rate chart", "Input tokens chart", "No cache use yet")
	r.key(0, ui.KeyLeft)
	r.click("Cache misses")
	r.tt.Image()
}

// One reply alone stands on both charts.
func TestCacheOfOneReply(t *testing.T) {
	r := cacheRig(t, []models.Usage{{InputTokens: 1000, CacheReadTokens: 300, CacheWriteTokens: 600}}, speedTestWidth, speedTestHeight)
	r.saysAll("Hit rate 30.0%", "1 reply", "0 misses")
	r.key(0, ui.KeyLeft)
	r.saysAll("Input tokens 1,000")
}

// A legend of counts in the hundreds of thousands fits every width.
func TestCacheLegendOfLargeInputs(t *testing.T) {
	r := cacheRig(t, []models.Usage{{InputTokens: 300_000, CacheWriteTokens: 150_000}, {InputTokens: 420_000, CacheReadTokens: 310_000, CacheWriteTokens: 108_000}}, speedTestWidth, speedTestHeight)
	r.key(0, ui.KeyRight)
	for _, width := range []float32{480, 760, 800, 1300} {
		r.tt.Resize(width, speedTestHeight)
		settle(r.tt)
		total, first, last := r.mustFind("Input tokens 420,000"), r.mustFind("310,000"), r.mustFind("2,000")
		if last.X+last.W > width-contextPad-contextInset+1 || (first.Y < total.Y+total.H && first.X < total.X+total.W) {
			t.Errorf("at %v the legend runs from %v to %v beside %v", width, first, last, total)
		}
	}
}

// Nothing is cut and nothing overlaps at any width, with and without the cursor,
// and the page scrolls when the window is low.
func TestCacheFitsTheWindow(t *testing.T) {
	r := cacheRig(t, writtenInputs(), speedTestWidth, speedTestHeight)
	r.key(0, ui.KeyLeft)
	parts := []string{"Hit rate 92.9%", "07:22:01", "Mark misses", "Range: All 67 replies", "Hit rate chart", "Input tokens 27,836", "Input tokens chart", "Total input", "Cache misses", "Cache expires in"}
	for _, width := range []float32{480, 560, 660, 700, 860, 1000, 1480} {
		for _, height := range []float32{420, 900} {
			r.tt.Resize(width, height)
			settle(r.tt)
			boxes := make([]ui.Rect, len(parts))
			for i, name := range parts {
				boxes[i] = r.mustFind(name)
				if boxes[i].X < 0 || boxes[i].X+boxes[i].W > width-contextInset {
					t.Errorf("%s at %vx%v stands at %v", name, width, height, boxes[i])
				}
				for j, other := range boxes[:i] {
					if boxes[i].X < other.X+other.W && other.X < boxes[i].X+boxes[i].W && boxes[i].Y < other.Y+other.H && other.Y < boxes[i].Y+boxes[i].H {
						t.Errorf("at %vx%v %s at %v runs into %s at %v", width, height, name, boxes[i], parts[j], other)
					}
				}
			}
		}
	}
}
