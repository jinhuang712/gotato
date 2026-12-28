package window

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// contextLimits are the sizes of the model in use, in tokens: its window, 0 when
// it is not known, and those past which a conversation is compacted, after a Run
// and before a model call. A soft of 0 is none when known says that the Daemon
// told the two, and a hard of 0 is not known.
type contextLimits struct {
	window, soft, hard int
	known              bool
}

// The sizes of the part that says how full the window is, in points.
const (
	contextShare      = 17
	contextTickOver   = 3
	contextTickWidth  = 1.5
	contextDetailBar  = 65
	contextShareWidth = 38
)

// limitsNow are the limits of the model of the next Run, as the Daemon last said.
func (p *contextPage) limitsNow() contextLimits {
	picker := p.a.picker
	size, known := p.a.sizes.of(picker.model())
	return contextLimits{picker.windowTokens(), size.Tokens, size.HardTokens, known}
}

func (p *contextPage) capacity() {
	type reading struct {
		limits contextLimits
		ctx    timeline.Context
	}
	ui.DynamicOn(func() reading { return reading{p.limits.Get(), p.ctx.Get()} }, func(m reading) {
		l := m.limits
		ui.Column().Style(s.Gap(cardPadY)).Children(func() {
			capacityHeadline(contextNow{m.ctx, l.window})
			p.capacityBar(m.ctx, l)
			capacityLegend(m.ctx.TotalTokens, l)
		})
	})
}

// capacityHeadline builds what the last request held, and how full the window
// is, or notKnown before there is a request.
func capacityHeadline(now contextNow) {
	held := now.ctx.TotalTokens > 0
	ui.Row().Style(s.Gap(gapTight)).Children(func() {
		lead := notKnown
		if held {
			lead = fineThousands(now.ctx.TotalTokens)
		}
		ui.Text(lead).Style(leadFigure)
		unit := "tokens"
		if now.window > 0 {
			unit = "/ " + fineThousands(now.window) + " tokens"
		}
		ui.Text(unit).Style(s.FontSize(headingSize), s.TextColor(colors.text2))
		ui.Spacer()
		if held && now.window > 0 {
			ui.Text(shareText(now.share())).Style(s.FontSize(contextShare), s.FontWeight(weightMedium), s.TextColor(fullInk(now.share(), colors.text)))
		}
	})
}

func (p *contextPage) capacityBar(ctx timeline.Context, l contextLimits) {
	ui.Box().Style(s.Height(contextBar)).Children(func() {
		contextMeter(ctx, l.window, contextBar, p.rows).Style(s.Width(s.Fill))
		for _, v := range []int{l.soft, l.hard} {
			if v > 0 && v < l.window {
				place := s.Of(s.Position(s.Absolute), s.Left(s.Percent(100*float32(v)/float32(l.window))), s.Top(-contextTickOver))
				ui.Box().IgnoreInput(true).Style(place, s.Height(contextBar+2*contextTickOver), s.Width(contextTickWidth), s.Radius(1), s.Background(colors.muted))
			}
		}
	})
}

// capacityLegend builds the line under the bar: the room that is left, and the
// name of each limit under its tick.
func capacityLegend(n int, l contextLimits) {
	left := "Window size unavailable"
	if l.window > 0 {
		left = fineThousands(max(0, l.window-n)) + " available"
	}
	ticks, free := l.ticks(), textWidth(left, sizeCaption)+2*gapLoose
	row := ui.Row()
	size := row.Size()
	row.Children(func() {
		label(left).Style(s.Grow(1), s.MinWidth(0), s.TextColor(colors.text2))
		for i, tick := range ticks {
			label(tick.name).Style(s.TextColor(colors.text2), s.Position(s.Absolute), s.Top(0), s.Dynamic(func() s.Attr {
				return s.Left(tickSpots(ticks, free, size.Get().Width)[i])
			}))
		}
	})
}

// limitTick is a limit as the bar shows it: its name, how wide that is, and
// its share of the window.
type limitTick struct {
	name        string
	wide, share float32
}

func (l contextLimits) ticks() []limitTick {
	var out []limitTick
	for _, limit := range []struct {
		name   string
		tokens int
	}{{"Soft ", l.soft}, {"Hard ", l.hard}} {
		if limit.tokens <= 0 {
			continue
		}
		share := float32(1)
		if l.window > 0 {
			share = min(1, float32(limit.tokens)/float32(l.window))
		}
		name := limit.name + fineThousands(limit.tokens)
		out = append(out, limitTick{name, textWidth(name, sizeCaption), share})
	}
	return out
}

// tickSpots is where the names of the limits start: each centered under its
// tick, and moved as far as it takes to stand between from and width and to
// clear the others.
func tickSpots(ticks []limitTick, from, width float32) []float32 {
	out := make([]float32, len(ticks))
	end := width
	for i, tick := range slices.Backward(ticks) {
		out[i] = min(tick.share*width-tick.wide/2, end-tick.wide)
		end = out[i] - 2*gapLoose
	}
	for i, tick := range ticks {
		out[i] = max(out[i], from)
		from = out[i] + tick.wide + 2*gapLoose
	}
	return out
}
