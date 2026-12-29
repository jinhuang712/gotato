package window

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestDraftStoreConcurrentBuildsMergeSafely(t *testing.T) {
	path := filepath.Join(t.TempDir(), draftsFile)
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

	// Open two independent stores before either writes (simulating two Desktop builds).
	storeA := newDraftStore(path, func() time.Time { return now })
	storeB := newDraftStore(path, func() time.Time { return now.Add(time.Second) })
	dA, dB := newDraft(), newDraft()
	hA, hB := newHanding(dA, nil, nil, nil), newHanding(dB, nil, nil, nil)

	storeA.active = "s1"
	dA.words.Set("draft from build A")
	storeA.flush(dA, &hA)

	storeB.active = "s2"
	dB.words.Set("draft from build B")
	storeB.flush(dB, &hB)

	// Build A updates s1 again; s2 from build B must survive.
	dA.words.Set("draft from build A v2")
	storeA.flush(dA, &hA)

	reloaded := newDraftStore(path, nil)
	if got := reloaded.bySession["s1"].text; got != "draft from build A v2" {
		t.Fatalf("s1 = %q, want %q", got, "draft from build A v2")
	}
	if got := reloaded.bySession["s2"].text; got != "draft from build B" {
		t.Fatalf("s2 = %q, want %q", got, "draft from build B")
	}
}

func TestDraftStoreConcurrentLRUUpdatePreservesNewerDraft(t *testing.T) {
	path := filepath.Join(t.TempDir(), draftsFile)
	base := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)

	seed := newDraftStore(path, func() time.Time { return base })
	dSeed := newDraft()
	hSeed := newHanding(dSeed, nil, nil, nil)
	seed.active = "active-empty"
	for i := range maxSavedDrafts {
		id := fmt.Sprintf("s-%03d", i)
		seed.bySession[id] = savedDraft{text: "orig " + id, updated: base.Add(time.Duration(i) * time.Second)}
	}
	seed.flush(dSeed, &hSeed)

	// Open two concurrent stores before either edits; A refreshes oldest s-000, B adds 101st s-100.
	nowA := base.Add(200 * time.Second)
	nowB := base.Add(150 * time.Second)
	storeA := newDraftStore(path, func() time.Time { return nowA })
	storeB := newDraftStore(path, func() time.Time { return nowB })
	dA, dB := newDraft(), newDraft()
	hA, hB := newHanding(dA, nil, nil, nil), newHanding(dB, nil, nil, nil)

	storeA.active = "s-000"
	dA.words.Set("refreshed oldest by A")
	storeA.flush(dA, &hA)

	storeB.active = "s-100"
	dB.words.Set("new 101st by B")
	storeB.flush(dB, &hB)

	reloaded := newDraftStore(path, nil)
	if len(reloaded.bySession) != maxSavedDrafts {
		t.Fatalf("reloaded %d drafts, want %d", len(reloaded.bySession), maxSavedDrafts)
	}
	if got := reloaded.bySession["s-000"].text; got != "refreshed oldest by A" {
		t.Fatalf("A's newly updated s-000 was falsely evicted: got %q", got)
	}
	if got := reloaded.bySession["s-100"].text; got != "new 101st by B" {
		t.Fatalf("B's s-100 missing: got %q", got)
	}
	if _, evicted := reloaded.bySession["s-001"]; evicted {
		t.Error("expected true oldest s-001 to be evicted at 100-draft cap")
	}
}

func TestDraftStoreStaleRescuePromotesNewerDiskAndRescuedRevisions(t *testing.T) {
	t.Run("stale build rescue does not overwrite newer rescued revision", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), draftsFile)
		t0 := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
		t1 := t0.Add(time.Minute)

		seed := newDraftStore(path, func() time.Time { return t0 })
		dSeed := newDraft()
		hSeed := newHanding(dSeed, nil, nil, nil)
		seed.active = "s1"
		dSeed.words.Set("stale text")
		seed.flush(dSeed, &hSeed)

		storeA := newDraftStore(path, func() time.Time { return t1 })
		storeB := newDraftStore(path, func() time.Time { return t0 })
		dA, dB := newDraft(), newDraft()
		hA, hB := newHanding(dA, nil, nil, nil), newHanding(dB, nil, nil, nil)
		var rescuedA, rescuedB []unsent
		storeA.rescued = func() []unsent { return rescuedA }
		storeB.rescued = func() []unsent { return rescuedB }

		storeA.active = "s1"
		dA.words.Set("newer edited text")
		storeA.switchTo("s2", dA, &hA)
		entryA, _ := storeA.take("s1")
		rescuedA = []unsent{{text: said(entryA.text), why: deletedDraftWhy, persist: true, rescueID: "deleted:s1", updated: entryA.updated}}
		storeA.flush(dA, &hA)

		entryB, _ := storeB.take("s1")
		rescuedB = []unsent{{text: said(entryB.text), why: deletedDraftWhy, persist: true, rescueID: "deleted:s1", updated: entryB.updated}}
		storeB.flush(dB, &hB)

		reloaded := newDraftStore(path, nil)
		if len(reloaded.initialRescued) != 1 || reloaded.initialRescued[0].text != "newer edited text" {
			t.Fatalf("stale rescue overwrote newer revision: %+v", reloaded.initialRescued)
		}
	})

	t.Run("stale build rescue promotes newer on-disk draft when A saved and quit without rescuing", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), draftsFile)
		t0 := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
		t1 := t0.Add(time.Minute)

		seed := newDraftStore(path, func() time.Time { return t0 })
		dSeed := newDraft()
		hSeed := newHanding(dSeed, nil, nil, nil)
		seed.active = "s1"
		dSeed.words.Set("stale text")
		seed.flush(dSeed, &hSeed)

		// Both builds load initial draft; A updates s1 on disk and quits without rescuing.
		storeA := newDraftStore(path, func() time.Time { return t1 })
		storeB := newDraftStore(path, func() time.Time { return t0 })
		dA, dB := newDraft(), newDraft()
		hA, hB := newHanding(dA, nil, nil, nil), newHanding(dB, nil, nil, nil)
		var rescuedB []unsent
		storeB.rescued = func() []unsent { return rescuedB }

		storeA.active = "s1"
		dA.words.Set("newer edited text saved before quit")
		storeA.flush(dA, &hA)

		// External delete occurs; stale build B rescues its old copy of s1.
		entryB, _ := storeB.take("s1")
		rescuedB = []unsent{{text: said(entryB.text), why: deletedDraftWhy, persist: true, rescueID: "deleted:s1", updated: entryB.updated}}
		storeB.flush(dB, &hB)

		reloaded := newDraftStore(path, nil)
		if _, stillDraft := reloaded.bySession["s1"]; stillDraft {
			t.Fatal("deleted s1 remained in active drafts map")
		}
		if len(reloaded.initialRescued) != 1 || reloaded.initialRescued[0].text != "newer edited text saved before quit" {
			t.Fatalf("stale rescue erased newer on-disk draft: %+v", reloaded.initialRescued)
		}
	})
}

func TestDraftStoreDetachedCreationFailureIsolatesPendingConversation(t *testing.T) {
	r := slowRig(t)
	r.say("first-a", 0)
	r.tt.Type("follow-up A")
	r.app.startNew()
	settle(r.tt)
	r.say("first-b", 0)
	r.tt.Type("follow-up B")

	// Fail creation A while creation B is awaiting NewSession.
	r.daemon.slow <- errRefused
	r.until("both detached A messages queued", func() bool { return len(r.app.unsent.Peek()) >= 2 })
	if got := r.app.draft.Peek(); got != "follow-up B" {
		t.Fatalf("detached creation A contaminated B's composer: got %q, want %q", got, "follow-up B")
	}
	var queued []string
	for _, m := range r.app.unsent.Peek() {
		queued = append(queued, m.text)
	}
	if !slices.Contains(queued, "first-a") || !slices.Contains(queued, "follow-up A") {
		t.Fatalf("expected both detached A messages queued, got %q", queued)
	}
	// Let creation B finish; B keeps only follow-up B.
	r.daemon.slow <- nil
	r.daemon.slow <- nil
	r.until("B created", func() bool { return r.app.convs.byID["s1"] != nil })
	if got := r.app.draft.Peek(); got != "follow-up B" {
		t.Fatalf("created conversation B holds %q, want %q", got, "follow-up B")
	}
	// Verify no spurious session contamination in B's submitted prompts.
	if n := r.daemon.count(func() int { return len(r.daemon.prompts) }); n != 1 || r.daemon.prompts[0].Text != "first-b" {
		t.Fatalf("unexpected prompts sent to B: %+v", r.daemon.prompts)
	}
}
