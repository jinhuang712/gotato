package workload

import "testing"

func TestRecapAnswersCountWholeNumbers(t *testing.T) {
	for _, tt := range []struct {
		answer, want string
		ok           bool
	}{
		{"12,900 cents.", "12900", true},
		{"12900 cents.", "12900", true},
		{"12,90,0 cents.", "12900", false},
		{"12,900,000 cents.", "12900", false},
		{"12900.50 cents.", "12900", false},
		{"1412 charges", "412", false},
		{".412", "412", false},
		{"-$12,900", "12900", false},
		{"-12,900 cents", "12900", false},
		{"O-412", "412", false},
		{"412 charges", "412", true},
		{"ref_Kq3910", "ref_kq3910", true},
	} {
		if got := answered(tt.answer, tt.want); got != tt.ok {
			t.Errorf("answered(%q, %q) = %t, want %t", tt.answer, tt.want, got, tt.ok)
		}
	}
}
