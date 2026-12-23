package harness

import "testing"

// wantLocalDelete checks what the book holds of a Session.
func wantLocalDelete(t *testing.T, l *localDeletes, id string, want localDelete) {
	t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	got, held := l.byID[id]
	if got != want || held != (want != localDelete{}) {
		t.Errorf("%s = %+v (held %v), want %+v", id, got, held, want)
	}
}

// A served DELETE takes the one event it brings, before or after it ends, and
// leaves nothing behind.
func TestLocalDeletesTakeOneEventForEachDelete(t *testing.T) {
	t.Parallel()
	deletes := newLocalDeletes()
	if deletes.takeEvent("s") {
		t.Error("took the event of a Session nobody deletes here")
	}
	deletes.begin("s")
	deletes.finish("s")
	wantLocalDelete(t, &deletes, "s", localDelete{pending: 1})
	if !deletes.takeEvent("s") {
		t.Error("did not take the event that came after the DELETE")
	}
	wantLocalDelete(t, &deletes, "s", localDelete{})

	deletes.begin("s")
	if !deletes.takeEvent("s") {
		t.Error("did not take the event that came during the DELETE")
	}
	wantLocalDelete(t, &deletes, "s", localDelete{active: 1})
	if deletes.takeEvent("s") {
		t.Error("took a second event for one DELETE")
	}
	deletes.finish("s")
	wantLocalDelete(t, &deletes, "s", localDelete{})
}

// A refused DELETE brings no event, and takes none from another that goes on.
func TestLocalDeletesCanceledDeleteWaitsForNoEvent(t *testing.T) {
	t.Parallel()
	deletes := newLocalDeletes()
	deletes.begin("s")
	deletes.cancel("s")
	wantLocalDelete(t, &deletes, "s", localDelete{})
	if deletes.takeEvent("s") {
		t.Error("took an event for a refused DELETE")
	}
	deletes.begin("s")
	deletes.begin("s")
	deletes.cancel("s")
	wantLocalDelete(t, &deletes, "s", localDelete{active: 1, pending: 1})
	deletes.finish("s")
	if !deletes.takeEvent("s") {
		t.Error("the refused DELETE took the event of the other")
	}
	// A deletion past the route may bring its event while a DELETE is refused.
	deletes.begin("s")
	if !deletes.takeEvent("s") {
		t.Error("did not take the event that came during the DELETE")
	}
	deletes.cancel("s")
	wantLocalDelete(t, &deletes, "s", localDelete{})
}

// Once the watch skipped events, only a DELETE still being served waits for its
// event.
func TestLocalDeletesDropFinishedKeepsActiveDeletes(t *testing.T) {
	t.Parallel()
	deletes := newLocalDeletes()
	deletes.begin("active")
	deletes.begin("done")
	deletes.finish("done")
	deletes.dropFinished()
	wantLocalDelete(t, &deletes, "active", localDelete{active: 1, pending: 1})
	wantLocalDelete(t, &deletes, "done", localDelete{})
	if deletes.takeEvent("done") {
		t.Error("took an event for a DELETE that was dropped")
	}
	if !deletes.takeEvent("active") {
		t.Error("lost the event of a DELETE still being served")
	}
}
