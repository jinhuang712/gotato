package main

import (
	"strings"
	"testing"
)

// An axis ends at a round number at or above the highest value, and at 1
// when there is none.
func TestNiceCeil(t *testing.T) {
	cases := map[float64]float64{0: 1, -3: 1, 0.5: 0.5, 7: 10, 12: 20, 2100: 2500, 31271: 50000, 100: 100}
	for v, want := range cases {
		if got := niceCeil(v); got != want {
			t.Errorf("niceCeil(%v) = %v, want %v", v, got, want)
		}
	}
}

// A line is broken where a value is absent, and a series with no value
// draws nothing.
func TestASeriesBreaksAtAnAbsentValue(t *testing.T) {
	one, two := 1.0, 2.0
	s := scale{requests: 4, top: 2}
	var b strings.Builder
	writeSeries(&b, s, series{values: []*float64{&one, &two, nil, &one}, color: "red", name: "trial 1", format: thousands})
	path := b.String()
	if strings.Count(path, "M") != 2 || strings.Count(path, "<circle") != 3 {
		t.Errorf("the series with a gap drew:\n%s", path)
	}
	b.Reset()
	writeSeries(&b, s, series{values: []*float64{nil, nil}, color: "red", name: "trial 1", format: thousands})
	if b.Len() != 0 {
		t.Errorf("a series with no value drew %q", b.String())
	}
}
