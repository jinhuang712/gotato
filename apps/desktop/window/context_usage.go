package window

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// The sizes of the usage table, in points.
const (
	// usageRowHeight is the height of one row. usageRequestWidth leaves room
	// for the compaction labels in its first column.
	usageRowHeight    = 30
	usageRequestWidth = 146
	// Give the description four shares of the space left by the numeric columns.
	usageRequestGrow = 4
)

// usageHeads are the heads of the usage table's columns, cost last.
var usageHeads = []string{"Request", "Input", "Cache hit", "Cache write", "Output", "First token", "tok/s", "Cost"}

// The compact table keeps all the measures visible at the width of a
// narrow conversation. Header tooltips retain the full names.
type usageLayout struct {
	request, gap, size float32
	widths             [7]float32
	heads              []string
}

var (
	regularUsage = usageLayout{usageRequestWidth, gapTight, sizeUI, [7]float32{46, 72, 74, 46, 70, 50, 54}, usageHeads}
	compactUsage = usageLayout{72, 4, sizeCaption, [7]float32{37, 37, 37, 37, 47, 48, 51}, []string{"Request", "Input", "Hit", "Write", "Out", "First", "tok/s", "Cost"}}
)

// weightRegular is the weight of a row that does not stand out.
const weightRegular = 400

// requestsOf is what each request of the conversation used. What reads it
// runs again only when a request's usage changes, not on every Event.
func requestsOf(cv *conversation) *ui.Memo[[]timeline.TurnUsage] {
	return ui.NewMemoFunc(func() []timeline.TurnUsage { return cv.state().Requests() }, slices.Equal[[]timeline.TurnUsage])
}

// measurementHeading leads an expanded card with its value and related figures.
func measurementHeading(value func() string, extra func()) {
	ui.Row().Style(s.Gap(gapLoose), s.NoShrink(true)).Children(func() {
		ui.Text(value).Style(s.FontSize(contextFigure), s.FontWeight(weightMedium), s.FontFeatures("tnum"))
		if extra != nil {
			extra()
		}
	})
}

var usageMark = icon(`<path d="M3 13V8.5M8 13V2.5M13 13V6" stroke-width="1.9"/>`)

// Only the reply menu opens the conversation's request ledger.
func (a *App) usageSection(cv *conversation) {
	requests := requestsOf(cv)
	a.factLine(func() string { return reuseLine(cv.state().Turns()) })
	ui.Show(func() bool { return len(requests.Get()) > 0 }, func() {
		a.usageTable(requests)
		a.factLine(func() string { return cacheLine(timeline.Sum(requests.Get())) })
	}, func() { a.label("No requests yet") })
}

// usageTable scrolls sideways if the pane is narrower than its columns.
func (a *App) usageTable(requests ui.Reader[[]timeline.TurnUsage]) {
	rows := ui.NewMemoFunc(func() []usageRow { return a.usageRows(requests.Get()) }, nil)
	scroll := ui.ScrollView().Style(s.Overflow(s.ScrollX), s.Margin(gapTight, 0, 0, 0))
	size := scroll.Size()
	scroll.Children(func() {
		columns := func() int { return len(rows.Get()[0].cells) }
		ui.DynamicOn(func() bool { return size.Get().Width < regularUsage.width(columns()) }, func(compact bool) {
			layout := regularUsage
			if compact {
				layout = compactUsage
			}
			ui.Column().Style(s.Width(func() float32 {
				return max(size.Get().Width, layout.width(columns()))
			})).Children(func() {
				ui.For(rows, func(r usageRow) string { return r.key }, func(r usageRow) { a.usageLine(r, layout) })
			})
		})
	})
}

func (l usageLayout) width(columns int) float32 {
	wide := l.request
	for _, cell := range l.widths[:columns-1] {
		wide += cell + l.gap
	}
	return wide
}
