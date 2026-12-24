package window

import (
	"slices"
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

// The default is one thing, so a second choice of it waits for the answer to the
// first, whichever models they name.
func TestTheDefaultsChosenGoInTurn(t *testing.T) {
	r, d := newModelsRig(t)
	const first, second = "anthropic/claude-haiku-5-5", "deepseek/deepseek-flash"
	r.app.models.makeDefault(first)
	r.app.models.makeDefault(second)
	if way := r.app.catalog.waiting; len(way) != 2 || way[0].key != way[1].key || way[0].key == "" {
		t.Errorf("the two choices are changes of two things: %+v", way)
	}
	if got := r.app.catalog.Peek().DefaultModel; got != second {
		t.Errorf("the default shows as %q", got)
	}
	r.until("both are answered", func() bool { return len(r.app.catalog.waiting) == 0 })
	if want := []string{"default " + first, "default " + second}; !slices.Equal(d.calls, want) {
		t.Errorf("the Daemon was asked %q, want %q", d.calls, want)
	}
}
