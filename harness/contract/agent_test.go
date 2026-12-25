package contract

import "testing"

func TestSessionInfoIsHelper(t *testing.T) {
	cases := []struct {
		mode string
		want bool
	}{
		{"", false},
		{SpawnModeWait, true},
		{SpawnModeNotify, true},
		{SpawnModeDetach, false},
	}
	for _, tc := range cases {
		if got := (SessionInfo{SpawnMode: tc.mode}).IsHelper(); got != tc.want {
			t.Errorf("mode %q: IsHelper() = %v, want %v", tc.mode, got, tc.want)
		}
	}
}
