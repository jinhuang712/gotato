package harness

import "testing"

// A Session that waits for its last holder has one retry, whether it is settled
// meanwhile or not, and may wait again once that is over.
func TestSessionBookHasOneRetryForEachWaitingSession(t *testing.T) {
	t.Parallel()
	b := newSessionBook()
	if !b.beginWait("a") || b.beginWait("a") || !b.beginWait("b") {
		t.Fatal("want one retry for each of the 2 Sessions")
	}
	if b.isSettled("a") {
		t.Error("a Session that waits counts as settled")
	}
	b.noteSettled("a")
	b.forget("a")
	if b.beginWait("a") {
		t.Error("a second retry began beside the one that still waits")
	}
	b.endWait("a")
	if !b.beginWait("a") {
		t.Error("a Session whose wait is over cannot wait again")
	}
}

// unsettle has only the Session it names settled again, and a Session made anew
// is not settled.
func TestSessionBookForgetsASettledSession(t *testing.T) {
	t.Parallel()
	b := newSessionBook()
	for _, id := range []string{"a", "b", "c"} {
		b.noteSettled(id)
	}
	b.unsettle("a")
	b.reset("c", facts{})
	if b.isSettled("a") || !b.isSettled("b") || b.isSettled("c") {
		t.Errorf("settled: a %v, b %v, c %v, want b alone", b.isSettled("a"), b.isSettled("b"), b.isSettled("c"))
	}
}
