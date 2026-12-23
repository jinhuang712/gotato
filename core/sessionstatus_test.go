package core

import "testing"

// The status says what a Prompt would be told: busy while anything holds the
// token that admits a Run, closing from the first Close, closed at the end.
func TestTheStatusIsWhatTheSessionWouldAnswer(t *testing.T) {
	life := newSessionLife()
	want := func(status SessionStatus) {
		t.Helper()
		if got := life.status(); got != status {
			t.Fatalf("status = %q, want %q", got, status)
		}
	}
	want(SessionStatusIdle)
	if err := life.take("Prompt"); err != nil {
		t.Fatal(err)
	}
	want(SessionStatusBusy)
	life.giveBack()
	want(SessionStatusIdle)
	close(life.closeSignal)
	want(SessionStatusClosing)
	close(life.done)
	want(SessionStatusClosed)
}
