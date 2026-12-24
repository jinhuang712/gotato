package picture

import (
	"slices"
	"testing"
)

// Every image that needs less than an equal part keeps its size, the others
// divide what is left, and together they pass the room at no time.
func TestShare(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		room        int
		sizes, want []int
	}{
		"none":                         {100, nil, nil},
		"one":                          {100, []int{400}, []int{100}},
		"all fit":                      {100, []int{40, 10, 50}, []int{40, 10, 50}},
		"equal ones":                   {100, []int{60, 60, 60, 60}, []int{25, 25, 25, 25}},
		"a large one beside small":     {100, []int{98, 1, 1, 1}, []int{97, 1, 1, 1}},
		"large ones divide the rest":   {100, []int{90, 20, 70}, []int{40, 20, 40}},
		"one that is just too much":    {100, []int{50, 51}, []int{50, 50}},
		"more images than there is of": {2, []int{5, 5, 5}, []int{0, 1, 1}},
	} {
		got := make([]int, len(c.sizes))
		Share(c.room, c.sizes, func(i, share int) int {
			got[i] = min(share, c.sizes[i])
			return got[i]
		})
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %d in %v = %v, want %v", name, c.room, c.sizes, got, c.want)
		}
	}
}

// What an image takes less than its share goes to those that come after it, and
// one that grows, as a GIF can, takes no room that the others need.
func TestShareGoesByWhatWasTaken(t *testing.T) {
	t.Parallel()
	var shares []int
	Share(100, []int{80, 200}, func(_, share int) int {
		shares = append(shares, share)
		return 10
	})
	if want := []int{50, 90}; !slices.Equal(shares, want) {
		t.Errorf("shares = %v, want %v", shares, want)
	}
	shares = nil
	Share(100, []int{10, 60}, func(_, share int) int {
		shares = append(shares, share)
		return share
	})
	if want := []int{50, 50}; !slices.Equal(shares, want) {
		t.Errorf("shares of two that grow = %v, want %v", shares, want)
	}
}
