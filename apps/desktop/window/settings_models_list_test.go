package window

import (
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// A cost is one to four $, by what three parts input and one part output
// cost per million tokens.
func TestDollarSigns(t *testing.T) {
	for _, tc := range []struct {
		in, out float64
		want    int
	}{{0.1, 0.5, 1}, {1, 5, 2}, {2, 10, 2}, {4, 20, 3}, {8, 40, 4}} {
		if got := dollarSigns(contract.Rates{Input: tc.in, Output: tc.out}); got != tc.want {
			t.Errorf("dollarSigns(%v, %v) = %d, want %d", tc.in, tc.out, got, tc.want)
		}
	}
}
