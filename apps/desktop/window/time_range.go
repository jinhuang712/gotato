package window

import "time"

// timeRange is a stretch of time.
type timeRange struct{ from, to time.Time }

func (r timeRange) length() time.Duration { return r.to.Sub(r.from) }

// clamped is t, or the end of the range it lies past.
func (r timeRange) clamped(t time.Time) time.Time {
	if t.Before(r.from) {
		return r.from
	}
	if t.After(r.to) {
		return r.to
	}
	return t
}

// at is the time a fraction of the range from its start.
func (r timeRange) at(f float32) time.Time {
	return r.from.Add(time.Duration(float64(f) * float64(r.length())))
}

// shared is how much of the range lies inside another.
func (r timeRange) shared(other timeRange) time.Duration {
	return other.clamped(r.to).Sub(other.clamped(r.from))
}

// moved is the range moved by d, as far as session lets it.
func (r timeRange) moved(d time.Duration, session timeRange) timeRange {
	d = min(max(d, session.from.Sub(r.from)), session.to.Sub(r.to))
	return timeRange{r.from.Add(d), r.to.Add(d)}
}

// rangeLeast is the shortest range the person can select.
const rangeLeast = 30 * time.Second

// rangePart is what of a selected range a drag holds.
type rangePart int

const (
	rangeNew rangePart = iota
	rangeWhole
	rangeStart
	rangeEnd
)

// rangeDrag is a drag on the track of a session: the part it holds, the time it
// started at, and the range held before it.
type rangeDrag struct {
	part    rangePart
	at      time.Time
	held    timeRange
	session timeRange
}

// to is the range the drag selects with the pointer at t. A new range shorter
// than rangeLeast selects nothing.
func (d rangeDrag) to(t time.Time) timeRange {
	out := d.held
	switch d.part {
	case rangeStart:
		out.from = earlier(t, d.held.to.Add(-rangeLeast))
	case rangeEnd:
		out.to = later(t, d.held.from.Add(rangeLeast))
	case rangeWhole:
		return d.held.moved(t.Sub(d.at), d.session)
	default:
		if t.Sub(d.at).Abs() >= rangeLeast {
			out = timeRange{earlier(t, d.at), later(t, d.at)}
		}
	}
	return timeRange{d.session.clamped(out.from), d.session.clamped(out.to)}
}

func earlier(x, y time.Time) time.Time {
	if x.Before(y) {
		return x
	}
	return y
}

func later(x, y time.Time) time.Time {
	if x.After(y) {
		return x
	}
	return y
}
