package window

import (
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui/chart"
)

// The shape of the vertical axes: the room over the highest input as a share of
// it, about how many counts of tokens an axis names, and in how many steps the
// axis of the hit rate goes up to 100%.
const (
	cacheOver  = 0.04
	cacheTicks = 4
	rateSteps  = 4
)

// cacheFills are how strong the bands of the stack are filled, by kind.
var cacheFills = [inputKinds]trendFill{{0.30, 0.13}, {0.42, 0.20}, {0.46, 0.18}}

// cachePlot is what a range of the series draws on the shared axis.
type cachePlot struct {
	*cacheShown

	// xs is where each reply stands, a fraction of the axis.
	xs    []float32
	scale chart.Linear
	rates *trendCurve
	// bands are the curves of the stack by kind, nil for one not shown.
	bands [inputKinds]*trendCurve
}

func newCachePlot(shown *cacheShown) *cachePlot {
	n := len(shown.replies)
	p := &cachePlot{cacheShown: shown, xs: evenly(n)}
	highest := uint64(1)
	p.rates = &trendCurve{xs: p.xs, ys: make([]float32, n), fill: softFill}
	for i, r := range shown.replies {
		highest = max(highest, r.level(tokenHit))
		p.rates.ys[i] = float32(r.rate())
	}
	p.scale = chart.NewLinear(0, float64(highest)*(1+cacheOver))
	p.scale.Format = tokenTick
	var under []float32
	for _, kind := range slices.Backward(shown.kinds()) {
		p.bands[kind] = &trendCurve{xs: p.xs, ys: p.levels(kind), floor: under, fill: cacheFills[kind]}
		under = p.bands[kind].ys
	}
	return p
}

func (p *cachePlot) levels(kind tokenKind) []float32 {
	ys := make([]float32, len(p.replies))
	for i, r := range p.replies {
		ys[i] = p.scale.At(float64(r.level(kind)))
	}
	return ys
}

// tokenTick writes a round count of tokens: 500, 8k, 2.5k.
func tokenTick(v float64) string { return strings.Replace(thousands(int(v)), ".0", "", 1) }

// rateTicks are the values of the axis of the hit rate.
func rateTicks() []chart.Tick {
	ticks := make([]chart.Tick, rateSteps+1)
	for i := range ticks {
		ticks[i] = chart.Tick{At: float32(i) / rateSteps, Label: strconv.Itoa(i*percent/rateSteps) + "%"}
	}
	return ticks
}

// number is the reply at a fraction of the axis.
func (p *cachePlot) number(f float32) int {
	if len(p.xs) == 0 {
		return 0
	}
	return p.replies[chart.Nearest(p.xs, f)].turn.Number
}

// step is the reply before or after one, or the last while there is none.
func (p *cachePlot) step(number, by int) int {
	last := len(p.replies) - 1
	i := p.find(number)
	if i < 0 {
		i = last
	}
	return p.replies[min(max(i+by, 0), last)].turn.Number
}

// labels are the ticks of the shared axis.
func (p *cachePlot) labels(width float32) []chart.Tick {
	return replyTicks(p.xs, func(i int) int { return p.replies[i].turn.Number }, width)
}
