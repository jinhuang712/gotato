package window

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"

	s "github.com/egoist/mygo/style"
)

// The sizes of the list of the requests, in points.
const (
	requestTall = 37
	// requestApart is the room between two columns, and the others are the
	// columns. A view with requests of several days has more room for the time.
	requestApart  = 13
	requestTight  = 8
	requestTime   = 62
	requestDated  = 82
	requestCount  = 72
	requestAmount = 70
	// requestsOver is the room over the heading of the list.
	requestsOver = 16
	// requestHeads is the height of the names of the columns.
	requestHeads = 26
	// detailRoom is about how high an unfolded request is under its row, and
	// detailPaired that in a narrow view, where the kinds of token are in pairs.
	detailRoom   = 126
	detailPaired = 176
	// detailLines is the most lines the name of a request takes there.
	detailLines = 2
)

// requestCells are the columns of a row. One that is nil is not there.
type requestCells struct {
	time, request, input, output, amount func()
	end                                  func()
}

// litRow is the ground of the row under the cursor, with the pointer on it too.
var litRow = s.Of(s.Background(colors.fill2), s.Hover(s.Background(colors.fill2)))

// ledger builds the requests under their heading, which stays in view under the
// bars. kept is how high the bars that stay are.
func (v *costView) ledger(layout ui.Reader[trendLayout], kept func() float32) {
	head := ui.Column().Key("requests-head").Style(s.NoShrink(true), s.Background(v.look.canvas), staying, s.Padding(requestsOver, gapTight, 0, gapTight), staysAt(layout, kept))
	tall := head.Size()
	head.Children(func() {
		headingRow("Requests", nil)
		ui.Row().Style(s.Height(controlHeight), s.Margin(-(controlHeight+gapTight), 0, gapTight, 0)).Children(func() {
			v.labelOf(func() string { return grouped(len(v.series.Get().requests)) }).Style(s.FontFeatures("tnum"), s.Padding(0, 0, 0, textWidth("Requests", headingSize)+2*gapLoose))
			ui.Spacer()
			v.textButtonOf("cost-sort", v.sorting, iconSort, nil).Style(s.FontSize(sizeCaption), s.Margin(0, -padControl, 0, 0)).OnClick(v.sort)
		})
		ui.DynamicOn(func() costPane { return costPane{layout.Get(), v.form.Get()} }, v.columnNames)
	})
	ui.Column().Key("requests").Style(s.NoShrink(true), s.Padding(0, 0, inspectionPad, 0)).Children(func() {
		ui.DynamicOn(layout.Get, func(l trendLayout) {
			v.rows(l, func() []int { above, _ := v.parted(); return above })
			type unfolded struct {
				place  int
				series *costSeries
			}
			ui.DynamicOn(func() unfolded { return unfolded{v.open.Get(), v.series.Get()} }, func(at unfolded) {
				if at.series.holds(at.place) {
					v.detail(at.series.at(at.place), l)
				}
			})
			v.rows(l, func() []int { _, below := v.parted(); return below })
		})
		ui.DynamicOn(v.shown.Get, func(to costReveal) {
			if to.turn > 0 {
				v.anchor(to.place, kept()+tall.Peek().Height, layout.Peek())
			}
		})
	})
}

// parted is the places of the list up to the one that is unfolded, and those
// after it. All rows then have one height, and where a row stands is known though
// it is not made.
func (v *costView) parted() (above, below []int) {
	order := v.order.Get()
	cut := slices.Index(order, v.open.Get()) + 1
	if cut == 0 {
		return order, nil
	}
	return order[:cut], order[cut:]
}

// rows builds the rows of some places, each only while it is in view.
func (v *costView) rows(l trendLayout, places func() []int) {
	ui.List(places, func(place int) int { return place }, func(place int, _ ui.ListRow) { v.request(place, l) }).
		RowHeight(requestTall).MadeWhileShown(func(int) bool { return true }).RowStyle(s.Width(s.Fill)).
		Label("Requests").Style(s.Margin(0, -gapTight), s.NoShrink(true))
}

// anchor brings the row of a request into view, clear of the part of the pane
// over it that stays. A row out of view is not made, so a box stands in for it.
func (v *costView) anchor(place int, over float32, l trendLayout) {
	top, tall := float32(slices.Index(v.order.Peek(), place))*requestTall, float32(requestTall)
	switch {
	case v.open.Peek() != place:
	case l.paired:
		tall += detailPaired
	default:
		tall += detailRoom
	}
	ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Width(1), s.Top(top-over), s.Height(over+tall)).
		ScrollIntoView(ui.ScrollIntoViewOptions{})
}

// sorting names the order of the list.
func (v *costView) sorting() string {
	switch {
	case !v.highest.Get():
		return "Newest first"
	case v.form.Get().priced:
		return "Highest cost"
	}
	return "Most tokens"
}

// columns builds a row of the list from its cells.
func (v *costView) columns(row ui.Element, l trendLayout, c requestCells) {
	apart, timed := float32(requestApart), float32(requestTime)
	if l.paired {
		apart = requestTight
	}
	if !v.now.oneDay(v.series.Peek().over()) {
		timed = requestDated
	}
	fixed := func(width float32, build func()) {
		ui.Row().Style(s.Width(width), s.NoShrink(true), s.Justify(s.End)).Children(build)
	}
	row.Style(s.Gap(apart), s.Padding(0, gapTight)).Children(func() {
		ui.Row().Style(s.Width(timed), s.NoShrink(true)).Children(c.time)
		ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(gapLoose)).Children(c.request)
		if !l.paired {
			fixed(requestCount, c.input)
			fixed(requestCount, c.output)
		}
		fixed(requestAmount, c.amount)
		fixed(iconSize, c.end)
	})
}

func (v *costView) columnNames(p costPane) {
	name := func(text string) func() { return func() { v.label(text) } }
	row := ui.Row().Style(s.Height(requestHeads), s.Margin(0, -gapTight))
	v.columns(row, p.trendLayout, requestCells{name("Time"), name("Request"), name("Input"), name("Output"), name("Cost"), func() {}})
}

// request builds the row of the request at a place, which unfolds.
func (v *costView) request(place int, l trendLayout) {
	read := func() costRequest { return v.series.Get().at(place) }
	name := v.name(read())
	open := ui.NewMemo(func() bool { return v.open.Get() == place })
	lit := ui.NewMemo(func() bool {
		at, held := v.cursor.at()
		return held && at == place
	})
	ink := v.look.text
	if read().turn.Failed {
		ink = v.look.warn
	}
	row := ui.ButtonBase().Label(fmt.Sprintf("Request %d: %s", place, name.title)).Expanded(open).KeepFocus().
		Style(s.Width(s.Fill), s.Height(requestTall), s.Radius(radiusPick), s.Justify(s.Start), ground, s.When(lit, litRow)).
		OnClick(func() { v.toggle(place) }).
		OnHover(func(in bool) {
			if in {
				v.cursor.move(place)
			} else {
				v.leave(place)
			}
		})
	count := func(of func(costRequest) uint64) func() {
		return func() { v.figuresOf(func() string { return grouped(int(of(read()))) }, v.look.text2) }
	}
	v.columns(row, l, requestCells{
		time: func() { v.figuresOf(func() string { return v.clock(read()) }, v.look.muted) },
		request: func() {
			v.mark(name.mark, v.look.text2, iconSize)
			ui.Text(name.title).Style(s.FontSize(sizeUI), s.TextColor(ink), s.SingleLine(true), s.MinWidth(0)).Tooltip(name.full)
		},
		input:  count(func(r costRequest) uint64 { return r.tokens.input() }),
		output: count(func(r costRequest) uint64 { return r.tokens[tokenOutput] }),
		amount: func() {
			v.figuresOf(func() string { return priceText(read()) }, v.look.text).Style(s.FontSize(sizeUI), s.FontWeight(weightMedium))
		},
		end: func() {
			ui.Show(open.Get, func() { v.mark(iconChevronDown, v.look.muted, trendFigureIcon) }, func() { v.mark(iconChevronRight, v.look.muted, trendFigureIcon) })
		},
	})
}

// leave takes the cursor off a request as the pointer leaves its row, unless it
// is on another already.
func (v *costView) leave(place int) {
	if at, _ := v.cursor.peek(); at == place {
		v.cursor.leave()
	}
}

// clock writes when a request started.
func (v *costView) clock(r costRequest) string {
	series := v.series.Get()
	if len(series.requests) == 0 {
		return ""
	}
	return series.clock(r, v.now)
}

// priceText writes what a request cost.
func priceText(r costRequest) string {
	if !r.priced {
		return notKnown
	}
	return money(r.cost)
}

// detail builds what a row unfolds to: the request in full, and what each kind
// of token came to.
func (v *costView) detail(r costRequest, l trendLayout) {
	v.block().Style(s.Radius(radiusControl), s.Padding(cardPadY+gapTight/2, trendNotePad), s.Margin(gapTight/2, -gapTight, gapLoose, -gapTight), s.Gap(gapLoose)).Children(func() {
		ui.Column().Children(func() {
			ui.Text(v.name(r).full).Style(s.FontSize(sizeUI), s.MaxLines(detailLines))
			v.figures(v.identity(r), v.look.muted).Style(s.NoShrink(false), s.Shrink(1), s.MinWidth(0))
		})
		ui.Row().Style(s.Wrap(true), s.GapY(gapLoose), s.Align(s.Start)).Children(func() {
			kinds := v.series.Peek().kinds()
			share := s.Width(s.Percent(percent / float32(len(kinds))))
			if l.paired {
				share = s.Width(s.Percent(percent * half))
			}
			for _, kind := range kinds {
				ui.Column().Key(kind).Style(share).Children(func() { v.detailKind(r, kind) })
			}
		})
	})
}

// identity says which request a row is, and the model it was sent to.
func (v *costView) identity(r costRequest) string {
	text := compactionRow
	if !r.turn.IsCompaction() {
		text = fmt.Sprintf("Reply #%d", r.turn.Number)
	}
	text += " · " + v.clock(r)
	if model := r.turn.ModelID(); model != "" {
		text += " · " + v.usage.catalog.name(model)
	}
	if !r.priced {
		text += " · price not known"
	}
	return text
}

func (v *costView) detailKind(r costRequest, kind tokenKind) {
	ui.Row().Style(s.Gap(gapTight)).Children(func() {
		trendDot(tokenSigns[kind].ink)
		v.figures(tokenSigns[kind].name, v.look.text2)
	})
	tokens := grouped(int(r.tokens[kind])) + " tokens"
	if r.priced {
		v.figures(money(r.costs[kind]), v.look.text).Style(s.FontSize(sizeUI), s.FontWeight(weightMedium))
		v.figures(tokens, v.look.muted).Style(s.FontSize(trendLabelSize))
		return
	}
	v.figures(tokens, v.look.text).Style(s.FontSize(sizeUI), s.FontWeight(weightMedium))
}
