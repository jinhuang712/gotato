package contract

import "testing"

func TestAdvance(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, class string
		number, now uint64
		again       bool
	}{
		{"a new stored Event", "stored", 6, 6, false},
		{"a stored Event read again", "stored", 5, 5, true},
		{"a stored Event with no number", "stored", 0, 5, false},
		{"a delta", "delta", 5, 5, false},
		{"an Event of one Instance", "instance", 0, 5, false},
		{"a new Event of an unknown kind", "", 7, 7, false},
		{"an unknown Event that repeats the number", "", 5, 5, false},
	} {
		if now, again := Advance(5, tc.class, tc.number); now != tc.now || again != tc.again {
			t.Errorf("%s: Advance = %d, %v, want %d, %v", tc.name, now, again, tc.now, tc.again)
		}
	}
}
