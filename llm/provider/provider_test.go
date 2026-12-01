package provider

import "testing"

// A model's effort is one it takes, else high, else its least, else none.
func TestEffortsAreTheModelsOwn(t *testing.T) {
	for _, c := range []struct {
		efforts []string
		asked   string
		want    string
	}{
		{[]string{"low", "high"}, "low", "low"},
		{[]string{"low", "high"}, "xhigh", "high"},
		{[]string{"low", "medium"}, "", "low"},
		{nil, "high", ""},
	} {
		var f Found
		f.Efforts = c.efforts
		if got := f.EffortOr(c.asked); got != c.want {
			t.Errorf("%v asked %q = %q, want %q", c.efforts, c.asked, got, c.want)
		}
	}
}
