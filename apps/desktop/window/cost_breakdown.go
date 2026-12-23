package window

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	s "github.com/egoist/mygo/style"
)

// The sizes of the two splits of the total, in points.
const (
	// ringSize is the width of the ring, ringBand that of its line, and ringPad
	// the gap between two parts of it, in radians.
	ringSize  = 144
	ringBand  = 15
	ringPad   = 0.03
	ringApart = 24
	// partTall is the height of a kind of token with its count under it, and
	// contentTall and toolTall those of a content and of a tool.
	partTall    = 40
	contentTall = 32
	toolTall    = 26
	// contentName is the room of the name of a content, contentShare that of
	// its share, and contentAmount that of its amount.
	contentName   = 134
	contentShare  = 34
	contentAmount = 62
	contentBar    = 7
	toolBar       = 4
	totalSize     = 20
)

// estimatedWhy explains the word over the contents.
const estimatedWhy = "What a kind of content comes to is the share of the input it takes by its estimated size."

// breakdown builds the total by kind of token and by content, side by side where
// there is room.
func (v *costView) breakdown(l trendLayout) {
	row := ui.Row().Key("breakdown").Style(s.NoShrink(true), s.Align(s.Start), s.Gap(contextColumnGap), s.Margin(0, 0, contextGap-gapTight, 0))
	each := s.Of(s.NoShrink(true), s.MinWidth(0), s.Gap(0))
	if l.stacked {
		row.Style(s.Direction(s.Vertical), s.Align(s.Stretch), s.Gap(contextGap-gapLoose))
	} else {
		each = s.Of(each, s.Grow(1), s.Basis(0), s.NoShrink(false))
	}
	row.Children(func() {
		ui.Column().Style(each).Children(v.byKind)
		ui.Column().Style(each).Children(v.byContent)
	})
}

func (v *costView) byKind() {
	a, series := v.a, v.series.Get()
	contextHead("By pricing", func() {
		switch {
		case !series.priced:
			a.figures("Price not known", a.look.text2)
		case series.saved == savedNothing:
			a.figures("Nothing saved yet", a.look.text2)
		default:
			a.figures(series.saved+" saved", a.look.text2).Tooltip("Against sending all input at the uncached rate")
		}
	})
	ui.Row().Style(s.Gap(ringApart), s.MinHeight(ringSize+2*gapLoose)).Children(func() {
		v.ring(series)
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			for _, kind := range series.kinds() {
				v.kindRow(series, kind)
			}
		})
	})
}

// ring draws the kinds of token as the parts of a ring around the total.
func (v *costView) ring(series *costSeries) {
	a := v.a
	var kinds []int
	var amounts []float64
	for kind, amount := range series.amounts {
		if amount > 0 {
			kinds, amounts = append(kinds, kind), append(amounts, amount)
		}
	}
	pad := ringPad
	if len(kinds) == 1 {
		pad = 0
	}
	parts := chart.Pie(amounts, pad)
	ui.Column().Style(s.Width(ringSize), s.Height(ringSize), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Gap(0)).
		Draw(func(p *ui.Painter, r ui.Rect) {
			x, y := r.X+r.W/2, r.Y+r.H/2
			if len(kinds) == 0 {
				p.StrokePath((&ui.Path{}).Circle(x, y, (ringSize-ringBand)/2), ringBand, a.look.fill2)
			}
			for i, part := range parts {
				p.FillPath(chart.Sector(x, y, ringSize/2-ringBand, ringSize/2, part), v.tokenInk(kinds[i]))
			}
		}).
		Children(func() {
			ui.Text(series.text(series.total)).Style(s.FontSize(totalSize), s.FontWeight(weightMedium), s.LetterSpacing(trendTrack), s.FontFeatures("tnum"), s.SingleLine(true))
			name := "Total cost"
			if !series.priced {
				name = "Total tokens"
			}
			a.label(name)
		})
}

// kindRow builds one kind of token: its name over its count, its share and its
// amount.
func (v *costView) kindRow(series *costSeries, kind int) {
	a := v.a
	ui.Row().Key(kind).Style(s.Height(partTall), s.Gap(gapLoose)).Children(func() {
		trendDot(v.tokenInk(kind))
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Text(tokenNames[kind]).Style(s.FontSize(sizeUI), s.SingleLine(true))
			if series.priced {
				a.figures(grouped(int(series.tokens[kind]))+" tokens", a.look.muted).Style(s.FontSize(trendLabelSize))
			}
		})
		v.shareAndAmount(series, series.amounts[kind], a.look.text)
	})
}

// shareAndAmount ends a row of a split.
func (v *costView) shareAndAmount(series *costSeries, amount float64, ink s.Color) {
	v.a.cell(shareText(series.share(amount)), contentShare, v.a.look.muted).Style(s.FontSize(sizeCaption))
	v.a.cell(series.text(amount), contentAmount, ink).Style(s.FontWeight(weightMedium))
}

func (v *costView) byContent() {
	a, series := v.a, v.series.Get()
	contextHead("By content", func() {
		ui.Row().Style(s.Gap(gapTight)).Tooltip(estimatedWhy).Children(func() {
			a.figures("Estimated", a.look.text2)
			a.mark(iconAbout, a.look.muted, trendFigureIcon)
		})
	})
	ui.Column().Style(s.Margin(gapTight, 0, 0, 0)).Children(func() {
		for _, content := range series.contents {
			if len(content.tools) == 0 {
				ui.Row().Key(content.name).Style(s.Height(contentTall), s.Gap(gapLoose)).Children(func() { v.contentLine(series, content, nil) })
				continue
			}
			v.resultsRow(series, content)
		}
	})
}

// resultsRow builds the row of the tool results, which unfolds to the tools.
func (v *costView) resultsRow(series *costSeries, content costContent) {
	ui.ButtonBase().Key(content.name).Label(content.name).Expanded(v.tools.Get).
		Style(s.Height(contentTall), s.Gap(gapLoose), s.Padding(0, gapTight), s.Margin(0, -gapTight), s.Radius(radiusPick), s.Justify(s.Start), ground).
		OnClick(func() { v.tools.Set(!v.tools.Peek()) }).
		Children(func() { v.contentLine(series, content, v.tools) })
	ui.Show(v.tools.Get, func() {
		for _, tool := range content.tools {
			ui.Row().Key(tool.name).Style(s.Height(toolTall), s.Gap(gapLoose)).Children(func() { v.toolLine(series, tool) })
		}
	})
}

// contentLine builds what a row of a content shows, with a chevron when open
// says whether it is unfolded.
func (v *costView) contentLine(series *costSeries, content costContent, open *ui.Signal[bool]) {
	a := v.a
	ui.Row().Style(s.Width(contentName), s.NoShrink(true), s.Gap(gapLoose)).Children(func() {
		a.mark(content.mark, a.look.text2, iconSize)
		ui.Text(content.name).Style(s.FontSize(sizeUI), s.SingleLine(true))
		if open != nil {
			a.messageChevron(open)
		}
	})
	v.contentTrack(series, content, contentBar)
	v.shareAndAmount(series, content.amount, a.look.text)
}

func (v *costView) toolLine(series *costSeries, tool costContent) {
	a := v.a
	ui.Row().Style(s.Width(contentName), s.NoShrink(true), s.Gap(gapTight), s.Padding(0, 0, 0, iconSize+gapLoose)).Children(func() {
		a.mark(tool.mark, a.look.muted, trendFigureIcon)
		ui.Text(tool.name).Style(s.FontSize(sizeCaption), s.TextColor(a.look.text2), s.SingleLine(true), s.Shrink(1), s.MinWidth(0)).Tooltip(tool.name)
	})
	v.contentTrack(series, tool, toolBar)
	v.shareAndAmount(series, tool.amount, a.look.text2)
}

// contentTrack draws an amount beside the highest of the contents, in the color
// that its kind has in the chart.
func (v *costView) contentTrack(series *costSeries, content costContent, tall float32) {
	share, amount := float32(0), content.amount
	if most := series.contents[0].amount; most > 0 {
		share = float32(amount / most)
	}
	ui.Box().Label(fmt.Sprintf("%s of the total", shareText(series.share(amount)))).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(tall)).Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(ui.Rect{X: r.X, Y: r.Y, W: max(r.W*share, 1), H: r.H}, v.a.look.contents[content.kind], partsRound)
	})
}
