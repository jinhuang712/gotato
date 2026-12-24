package main

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/eval/trace"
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

// A mark before the first request or after the last is drawn at the edge of the
// chart, and one between two requests between them, and each says where it is.
func TestAMarkStaysInTheChart(t *testing.T) {
	x := regexp.MustCompile(`class="mark[^>]* x1="([0-9.-]+)"`)
	s := scale{requests: 5, top: 1}
	places := map[int]string{0: "before request 1:", 2: "before request 3:", 5: "after the last request:"}
	for before, within := range map[int][2]float64{0: {labelGap, s.x(1)}, 2: {s.x(2), s.x(3)}, 5: {s.x(5), chartWidth}} {
		var b strings.Builder
		writeMarks(&b, s, trialView{trial: 1, requests: 5, marks: []trace.Mark{{Kind: trace.MarkCompactionFailed, Before: before}}})
		found := x.FindStringSubmatch(b.String())
		if found == nil {
			t.Fatalf("no mark in %s", b.String())
		}
		if at, err := strconv.ParseFloat(found[1], 64); err != nil || at <= within[0] || at >= within[1] {
			t.Errorf("a mark before request %d of 5 is drawn at %v, %v; want it between %v and %v", before+1, at, err, within[0], within[1])
		}
		if !strings.Contains(b.String(), places[before]) {
			t.Errorf("a mark before request %d of 5 says %s, want it %s", before+1, b.String(), places[before])
		}
	}
}
