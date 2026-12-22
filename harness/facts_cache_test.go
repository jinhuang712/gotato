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
	"github.com/jinhuang712/gotato/models"
)

// fillFacts puts n Sessions in the cache that nothing may evict, since each has
// a title yet to be stored.
func fillFacts(c *factsCache, n int) {
	for i := range n {
		c.reset(fmt.Sprintf("pending-%d", i), facts{reported: "a title"})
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

// A read of the store keeps what waits to be stored of the same Record, takes
// nothing over from another one, and does not take the place of a newer one.
func TestFactsCacheRemembersByRecordGeneration(t *testing.T) {
	t.Parallel()
	born := time.Now()
	old := facts{
		title: "Old", reported: "Pending", workspace: "old", byPerson: true, ran: true, notified: true,
		spawnMode: contract.SpawnModeDetach, createdAt: born, epoch: "e1", runs: 1,
	}
	merged := facts{
		title: "Old", reported: "Pending", workspace: "new", byPerson: true, ran: true, notified: true,
		spawnMode: contract.SpawnModeDetach, createdAt: born, epoch: "e1", runs: 2,
	}
	for _, c := range []struct {
		what           string
		read           facts
		returned, held facts
	}{
		{"a later read of the Record", facts{title: "Old", workspace: "new", createdAt: born, runs: 2}, merged, merged},
		{
			"another epoch", facts{title: "New", createdAt: born, epoch: "e2", runs: 2},
			facts{title: "New", createdAt: born, epoch: "e2", runs: 2}, facts{title: "New", createdAt: born, epoch: "e2", runs: 2},
		},
		{
			"a newer Record", facts{title: "New", createdAt: born.Add(time.Second)},
			facts{title: "New", createdAt: born.Add(time.Second)}, facts{title: "New", createdAt: born.Add(time.Second)},
		},
		{
			"a stale read of an older Record", facts{title: "Older", createdAt: born.Add(-time.Second)},
			facts{title: "Older", createdAt: born.Add(-time.Second)}, old,
		},
	} {
		cache := newFactsCache()
		cache.reset("s", old)
		returned, over := cache.remember("s", c.read)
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
	stored := facts{title: "Stored", workspace: "new", epoch: "e1"}
	if got := cache.view("s", stored); !reflect.DeepEqual(got, stored) {
		t.Errorf("view of a Session not held = %+v, want %+v", got, stored)
	}
	holdsFacts(t, &cache, []string{"s"})
	held := facts{title: "Stored", reported: "Pending", workspace: "old", epoch: "e1"}
	cache.reset("s", held)
	if got := cache.view("s", stored); got.shownTitle() != "Pending" || got.workspace != "new" {
		t.Errorf("view = %+v, want the pending title over the stored facts", got)
	}
	if got := cache.view("s", facts{title: "Other", epoch: "e2"}); got.shownTitle() != "Other" {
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
	cache.reset("s", facts{title: "Before"})
	copied, _ := cache.get("s")
	cache.update("s", func(f *facts) { f.title = "After" })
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
		cache.reset(id, facts{title: "stored"})
	}
	fillFacts(&cache, maxCachedSessions-len(ids))
	inFlight := map[string]bool{"running": true}
	cache.prune("kept", pruneSnapshot{upTo: cache.lastPut(), inFlight: inFlight})
	holdsFacts(t, &cache, ids, ids...)

	fillFacts(&cache, maxCachedSessions)
	cache.prune("kept", pruneSnapshot{upTo: cache.lastPut(), inFlight: inFlight})
	holdsFacts(t, &cache, ids, "kept", "running")
	if got := len(cache.pendingTitles()); got != maxCachedSessions {
		t.Errorf("%d titles wait to be stored, want %d", got, maxCachedSessions)
	}
}

// One Session over the bound costs the cache one, however many are idle.
func TestFactsCachePruneStopsAtItsBound(t *testing.T) {
	t.Parallel()
	cache := newFactsCache()
	for i := range maxCachedSessions {
		if _, over := cache.remember(fmt.Sprint(i), facts{}); over {
			t.Fatalf("over its bound with %d Sessions", i+1)
		}
	}
	if _, over := cache.remember("last", facts{}); !over {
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
	cache.remember("remembered", facts{createdAt: born})
	cache.remember("stale", facts{createdAt: born.Add(-time.Second)})
	cache.update("updated", func(f *facts) { f.byPerson = true })
	cache.prune("", seen)
	holdsFacts(t, &cache, ids, ids[1:]...)
}

// A Run marked after the snapshot of a prune, even while that waits for the
// cache, has it drop nothing, whether the Run was reserved here or the Runner
// started it by itself. The next prune drops what is idle.
func TestFactsCachePruneIsCalledOffByANewRun(t *testing.T) {
	t.Parallel()
	for what, mark := range map[string]func(t *testing.T, h *Harness){
		"a Run is reserved": func(t *testing.T, h *Harness) {
			if err := h.reserve("s"); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(h.runs.Done)
		},
		"the watch sees a Run that nobody reserved": func(_ *testing.T, h *Harness) { h.runStarted("s", "r1") },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			h := newRig(t, testkit.NewFakeModel(), nil).h
			ids := []string{"idle", "s"}
			for _, id := range ids {
				h.sessions.reset(id, facts{title: "stored"})
			}
			fillFacts(&h.sessions, maxCachedSessions)
			seen := h.pruneSnapshot()
			h.sessions.mu.Lock()
			over := untilItWaits(t, func() { h.sessions.prune("", seen) })
			mark(t, h)
			h.sessions.mu.Unlock()
			<-over
			holdsFacts(t, &h.sessions, ids, ids...)
			h.pruneSessions("")
			holdsFacts(t, &h.sessions, ids, "s")
		})
	}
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
			t.Cleanup(h.runs.Done)
			rec, err := h.openRecord(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			read := factsOfRecord(rec)
			if _, err := h.factsForMutation(t.Context(), id); err != nil {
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
			if f := h.remember(id, read); !f.byPerson {
				t.Error("the Run's read of the Record took back that the person gave the title")
			}
			h.report(id, "Agent")
			if f, _ := h.sessions.get(id); f.reported != "" {
				t.Errorf("the Agent's title %q takes the place of the person's", f.reported)
			}
		})
	}
}

// pruneSessions notes how new the facts are before it looks at the Runs: what
// changes while it waits for these stays.
func TestFactsCachePruneNotesTheFactsBeforeTheRuns(t *testing.T) {
	t.Parallel()
	h := &Harness{sessions: newFactsCache()}
	ids := []string{"idle", "renamed"}
	for _, id := range ids {
		h.sessions.reset(id, facts{title: "stored"})
	}
	fillFacts(&h.sessions, maxCachedSessions)
	h.mu.Lock()
	over := untilItWaits(t, func() { h.pruneSessions("") })
	h.sessions.update("renamed", func(f *facts) { f.byPerson = true })
	h.mu.Unlock()
	<-over
	holdsFacts(t, &h.sessions, ids, "renamed")
}

// Remembering one Session too many evicts an idle one, and none with a Run in
// flight or admitted here.
func TestFactsCacheKeepsTheRunsInFlight(t *testing.T) {
	t.Parallel()
	h := &Harness{
		sessions:   newFactsCache(),
		running:    map[string]models.RunID{"running": "r1"},
		admissions: map[string]*runAdmission{"admitted": {}},
	}
	ids := []string{"idle", "running", "admitted", "new"}
	for _, id := range ids[:3] {
		h.remember(id, facts{title: "stored"})
	}
	fillFacts(&h.sessions, maxCachedSessions-3)
	h.remember("new", facts{title: "stored"})
	holdsFacts(t, &h.sessions, ids, "running", "admitted", "new")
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
				cache.remember("shared", facts{runs: i})
				cache.update("shared", func(f *facts) { f.reported = own })
				cache.view("shared", facts{runs: i})
				cache.pendingTitles()
				cache.prune("shared", pruneSnapshot{upTo: cache.lastPut()})
				cache.delete("shared")
				cache.reset(own, facts{title: "old", reported: "pending", byPerson: true})
				cache.reset(own, facts{title: "new"})
				if f, ok := cache.get(own); !ok || f.title != "new" || f.reported != "" || f.byPerson {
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
		"pruneSessions":   func(h *Harness) { h.pruneSessions("s") },
		"titlesInFlight":  func(h *Harness) { h.titlesInFlight() },
		"setRunWorkspace": func(h *Harness) { h.setRunWorkspace("s", "ws") },
		"forget":          func(h *Harness) { h.forget("s") },
		"resetFacts":      func(h *Harness) { h.resetFacts("s", facts{}) },
		"listPinnedMCP":   func(h *Harness) { _, _, _ = h.listPinnedMCP(context.Background(), "s") },
		"mcpServersOf":    func(h *Harness) { h.mcpServersOf("s") },
	} {
		for _, c := range []struct {
			name  string
			locks func(h *Harness) (busy, free *sync.Mutex)
		}{
			{"the facts are busy", func(h *Harness) (busy, free *sync.Mutex) { return &h.sessions.mu, &h.mu }},
			{"the Runs are busy", func(h *Harness) (busy, free *sync.Mutex) { return &h.mu, &h.sessions.mu }},
		} {
			t.Run(what+"/"+c.name, func(t *testing.T) {
				t.Parallel()
				h := &Harness{
					sessions:   newFactsCache(),
					running:    map[string]models.RunID{"s": "r1"},
					admissions: map[string]*runAdmission{"s": {}},
					mcpPins:    map[string]*mcpRunPin{},
				}
				h.sessions.reset("s", facts{})
				h.setMCPPin("s", onePin{})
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
	eventually(t, "the step to wait for a lock", func() bool {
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
