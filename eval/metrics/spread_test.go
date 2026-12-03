package metrics_test

import (
	"testing"

	"github.com/jinhuang712/gotato/eval/metrics"
)

// A spread is the median with the least and greatest values; an even count
// takes the mean of its two middle values, and no values give no spread.
func TestSpreadOf(t *testing.T) {
	if s := metrics.SpreadOf(nil); s != nil {
		t.Errorf("no values: %+v, want nil", s)
	}
	cases := []struct {
		values []float64
		want   metrics.Spread
	}{
		{[]float64{5}, metrics.Spread{Median: 5, Min: 5, Max: 5, N: 1}},
		{[]float64{9, 1, 4}, metrics.Spread{Median: 4, Min: 1, Max: 9, N: 3}},
		{[]float64{8, 2, 4, 6}, metrics.Spread{Median: 5, Min: 2, Max: 8, N: 4}},
	}
	for _, c := range cases {
		if got := metrics.SpreadOf(c.values); got == nil || *got != c.want {
			t.Errorf("SpreadOf(%v) = %+v, want %+v", c.values, got, c.want)
		}
	}
}

// Two spreads are apart only when they share no value, either way round.
func TestSpreadApart(t *testing.T) {
	low := metrics.Spread{Min: 1, Max: 3}
	high := metrics.Spread{Min: 4, Max: 6}
	touching := metrics.Spread{Min: 3, Max: 5}
	if !low.Apart(high) || !high.Apart(low) {
		t.Error("1–3 and 4–6 are not apart")
	}
	if low.Apart(touching) || touching.Apart(high) {
		t.Error("spreads that share a value are apart")
	}
}
