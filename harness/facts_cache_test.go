package harness

import (
	"context"
	"fmt"
	"reflect"
	"runtime/pprof"
	"slices"
	"strconv"
	"strings"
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

// fillFacts puts n Sessions in the cache that nothing may evict, since each has
// a title yet to be stored.
func fillFacts(c *factsCache, n int) {
	for i := range n {
		c.reset(fmt.Sprintf("pending-%d", i), untitled("a title"))
	}
}

// holdsFacts fails the test unless the cache holds facts of just those of ids
// that want names.
func holdsFacts(t *testing.T, c *factsCache, ids []string, want ...string) {
	t.Helper()
	var held []string
	for _, id := range ids {
		if _, ok := c.get(id); ok {
			held = append(held, id)
		}
	}
	if !slices.Equal(held, want) {
		t.Errorf("of %v the cache holds %v, want %v", ids, held, want)
	}
}

// A read of the store keeps what waits to be stored of the same Record, and what
// was changed here since it began. It takes nothing over from another Record,
// and does not take the place of a newer one.
func TestFactsCacheRemembersByRecordGeneration(t *testing.T) {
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
	newer, older := of(facts{createdAt: born.Add(time.Second)}, "New"), of(facts{createdAt: born.Add(-time.Second)}, "Older")
	for _, c := range []struct {
		what           string
		read           facts
		beforeChange   bool
		returned, held facts
	}{
		{"a later read of the Record", later, false, is(later.with(later.stored, old.unstored)), is(later.with(later.stored, old.unstored))},
		{"a read that began before a change", later, true, is(later.with(old.stored, old.unstored)), is(later.with(old.stored, old.unstored))},
		{
			"a read after the person renamed", renamed, false,
			is(renamed.with(renamed.stored, map[string]string{contract.SessionNotified: metadataTrue})),
			is(renamed.with(renamed.stored, map[string]string{contract.SessionNotified: metadataTrue})),
		},
		{"another epoch", otherEpoch, false, otherEpoch, otherEpoch},
		{"a newer Record", newer, true, newer, newer},
		{"a stale read of an older Record", older, false, older, old},
	} {
		cache := newFactsCache()
		cache.reset("s", old)
		asOf := cache.lastPut()
		if c.beforeChange {
			cache.update("s", func(*facts) {})
		}
		returned, over := cache.remember("s", c.read, asOf)
		if !reflect.DeepEqual(returned, c.returned) || over {
			t.Errorf("%s: returned %+v (over %t), want %+v", c.what, returned, over, c.returned)
		}
		if held, _ := cache.get("s"); !reflect.DeepEqual(held, c.held) {
			t.Errorf("%s: held %+v, want %+v", c.what, held, c.held)
		}
	}
}

// view lays what waits to be stored over the stored facts, and leaves the cache
// as it was, whether it holds the Session or not.
func TestFactsCacheViewLeavesTheCache(t *testing.T) {
	t.Parallel()
	cache := newFactsCache()
	stored := facts{epoch: "e1"}.with(map[string]string{contract.SessionTitle: "Stored", contract.SessionWorkspace: "new"}, nil)
	if got := cache.view("s", stored, 0); !reflect.DeepEqual(got, stored) {
		t.Errorf("view of a Session not held = %+v, want %+v", got, stored)
	}
	holdsFacts(t, &cache, []string{"s"})
	held := facts{epoch: "e1"}.with(
		map[string]string{contract.SessionTitle: "Stored", contract.SessionWorkspace: "old"}, map[string]string{contract.SessionTitle: "Pending"})
	cache.reset("s", held)
	if got := cache.view("s", stored, cache.lastPut()); got.title != "Pending" || got.workspace != "new" {
		t.Errorf("view = %+v, want the pending title over the stored facts", got)
	}
	other := facts{epoch: "e2"}.with(map[string]string{contract.SessionTitle: "Other"}, nil)
	if got := cache.view("s", other, cache.lastPut()); got.title != "Other" {
		t.Errorf("view of another Record = %+v, want it as stored", got)
	}
	if got, _ := cache.get("s"); !reflect.DeepEqual(got, held) {
		t.Errorf("after the views the cache holds %+v, want %+v", got, held)
	}
}

// What get returned is a copy: neither side sees what the other changes. A
// Session that is not held is not added by a change of it.
func TestFactsCacheUpdatesOnlyWhatItHolds(t *testing.T) {
	t.Parallel()
	cache := newFactsCache()
	cache.reset("s", titled("Before"))
	copied, _ := cache.get("s")
	cache.store("s", map[string]string{contract.SessionTitle: "After"})
	if copied.title != "Before" {
		t.Errorf("a copy taken before the change has the title %q", copied.title)
	}
	copied.title = "Mine"
	if held, _ := cache.get("s"); held.title != "After" {
		t.Errorf("title held = %q, want After", held.title)
	}
	cache.update("missing", func(*facts) { t.Error("a Session that is not held was changed") })
	if f, ok := cache.get("missing"); ok || f.title != "" {
		t.Errorf("get of a Session not held = %+v, %t", f, ok)
	}
}

// prune evicts what is idle and stored until the cache is within its bound, and
// nothing past it.
func TestFactsCachePruneKeepsWhatIsInUse(t *testing.T) {
	t.Parallel()
	cache := newFactsCache()
	ids := []string{"idle-1", "idle-2", "kept", "running"}
	for _, id := range ids {
		cache.reset(id, titled("stored"))
	}
	fillFacts(&cache, maxCachedSessions-len(ids))
	inFlight := map[string]bool{"running": true}
	cache.prune("kept", pruneSnapshot{upTo: cache.lastPut(), inFlight: inFlight})
	holdsFacts(t, &cache, ids, ids...)

	fillFacts(&cache, maxCachedSessions)
	cache.prune("kept", pruneSnapshot{upTo: cache.lastPut(), inFlight: inFlight})
	holdsFacts(t, &cache, ids, "kept", "running")
	if got := len(cache.unstored()); got != maxCachedSessions {
		t.Errorf("%d titles wait to be stored, want %d", got, maxCachedSessions)
	}
}

// One Session over the bound costs the cache one, however many are idle.
func TestFactsCachePruneStopsAtItsBound(t *testing.T) {
	t.Parallel()
	cache := newFactsCache()
	for i := range maxCachedSessions {
		if _, over := cache.remember(strconv.Itoa(i), facts{}, cache.lastPut()); over {
			t.Fatalf("over its bound with %d Sessions", i+1)
		}
	}
	if _, over := cache.remember("last", facts{}, cache.lastPut()); !over {
		t.Fatal("not over its bound")
	}
	cache.prune("last", pruneSnapshot{upTo: cache.lastPut()})
	if len(cache.items) != maxCachedSessions {
		t.Errorf("holds %d Sessions, want %d", len(cache.items), maxCachedSessions)
	}
	holdsFacts(t, &cache, []string{"last"}, "last")
}

// What was put, changed or read again after the snapshot stays, also when the
// read was of an older Record.
func TestFactsCachePruneKeepsWhatIsNewerThanItsSnapshot(t *testing.T) {
	t.Parallel()
	cache := newFactsCache()
	ids := []string{"idle", "remembered", "stale", "updated"}
	born := time.Now()
	for _, id := range ids {
		cache.reset(id, facts{createdAt: born})
	}
	fillFacts(&cache, maxCachedSessions)
	seen := pruneSnapshot{upTo: cache.lastPut()}
	cache.remember("remembered", facts{createdAt: born}, cache.lastPut())
	cache.remember("stale", facts{createdAt: born.Add(-time.Second)}, cache.lastPut())
	cache.update("updated", func(f *facts) { f.ran = true })
	cache.prune("", seen)
	holdsFacts(t, &cache, ids, ids[1:]...)
}

// A Run marked after the snapshot of a prune, even while that waits for the
// cache, has it drop nothing. The next prune drops what is idle.
func TestFactsCachePruneIsCalledOffByANewRun(t *testing.T) {
	t.Parallel()
	h := newRig(t, testkit.NewFakeModel(), nil).h
	ids := []string{"idle", "s"}
	for _, id := range ids {
		h.sessions.reset(id, titled("stored"))
	}
	fillFacts(&h.sessions, maxCachedSessions)
	seen := h.pruneSnapshot()
	h.sessions.mu.Lock()
	over := untilItWaits(t, func() { h.sessions.prune("", seen) })
	if err := h.reserve("s"); err != nil {
		t.Error(err)
	}
	t.Cleanup(h.ledger.wg.Done)
	h.sessions.mu.Unlock()
	<-over
	holdsFacts(t, &h.sessions, ids, ids...)
	h.pruneSessions("")
	holdsFacts(t, &h.sessions, ids, "s")
}

// A prune that looked at the Runs before a Run of the Session was reserved does
// not lose that the person renamed it: the Run read the Record before the
// rename, and only the cache knows of it once that read is remembered.
func TestFactsCachePruneLosesNoRenameDuringAnAdmission(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		what        string
		renameFirst bool
	}{
		{"the rename is stored before the prune", true},
		{"the prune comes between the look and the write of the rename", false},
	} {
		t.Run(c.what, func(t *testing.T) {
			t.Parallel()
			r := newRig(t, testkit.NewFakeModel(), nil)
			h, id := r.h, r.create("ws").ID
			fillFacts(&h.sessions, maxCachedSessions)

			seen := h.pruneSnapshot()
			if err := h.reserve(id); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(h.ledger.wg.Done)
			asOf := h.sessions.lastPut()
			rec, err := h.openRecord(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			read := h.factsOfRecord(rec)
			if _, err := h.factsNow(t.Context(), id); err != nil {
				t.Fatal(err)
			}
			steps := []func(){
				func() {
					if err := h.applyPersonTitle(id, "Person"); err != nil {
						t.Fatal(err)
					}
				},
				func() { h.sessions.prune("", seen) },
			}
			if !c.renameFirst {
				slices.Reverse(steps)
			}
			for _, step := range steps {
				step()
				holdsFacts(t, &h.sessions, []string{id}, id)
			}
			if f := h.remember(id, read, asOf); !f.byPerson {
				t.Error("the Run's read of the Record took back that the person gave the title")
			}
			h.titleReported(id, "Agent")
			if f, _ := h.sessions.get(id); len(f.unstored) != 0 || f.title != "Person" {
				t.Errorf("the Agent's title %q takes the place of the person's", f.title)
			}
		})
	}
}

// pruneSessions notes how new the facts are before it looks at the Runs: what
// changes while it waits for these stays.
func TestFactsCachePruneNotesTheFactsBeforeTheRuns(t *testing.T) {
	t.Parallel()
	h := &Harness{sessions: newFactsCache(), ledger: newRunLedger()}
	ids := []string{"idle", "renamed"}
	for _, id := range ids {
		h.sessions.reset(id, titled("stored"))
	}
	fillFacts(&h.sessions, maxCachedSessions)
	h.ledger.mu.Lock()
	over := untilItWaits(t, func() { h.pruneSessions("") })
	h.sessions.update("renamed", func(f *facts) { f.ran = true })
	h.ledger.mu.Unlock()
	<-over
	holdsFacts(t, &h.sessions, ids, "renamed")
}

// Remembering one Session too many evicts an idle one, and none with a Run in
// flight or admitted here.
func TestFactsCacheKeepsTheRunsInFlight(t *testing.T) {
	t.Parallel()
	h := &Harness{sessions: newFactsCache(), ledger: newRunLedger()}
	for _, id := range []string{"running", "between two"} {
		if err := h.ledger.reserve(id); err != nil {
			t.Fatal(err)
		}
		h.ledger.runStarted(id, "r1")
	}
	h.ledger.runEnded("between two", "r1")
	ids := []string{"idle", "running", "between two", "new"}
	for _, id := range ids[:3] {
		h.remember(id, titled("stored"), h.sessions.lastPut())
	}
	fillFacts(&h.sessions, maxCachedSessions-3)
	h.remember("new", titled("stored"), h.sessions.lastPut())
	holdsFacts(t, &h.sessions, ids, "running", "between two", "new")
}

// reset takes nothing over from the facts it replaces, and delete leaves none,
// while others read and change the cache.
func TestFactsCacheResetsAndDeletesUnderConcurrentUse(t *testing.T) {
	t.Parallel()
	cache := newFactsCache()
	var wg sync.WaitGroup
	for worker := range 8 {
		wg.Go(func() {
			own := fmt.Sprintf("own-%d", worker)
			for i := range 100 {
				cache.remember("shared", facts{runs: i}, cache.lastPut())
				cache.note("shared", map[string]string{contract.SessionTitle: own})
				cache.view("shared", facts{runs: i}, cache.lastPut())
				cache.unstored()
				cache.prune("shared", pruneSnapshot{upTo: cache.lastPut()})
				cache.delete("shared")
				cache.reset(own, facts{ran: true}.with(titled("old").stored, untitled("pending").unstored))
				cache.reset(own, titled("new"))
				if f, ok := cache.get(own); !ok || f.title != "new" || len(f.unstored) != 0 || f.ran {
					t.Errorf("after a reset the cache holds %+v (%t)", f, ok)
				}
				cache.delete(own)
				if _, ok := cache.get(own); ok {
					t.Error("the facts are still held after their delete")
				}
			}
		})
	}
	wg.Wait()
	if len(cache.items) != 0 {
		t.Errorf("holds %d Sessions, want none", len(cache.items))
	}
}

// onePin is a ToolPin of one server without tools.
type onePin struct{}

func (onePin) Names() []string                                { return []string{"fix"} }
func (onePin) List(_ context.Context, name string) ToolServer { return ToolServer{Name: name} }
func (onePin) Release()                                       {}

// What reads or changes both the facts and the state of the Runs takes one lock
// at a time: while it waits for either, the other is free.
func TestFactsCacheAndRunStateAreLockedApart(t *testing.T) {
	t.Parallel()
	for what, step := range map[string]func(h *Harness){
		"pruneSessions":  func(h *Harness) { h.pruneSessions("s") },
		"titlesInFlight": func(h *Harness) { h.titlesInFlight() },
		"forget":         func(h *Harness) { h.forget("s") },
		"resetFacts":     func(h *Harness) { h.resetFacts("s", facts{}) },
		"listPinnedMCP":  func(h *Harness) { _, _, _ = h.listPinnedMCP(context.Background(), "s") },
		"mcpServersOf":   func(h *Harness) { h.mcpServersOf("s") },
	} {
		for _, c := range []struct {
			name  string
			locks func(h *Harness) (busy, free *sync.Mutex)
		}{
			{"the facts are busy", func(h *Harness) (busy, free *sync.Mutex) { return &h.sessions.mu, &h.ledger.mu }},
			{"the Runs are busy", func(h *Harness) (busy, free *sync.Mutex) { return &h.ledger.mu, &h.sessions.mu }},
		} {
			t.Run(what+"/"+c.name, func(t *testing.T) {
				t.Parallel()
				h := &Harness{sessions: newFactsCache(), ledger: newRunLedger()}
				mustReserve(t, &h.ledger)
				h.ledger.withRun("s", func(run *inFlight) { run.mcp = &mcpRunPin{held: onePin{}, servers: map[string]ToolServer{}} })
				h.sessions.reset("s", facts{})
				busy, free := c.locks(h)
				waitsWithout(t, busy, free, func() { step(h) })
			})
		}
	}
}

// waitsWithout fails the test when step holds free while it waits for busy.
func waitsWithout(t *testing.T, busy, free *sync.Mutex, step func()) {
	t.Helper()
	busy.Lock()
	over := untilItWaits(t, step)
	if free.TryLock() {
		free.Unlock()
	} else {
		t.Error("the other lock is held meanwhile")
	}
	busy.Unlock()
	<-over
}

// untilItWaits runs step in a goroutine of its own and returns once that waits
// for a mutex, as its stack says. The channel is closed when step is over.
func untilItWaits(t *testing.T, step func()) (over <-chan struct{}) {
	t.Helper()
	done := make(chan struct{})
	go pprof.Do(t.Context(), pprof.Labels("step", t.Name()), func(context.Context) {
		defer close(done)
		step()
	})
	label := strconv.Quote(t.Name())
	testkit.Eventually(t, "the step to wait for a lock", func() bool {
		var stacks strings.Builder
		if err := pprof.Lookup("goroutine").WriteTo(&stacks, 1); err != nil {
			t.Fatal(err)
		}
		for stack := range strings.SplitSeq(stacks.String(), "\n\n") {
			if strings.Contains(stack, label) && strings.Contains(stack, "SemacquireMutex") {
				return true
			}
		}
		return false
	})
	return done
}
