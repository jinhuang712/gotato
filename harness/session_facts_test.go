package harness

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
)

// titled are the facts of a Session whose stored title is title.
func titled(title string) facts {
	return facts{}.with(map[string]string{contract.SessionTitle: title}, nil)
}

// untitled are the facts of a Session with a title that is yet to be stored.
func untitled(waits string) facts {
	return facts{}.with(nil, map[string]string{contract.SessionTitle: waits})
}

// fillFacts puts n Sessions in the book that nothing may evict, since each has
// a title yet to be stored.
func fillFacts(c *sessionBook, n int) {
	for i := range n {
		c.reset(fmt.Sprintf("pending-%d", i), untitled("a title"))
	}
}

// dropFacts has the facts of the Session read from the store again, as when they
// were pruned.
func dropFacts(h *Harness, id string) {
	h.sessions.edit(id, func(e *sessionEntry) { e.facts = nil })
}

// holdsFacts fails the test unless the book holds facts of just those of ids
// that want names.
func holdsFacts(t *testing.T, c *sessionBook, ids []string, want ...string) {
	t.Helper()
	var held []string
	for _, id := range ids {
		if _, ok := c.factsOf(id); ok {
			held = append(held, id)
		}
	}
	if !slices.Equal(held, want) {
		t.Errorf("of %v the book holds %v, want %v", ids, held, want)
	}
}

// A read of the store keeps what waits to be stored of the same Record, and the
// keys that were changed here since it began, and no other. It takes nothing over
// from another Record, and does not take the place of a newer one.
func TestSessionBookRemembersByRecordGeneration(t *testing.T) {
	t.Parallel()
	born := time.Now()
	old := facts{ran: true, createdAt: born, epoch: "e1", runs: 1}.with(
		map[string]string{contract.SessionTitle: "Old", contract.SessionWorkspace: "old", contract.SessionSpawnMode: contract.SpawnModeDetach},
		map[string]string{contract.SessionTitle: "Pending", contract.SessionNotified: metadataTrue})
	of := func(f facts, title string) facts {
		return f.with(map[string]string{contract.SessionTitle: title, contract.SessionWorkspace: "new"}, nil)
	}
	later := of(facts{createdAt: born, runs: 2}, "Old")
	renamed := later.with(joined(later.stored, map[string]string{contract.SessionTitle: "Person", contract.SessionTitleBy: contract.TitleByPerson}), nil)
	is := func(f facts) facts { f.ran, f.epoch = true, "e1"; return f }
	otherEpoch := of(facts{createdAt: born, epoch: "e2", runs: 2}, "New")
	detached := joined(later.stored, map[string]string{contract.SessionSpawnMode: contract.SpawnModeDetach})
	newer, older := of(facts{createdAt: born.Add(time.Second)}, "New"), of(facts{createdAt: born.Add(-time.Second)}, "Older")
	for _, c := range []struct {
		what           string
		read           facts
		beforeChange   bool
		returned, held facts
	}{
		{"a later read of the Record", later, false, is(later.with(later.stored, old.unstored)), is(later.with(later.stored, old.unstored))},
		{"a read that began before a change", later, true, is(later.with(detached, old.unstored)), is(later.with(detached, old.unstored))},
		{
			"a read after the person renamed", renamed, false,
			is(renamed.with(renamed.stored, map[string]string{contract.SessionNotified: metadataTrue})),
			is(renamed.with(renamed.stored, map[string]string{contract.SessionNotified: metadataTrue})),
		},
		{"another epoch", otherEpoch, false, otherEpoch, otherEpoch},
		{"a newer Record", newer, true, newer, newer},
		{"a stale read of an older Record", older, false, older, old},
	} {
		book := newSessionBook()
		book.reset("s", old)
		asOf := book.changesSoFar()
		if c.beforeChange {
			book.store("s", map[string]string{contract.SessionSpawnMode: contract.SpawnModeDetach})
		}
		returned := book.remember("s", c.read, asOf)
		if !reflect.DeepEqual(returned, c.returned) {
			t.Errorf("%s: returned %+v, want %+v", c.what, returned, c.returned)
		}
		if held, _ := book.factsOf("s"); !reflect.DeepEqual(held, c.held) {
			t.Errorf("%s: held %+v, want %+v", c.what, held, c.held)
		}
	}
}

// view lays what waits to be stored over the stored facts, and leaves the book
// as it was, whether it holds the Session or not.
func TestSessionBookViewLeavesTheCache(t *testing.T) {
	t.Parallel()
	book := newSessionBook()
	stored := facts{epoch: "e1"}.with(map[string]string{contract.SessionTitle: "Stored", contract.SessionWorkspace: "new"}, nil)
	if got := book.view("s", stored, 0); !reflect.DeepEqual(got, stored) {
		t.Errorf("view of a Session not held = %+v, want %+v", got, stored)
	}
	holdsFacts(t, &book, []string{"s"})
	held := facts{epoch: "e1"}.with(
		map[string]string{contract.SessionTitle: "Stored", contract.SessionWorkspace: "old"}, map[string]string{contract.SessionTitle: "Pending"})
	book.reset("s", held)
	if got := book.view("s", stored, book.changesSoFar()); got.title != "Pending" || got.workspace != "new" {
		t.Errorf("view = %+v, want the pending title over the stored facts", got)
	}
	other := facts{epoch: "e2"}.with(map[string]string{contract.SessionTitle: "Other"}, nil)
	if got := book.view("s", other, book.changesSoFar()); got.title != "Other" {
		t.Errorf("view of another Record = %+v, want it as stored", got)
	}
	if got, _ := book.factsOf("s"); !reflect.DeepEqual(got, held) {
		t.Errorf("after the views the book holds %+v, want %+v", got, held)
	}
}

// What get returned is a copy: neither side sees what the other changes. A
// Session that is not held is not added by a change of it.
func TestSessionBookUpdatesOnlyWhatItHolds(t *testing.T) {
	t.Parallel()
	book := newSessionBook()
	book.reset("s", titled("Before"))
	copied, _ := book.factsOf("s")
	book.store("s", map[string]string{contract.SessionTitle: "After"})
	if copied.title != "Before" {
		t.Errorf("a copy taken before the change has the title %q", copied.title)
	}
	copied.title = "Mine"
	if held, _ := book.factsOf("s"); held.title != "After" {
		t.Errorf("title held = %q, want After", held.title)
	}
	book.changeFacts("missing", func(*facts) { t.Error("a Session that is not held was changed") })
	if f, ok := book.factsOf("missing"); ok || f.title != "" {
		t.Errorf("get of a Session not held = %+v, %t", f, ok)
	}
}

// What an admitted Run stores answers what waited as it was planned. A title
// that was reported since still waits.
func TestSessionBookSettlesWhatAWriteAnswers(t *testing.T) {
	t.Parallel()
	book := newSessionBook()
	waiting := map[string]string{contract.SessionTitle: "First", contract.SessionHumanStopped: metadataTrue, contract.SessionSpawnDepth: "1"}
	book.reset("s", facts{}.with(nil, waiting))
	book.note("s", map[string]string{contract.SessionTitle: "Second"})
	book.settle("s", map[string]string{contract.SessionTitle: "First", contract.SessionHumanStopped: ""}, waiting)
	want := map[string]string{contract.SessionTitle: "Second", contract.SessionSpawnDepth: "1"}
	if held, _ := book.factsOf("s"); !maps.Equal(held.unstored, want) || held.humanStopped || held.title != "Second" {
		t.Errorf("still waiting %v of %+v, want %v", held.unstored, held, want)
	}
}

// Two reads that began before a change made here do not take it back, however
// many of them come late.
func TestSessionBookKeepsAChangeOverEveryEarlierRead(t *testing.T) {
	t.Parallel()
	book := newSessionBook()
	before := titled("Before")
	book.reset("s", before)
	asOf := book.changesSoFar()
	book.store("s", map[string]string{contract.SessionTitle: "After"})
	for range 2 {
		if got := book.remember("s", before, asOf); got.title != "After" {
			t.Fatalf("a read from before the change gives the title %q", got.title)
		}
	}
	if got := book.remember("s", titled("Later"), book.changesSoFar()); got.title != "Later" {
		t.Errorf("a read from after the change gives the title %q", got.title)
	}
}

// A read answers what waits only when the store had the last word: it began after
// the note and after the last write, and no write or Run is under way.
func TestSessionBookTakesAReadForAWriteOnlyOnceNoneIsUnderWay(t *testing.T) {
	t.Parallel()
	stop := map[string]string{contract.SessionHumanStopped: metadataTrue}
	stopped := facts{}.with(stop, nil)
	for what, c := range map[string]struct {
		during func(b *sessionBook)
		waits  bool
	}{
		"nothing is under way":       {func(*sessionBook) {}, false},
		"a write goes":               {func(b *sessionBook) { b.startWrite("s", nil) }, true},
		"a write failed before":      {func(b *sessionBook) { b.endWrite("s", b.startWrite("s", nil), errors.New("lost")) }, false},
		"a Run goes":                 {func(b *sessionBook) { b.edit("s", func(e *sessionEntry) { e.inFlight = &inFlight{} }) }, true},
		"the read began before this": {nil, true},
	} {
		book := newSessionBook()
		book.reset("s", facts{}.with(nil, nil))
		asOf := book.changesSoFar()
		book.note("s", stop)
		if c.during != nil {
			c.during(&book)
			asOf = book.changesSoFar()
		}
		got := book.remember("s", stopped, asOf)
		if _, waits := got.unstored[contract.SessionHumanStopped]; waits != c.waits || !got.humanStopped {
			t.Errorf("%s: the stop waits = %v, and holds = %v, want %v and true", what, waits, got.humanStopped, c.waits)
		}
	}
}

// The late write of a stop may end after a Run stored that the stop is over, and
// before that is noted here. Which came last is not known, so what holds is stored
// once more, unless the write ended before the Run was reserved.
func TestSessionBookStoresTheStartOfARunOverALateWrite(t *testing.T) {
	t.Parallel()
	stop, over := map[string]string{contract.SessionHumanStopped: metadataTrue}, map[string]string{contract.SessionHumanStopped: ""}
	for name, c := range map[string]struct {
		early, isOver, again bool
		err                  error
		waits                map[string]string
	}{
		"it ended before the Run":        {early: true},
		"it ended as the Run goes":       {waits: over},
		"it ended once the Run was over": {isOver: true, waits: over},
		"it failed and may have landed":  {err: errors.New("lost"), waits: over},
		"the Run was stopped too":        {again: true, waits: stop},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			book := newSessionBook()
			book.reset("s", facts{}.with(nil, nil))
			book.note("s", stop)
			writes := func() { book.endWrite("s", book.startWrite("s", nil), c.err) }
			if c.early {
				writes()
			}
			if err := book.reserve("s"); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(book.done)
			held, _ := book.factsOf("s")
			planned := book.remember("s", facts{}.with(held.stored, nil), book.changesSoFar())
			if c.isOver {
				book.endAdmission("s")
			}
			if !c.early {
				writes()
			}
			if c.again {
				book.note("s", stop)
			}
			if retry := book.settle("s", over, planned.unstored); retry != (len(c.waits) > 0) {
				t.Errorf("admission requested a retry = %v, pending values = %v", retry, c.waits)
			}
			if held, _ := book.factsOf("s"); !maps.Equal(held.unstored, c.waits) || held.humanStopped != c.again {
				t.Errorf("%v waits, and the Session is stopped = %v, want %v and %v", held.unstored, held.humanStopped, c.waits, c.again)
			}
		})
	}
}

// Another Daemon may have detached a helper since it was read here. A read that
// finds that stands, also when this Daemon stores something else of the helper
// meanwhile.
func TestSessionBookTakesWhatAnotherDaemonChanged(t *testing.T) {
	t.Parallel()
	mode := func(mode string) facts {
		return facts{}.with(map[string]string{contract.SessionSpawnMode: mode}, nil)
	}
	book := newSessionBook()
	book.reset("s", mode(contract.SpawnModeNotify))
	asOf := book.changesSoFar()
	book.store("s", map[string]string{contract.SessionTitle: "Mine"})
	got := book.remember("s", mode(contract.SpawnModeDetach), asOf)
	if got.spawnMode != contract.SpawnModeDetach || got.title != "Mine" {
		t.Errorf("the helper is %q with the title %q, want it detached with the title given here", got.spawnMode, got.title)
	}
}

// One Session over the bound costs the book the facts of one, however many are
// idle, and nothing else that is kept of it.
func TestSessionBookPruneStopsAtItsBound(t *testing.T) {
	t.Parallel()
	book := newSessionBook()
	for i := range maxHeldFacts {
		id := strconv.Itoa(i)
		book.noteSettled(id)
		book.remember(id, facts{}, 0)
		if book.held != i+1 {
			t.Fatalf("holds the facts of %d Sessions after %d", book.held, i+1)
		}
	}
	book.remember("last", facts{}, 0)
	if book.held != maxHeldFacts || len(book.entries) != maxHeldFacts+1 {
		t.Errorf("holds the facts of %d Sessions in %d entries, want %d in %d", book.held, len(book.entries), maxHeldFacts, maxHeldFacts+1)
	}
	holdsFacts(t, &book, []string{"last"}, "last")
}

// The person's title that is stored while a Run of the Session is admitted is not
// lost to the Run's read of the Record from before it, however full the book is.
func TestSessionBookLosesNoRenameDuringAnAdmission(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(), nil)
	h, id := r.h, r.create("ws").ID
	fillFacts(&h.sessions, maxHeldFacts)
	if err := h.reserve(id); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.sessions.wg.Done)
	asOf := h.sessions.changesSoFar()
	rec, err := h.openRecord(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	read := h.factsOfRecord(rec)
	if err := h.applyPersonTitle(id, "Person"); err != nil {
		t.Fatal(err)
	}
	h.sessions.remember("another", facts{}, h.sessions.changesSoFar())
	holdsFacts(t, &h.sessions, []string{id}, id)
	if f := h.sessions.remember(id, read, asOf); !f.byPerson {
		t.Error("the Run's read of the Record took back that the person gave the title")
	}
	h.titleReported(id, "Agent")
	if f, _ := h.sessions.factsOf(id); len(f.unstored) != 0 || f.title != "Person" {
		t.Errorf("the Agent's title %q takes the place of the person's", f.title)
	}
}

// Remembering one Session too many evicts an idle one, and none with a Run in
// flight or admitted here, nor one with something yet to be stored.
func TestSessionBookKeepsTheRunsInFlight(t *testing.T) {
	t.Parallel()
	h := &Harness{sessions: newSessionBook()}
	for _, id := range []string{"running", "between two"} {
		if err := h.sessions.reserve(id); err != nil {
			t.Fatal(err)
		}
		h.sessions.runStarted(id, "r1")
	}
	h.sessions.runEnded("between two", "r1")
	ids := []string{"idle", "running", "between two", "new"}
	for _, id := range ids[:3] {
		h.sessions.remember(id, titled("stored"), h.sessions.changesSoFar())
	}
	fillFacts(&h.sessions, maxHeldFacts-3)
	h.sessions.remember("new", titled("stored"), h.sessions.changesSoFar())
	holdsFacts(t, &h.sessions, ids, "running", "between two", "new")
	if waiting := len(h.sessions.unstored()); waiting != maxHeldFacts-3 {
		t.Errorf("%d titles wait to be stored, want all %d", waiting, maxHeldFacts-3)
	}
}

// reset takes nothing over from the facts it replaces, and delete leaves none,
// while others read and change the book.
func TestSessionBookResetsAndDeletesUnderConcurrentUse(t *testing.T) {
	t.Parallel()
	book := newSessionBook()
	var wg sync.WaitGroup
	for worker := range 8 {
		wg.Go(func() {
			own := fmt.Sprintf("own-%d", worker)
			for i := range 100 {
				book.remember("shared", facts{runs: i}, book.changesSoFar())
				book.note("shared", map[string]string{contract.SessionTitle: own})
				book.view("shared", facts{runs: i}, book.changesSoFar())
				book.unstored()
				book.forget("shared")
				book.reset(own, facts{ran: true}.with(titled("old").stored, untitled("pending").unstored))
				book.reset(own, titled("new"))
				if f, ok := book.factsOf(own); !ok || f.title != "new" || len(f.unstored) != 0 || f.ran {
					t.Errorf("after a reset the book holds %+v (%t)", f, ok)
				}
				book.forget(own)
				if _, ok := book.factsOf(own); ok {
					t.Error("the facts are still held after their delete")
				}
			}
		})
	}
	wg.Wait()
	if len(book.entries) != 0 {
		t.Errorf("holds %d Sessions, want none", len(book.entries))
	}
}

// onePin is a ToolPin of one server without tools.
type onePin struct{}

func (onePin) Names() []string                                { return []string{"fix"} }
func (onePin) List(_ context.Context, name string) ToolServer { return ToolServer{Name: name} }
func (onePin) Release()                                       {}
