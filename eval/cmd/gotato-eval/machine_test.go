package main

import (
	"strings"
	"testing"
)

// The load reads from /proc's form and from sysctl's.
func TestFirstNumberReadsTheLoad(t *testing.T) {
	for text, want := range map[string]float64{"4.51 4.55 5.98 2/1234 99": 4.51, strings.Trim("{ 0.75 1.2 1.3 }", "{}"): 0.75, "": 0, "x": 0} {
		if got := firstNumber(text); got != want {
			t.Errorf("firstNumber(%q) = %v, want %v", text, got, want)
		}
	}
}
