package softceiling

import (
	"math"
	"slices"
)

// NeedsCompactions is the fewest compactions a suggestion rests on.
//
// [IMPORTANT] a few compactions that happen to look alike would seem sure, and a ceiling set too low costs far more than one set too high.
const NeedsCompactions = 20

// Reread is what the model reads again after a compaction, beyond what it
// reads again at any time, in tokens: the mean, and half the width of its 95%
// range.
type Reread struct {
	// Compactions is how many compactions it was measured on.
	Compactions int
	mean, half  float64
}

// Measure measures the Reread of the Sessions. What a compaction of one model
// costs says what it costs on another, so every Session counts.
func Measure(histories []History) Reread {
	var all sample
	var sessions []sample
	for _, h := range histories {
		if s := h.stretches(); len(s.after)+len(s.usual) > 0 {
			sessions = append(sessions, s)
			all = all.with(s)
		}
	}
	return Reread{Compactions: len(all.after), mean: max(0, all.extra()), half: halfWidth(sessions, all)}
}

// sample is what stretches of requests read again, in tokens: those right
// after a compaction, and those far from one.
type sample struct{ after, usual []float64 }

// with is the sample with another's stretches after its own.
func (s sample) with(o sample) sample {
	return sample{after: append(s.after, o.after...), usual: append(s.usual, o.usual...)}
}

// extra is how much more a stretch after a compaction read again.
func (s sample) extra() float64 { return meanOf(s.after) - meanOf(s.usual) }

// sure says the Reread was measured on enough compactions, of more than one
// Session.
func (r Reread) sure() bool { return r.Compactions >= NeedsCompactions && !math.IsInf(r.half, 1) }

// stretches are the sample of one Session.
func (h History) stretches() (out sample) {
	for i, r := range h.requests {
		if r.afterCompaction && h.unbroken(i+1, i+stretch+1) {
			out.after = append(out.after, h.readAgain(i))
		}
	}
	for i := 0; i < len(h.requests); i += stretch {
		// The first request of a Session starts anew, and still starts a usual stretch: nothing was compacted before it.
		if h.unbroken(max(i-usualFrom, 1), i+stretch+1) {
			out.usual = append(out.usual, h.readAgain(i))
		}
	}
	return out
}

// unbroken says the Session has every request of [from, to), and that no
// compaction and no step back falls on one.
func (h History) unbroken(from, to int) bool {
	return to <= len(h.requests) && !slices.ContainsFunc(h.requests[from:to], func(r request) bool { return r.afterCompaction || r.startsAnew })
}

// readAgain is what the stretch that starts at a request read again.
func (h History) readAgain(from int) (tokens float64) {
	for _, r := range h.requests[from : from+stretch] {
		tokens += r.again
	}
	return tokens
}

// halfWidth is half the 95% range of what all says a compaction makes the model
// read again. The compactions of one Session are alike, so the range is how far
// the answer moves when each Session in turn is left out (a jackknife), and
// never narrower than if every compaction stood alone.
func halfWidth(sessions []sample, all sample) float64 {
	compacted, moved := 0, 0.0
	for i, s := range sessions {
		if len(s.after) > 0 {
			compacted++
		}
		var rest sample
		for j, other := range sessions {
			if j != i {
				rest = rest.with(other)
			}
		}
		off := rest.extra() - all.extra()
		moved += off * off
	}
	if compacted < 2 {
		return math.Inf(1)
	}
	spread, n, g := 0.0, float64(len(all.after)), float64(compacted)
	for _, x := range all.after {
		off := x - meanOf(all.after)
		spread += off * off
	}
	return max(tValue(len(all.after)-1)*math.Sqrt(spread/(n-1)/n), tValue(compacted-1)*math.Sqrt((g-1)/g*moved))
}

// tValues are the two-sided 95% values of Student's t, from 1 degree of
// freedom on.
var tValues = []float64{12.706, 4.303, 3.182, 2.776, 2.571, 2.447, 2.365, 2.306, 2.262, 2.228}

// tValue is the two-sided 95% value of Student's t.
func tValue(freedom int) float64 {
	if freedom <= len(tValues) {
		return tValues[freedom-1]
	}
	const normal, slope = 1.96, 2.5 // within 0.02 of the table past 10
	return normal + slope/float64(freedom)
}

func meanOf(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sum := 0.0
	for _, v := range values {
		sum += v
	}
	return sum / float64(len(values))
}
