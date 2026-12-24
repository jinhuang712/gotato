package testkit

import (
	"slices"
	"testing"
)

// A guard has a tag of the closed list and its reason beside it, in one line.
func TestGuardProblemsNamesWhatIsWrongWithAGuard(t *testing.T) {
	const source = `package shop

// [SECURITY] a client cannot read past the cap.
// [LIVENESS] the lock is given back when the write fails.
func good() {}

// [SAFETY] nobody defined this one.
func unknown() {}

// [LIVENESS]
func bare() {}

// [DATA-LOSS] the row is written before the answer, since a client that
// reads the answer asks for the row.
func long() {}
`
	want := []string{
		"line 7: [SAFETY] is no tag of a guard",
		"line 10: [LIVENESS] gives no reason",
		"line 13: the reason of [DATA-LOSS] goes on in the next line",
	}
	if got := guardProblems(source); !slices.Equal(got, want) {
		t.Errorf("problems = %q, want %q", got, want)
	}
}
