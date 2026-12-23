package testkit

import "time"

const (
	// HangLimit is how long a test waits for what must happen. Only a hang
	// reaches it: a Run writes to the disk at each step, and a prompt with a
	// helper took 8 seconds beside other programs that kept the disk busy.
	HangLimit = 30 * time.Second
	// lookEvery is how often a test looks at what it waits for.
	lookEvery = 5 * time.Millisecond
)

// failer is the part of a testing.TB that Eventually needs. The package does
// not import testing, since programs that ship its demo Model link it.
type failer interface {
	Helper()
	Fatalf(format string, arguments ...any)
}

// Eventually waits until ok holds, and fails the test when it does not within
// HangLimit. what says what the test waits for, as in "the Run to end".
//
// It is for what must happen. A test of what must not happen waits a time of
// its own and looks once.
func Eventually(t failer, what string, ok func() bool) {
	t.Helper()
	if !Within(HangLimit, ok) {
		t.Fatalf("waited %s in vain for %s", HangLimit, what)
	}
}

// Within waits until ok holds or limit has passed, and reports whether it held.
// It is for a test that says more than Eventually when ok never holds, or
// that waits for a real provider.
func Within(limit time.Duration, ok func() bool) bool {
	for deadline := time.Now().Add(limit); !ok(); time.Sleep(lookEvery) {
		if time.Now().After(deadline) {
			return false
		}
	}
	return true
}
