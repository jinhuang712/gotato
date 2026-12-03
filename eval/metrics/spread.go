package metrics

import "slices"

// Spread is a reading over a set of trials: its median, its least and
// greatest values, and how many trials reported it.
type Spread struct {
	Median float64 `json:"median"`
	Min    float64 `json:"min"`
	Max    float64 `json:"max"`
	N      int     `json:"n"`
}

// halves is how many halves the median parts a set of values into.
const halves = 2

// SpreadOf is the spread of values, or nil when there are none. The median of
// an even count is the mean of the two middle values.
func SpreadOf(values []float64) *Spread {
	if len(values) == 0 {
		return nil
	}
	sorted := slices.Sorted(slices.Values(values))
	n, mid := len(sorted), len(sorted)/halves
	median := sorted[mid]
	if n%halves == 0 {
		median = (sorted[mid-1] + sorted[mid]) / halves
	}
	return &Spread{Median: median, Min: sorted[0], Max: sorted[n-1], N: n}
}

// Apart reports whether s and other share no value: one's greatest value is
// under the other's least.
func (s Spread) Apart(other Spread) bool {
	return s.Max < other.Min || other.Max < s.Min
}
