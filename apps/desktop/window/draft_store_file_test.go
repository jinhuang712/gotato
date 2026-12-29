package window

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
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

func TestDraftStoreLiveRescueSyncAndConflictPreservation(t *testing.T) {
	t.Run("live Restore draft before restart returns promoted newer revision and clears disk", func(t *testing.T) {
		dir := t.TempDir()
		prefsPath := filepath.Join(dir, "window.json")
		t0 := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
		t1 := t0.Add(time.Minute)
		sessions := []contract.SessionInfo{{ID: "s1", Title: "Alpha"}, {ID: "s2", Title: "Beta"}}

		// Build B opens with initial stale draft in s1; build A saves newer text to disk and quits.
		rB := newDraftRig(t, prefsPath, sessions)
		rB.app.drafts.now = func() time.Time { return t0 }
		rB.app.open("s1")
		rB.until("s1 read", func() bool { return rB.app.convs.byID["s1"].read.Peek() })
		rB.tt.Type("stale text in B")
		rB.app.open("s2")
		rB.until("s2 read", func() bool { return rB.app.convs.byID["s2"].read.Peek() })

		storeA := newDraftStore(filepath.Join(dir, draftsFile), func() time.Time { return t1 })
		dA := newDraft()
		hA := newHanding(dA, nil, nil, nil)
		storeA.active = "s1"
		dA.words.Set("newer text from A")
		storeA.flush(dA, &hA)

		// External delete notifies B; live Restore draft BEFORE restart must yield A's newer text.
		rB.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s2", Title: "Beta"}})
		settle(rB.tt)
		rB.clickNamed("Restore draft")
		settle(rB.tt)
		if got := rB.app.draft.Peek(); got != "newer text from A" {
			t.Fatalf("live Restore draft returned stale text %q, want %q", got, "newer text from A")
		}
		rB.app.Close()

		// Restarting after live restore must not resurrect the rescue banner.
		rC := newDraftRig(t, prefsPath, []contract.SessionInfo{{ID: "s2", Title: "Beta"}})
		if rC.shows(deletedDraftWhy) {
			t.Fatal("rescued banner reappeared after live restore")
		}
	})

	t.Run("equal-timestamp attachment-only conflict keeps both rescued copies", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, draftsFile)
		t0 := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
		fileA := filepath.Join(dir, "a.txt")
		fileB := filepath.Join(dir, "b.txt")
		_ = os.WriteFile(fileA, []byte("a"), 0o600)
		_ = os.WriteFile(fileB, []byte("b"), 0o600)

		seed := newDraftStore(path, func() time.Time { return t0 })
		dSeed := newDraft()
		hSeed := newHanding(dSeed, nil, nil, nil)
		fA := contract.Attachment{Label: "File #1", Path: fileA}
		filesA := map[string]handed{fA.Label: {Attachment: fA, key: "a"}}
		seed.bySession["s1"] = savedDraft{text: written("[File #1] check", filesA), files: filesA, updated: t0}
		seed.active = "s2"
		seed.flush(dSeed, &hSeed)

		// Build B loads with same timestamp t0 but different attachment path fileB, then rescues.
		storeB := newDraftStore(path, func() time.Time { return t0 })
		dB := newDraft()
		hB := newHanding(dB, nil, nil, nil)
		fB := contract.Attachment{Label: "File #1", Path: fileB}
		filesB := map[string]handed{fB.Label: {Attachment: fB, key: "b"}}
		storeB.bySession["s1"] = savedDraft{text: written("[File #1] check", filesB), files: filesB, updated: t0}
		var rescuedB []unsent
		storeB.rescued = func() []unsent { return rescuedB }
		entryB, _ := storeB.take("s1")
		rescuedB = []unsent{{text: said(entryB.text), files: attachments(namedIn(entryB.text, entryB.files)), why: deletedDraftWhy, persist: true, rescueID: "deleted:s1", updated: t0}}
		storeB.flush(dB, &hB)

		reloaded := newDraftStore(path, nil)
		if len(reloaded.initialRescued) != 2 {
			t.Fatalf("expected both equal-timestamp attachment conflicts retained, got %+v", reloaded.initialRescued)
		}
		var paths []string
		for _, m := range reloaded.initialRescued {
			if len(m.files) == 1 {
				paths = append(paths, m.files[0].Path)
			}
		}
		if !slices.Contains(paths, fileA) || !slices.Contains(paths, fileB) {
			t.Fatalf("attachment conflict lost a path: got %q, want both %q and %q", paths, fileA, fileB)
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

func TestDraftStoreRescueSyncGuardsAttachmentsPendingAndDismissals(t *testing.T) {
	t.Run("aggregate image disk cap does not strip intact live rescue image before restart", func(t *testing.T) {
		dir := t.TempDir()
		prefsPath := filepath.Join(dir, "window.json")
		sessions := []contract.SessionInfo{{ID: "s1", Title: "Alpha"}, {ID: "s2", Title: "Beta"}}

		// Fill disk with 4x 512 KiB images (full 2 MiB budget) in other sessions.
		seed := newDraftStore(filepath.Join(dir, draftsFile), func() time.Time { return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC) })
		dSeed := newDraft()
		hSeed := newHanding(dSeed, nil, nil, nil)
		big := make([]byte, maxPersistedImageBytes)
		for i := range 4 {
			id := fmt.Sprintf("full-%d", i)
			img := contract.Attachment{Label: "Image #1", Data: big}
			files := map[string]handed{img.Label: {Attachment: img, key: id}}
			seed.bySession[id] = savedDraft{text: written("[Image #1] full", files), files: files, updated: time.Date(2026, 12, 29, 12, i, 0, 0, time.UTC)}
		}
		seed.active = "other"
		seed.flush(dSeed, &hSeed)

		r := newDraftRig(t, prefsPath, sessions)
		r.app.open("s1")
		r.until("s1 read", func() bool { return r.app.convs.byID["s1"].read.Peek() })
		r.pasteImage(pngOf(t, 4, 4, teal))
		r.tt.Type("keep live image")
		r.app.open("s2")
		r.until("s2 read", func() bool { return r.app.convs.byID["s2"].read.Peek() })
		r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s2", Title: "Beta"}})
		settle(r.tt)

		r.clickNamed("Restore draft")
		settle(r.tt)
		if got := r.tiles(); !slices.Equal(got, []string{"Image #1"}) {
			t.Fatalf("live rescued image stripped before restart: tiles=%q draft=%q", got, said(r.app.draft.Peek()))
		}
	})

	t.Run("unrelated rescue does not expose detached pending creation in live unsent banner", func(t *testing.T) {
		dir := t.TempDir()
		prefsPath := filepath.Join(dir, "window.json")
		sessions := []contract.SessionInfo{{ID: "s1", Title: "Alpha"}, {ID: "s2", Title: "Beta"}}

		r := newDraftRig(t, prefsPath, sessions)
		r.daemon.slow = make(chan error, 8)
		r.app.open("s1")
		r.until("s1 read", func() bool { return r.app.convs.byID["s1"].read.Peek() })
		r.tt.Type("deleted s1 draft")
		r.app.startNew()
		settle(r.tt)

		// Detach pending creation A with a follow-up.
		r.say("first-a", 0)
		r.tt.Type("pending creation follow-up")
		r.app.startNew()
		settle(r.tt)

		// Trigger an unrelated rescue for s1; pending creation A must stay out of a.unsent.
		r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s2", Title: "Beta"}})
		settle(r.tt)
		for _, m := range r.app.unsent.Peek() {
			if m.text == "pending creation follow-up" {
				t.Fatalf("pending creation follow-up leaked into live unsent banner: %+v", r.app.unsent.Peek())
			}
		}
		close(r.daemon.slow)
	})

	t.Run("dismissed rescue in build A does not reappear when build B saves an unrelated draft", func(t *testing.T) {
		dir := t.TempDir()
		prefsPath := filepath.Join(dir, "window.json")
		draftsPath := filepath.Join(dir, draftsFile)
		seed := newDraftStore(draftsPath, nil)
		seed.rescued = func() []unsent {
			return []unsent{{text: "shared rescue", why: deletedDraftWhy, persist: true, rescueID: "deleted:s9"}}
		}
		dSeed := newDraft()
		hSeed := newHanding(dSeed, nil, nil, nil)
		seed.flush(dSeed, &hSeed)

		// Both builds load the shared rescue.
		rA := newDraftRig(t, prefsPath, []contract.SessionInfo{{ID: "s2", Title: "Beta"}})
		rB := newDraftRig(t, prefsPath, []contract.SessionInfo{{ID: "s2", Title: "Beta"}})

		// Build A dismisses the rescue.
		rA.clickNamed("Dismiss")
		settle(rA.tt)

		// Build B saves an unrelated draft in s2 twice; dismissed rescue must stay deleted on disk.
		rB.app.open("s2")
		rB.until("s2 read", func() bool { return rB.app.convs.byID["s2"].read.Peek() })
		rB.tt.Type("unrelated edit in B")
		rB.app.FlushDrafts()
		rB.tt.Type(" second flush")
		rB.app.FlushDrafts()

		reloaded := newDraftStore(draftsPath, nil)
		if len(reloaded.initialRescued) != 0 {
			t.Fatalf("dismissed rescue reappeared on disk after unrelated saves in B: %+v", reloaded.initialRescued)
		}
	})
}

func TestDraftStoreCappedDismissalAndLivePeerPendingIsolation(t *testing.T) {
	t.Run("dismissing a size-capped rescue removes its stripped disk copy", func(t *testing.T) {
		dir := t.TempDir()
		prefsPath := filepath.Join(dir, "window.json")
		sessions := []contract.SessionInfo{{ID: "s1", Title: "Alpha"}, {ID: "s2", Title: "Beta"}}

		// Fill 2 MiB budget in other sessions so s1's rescued image is stripped on disk.
		seed := newDraftStore(filepath.Join(dir, draftsFile), func() time.Time { return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC) })
		dSeed := newDraft()
		hSeed := newHanding(dSeed, nil, nil, nil)
		big := make([]byte, maxPersistedImageBytes)
		for i := range 4 {
			id := fmt.Sprintf("cap-%d", i)
			img := contract.Attachment{Label: "Image #1", Data: big}
			files := map[string]handed{img.Label: {Attachment: img, key: id}}
			seed.bySession[id] = savedDraft{text: written("[Image #1] cap", files), files: files, updated: time.Date(2026, 12, 29, 12, i, 0, 0, time.UTC)}
		}
		seed.active = "other"
		seed.flush(dSeed, &hSeed)

		r := newDraftRig(t, prefsPath, sessions)
		r.app.open("s1")
		r.until("s1 read", func() bool { return r.app.convs.byID["s1"].read.Peek() })
		r.pasteImage(pngOf(t, 4, 4, teal))
		r.tt.Type("captioned image rescue")
		r.app.open("s2")
		r.until("s2 read", func() bool { return r.app.convs.byID["s2"].read.Peek() })
		r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s2", Title: "Beta"}})
		settle(r.tt)

		r.clickNamed("Dismiss")
		settle(r.tt)
		r.app.Close()

		reloaded := newDraftStore(filepath.Join(dir, draftsFile), nil)
		if len(reloaded.initialRescued) != 0 {
			t.Fatalf("capped rescue reappeared after dismissal: %+v", reloaded.initialRescued)
		}
	})

	t.Run("second build opening while first build has live pending creation does not expose it prematurely", func(t *testing.T) {
		dir := t.TempDir()
		prefsPath := filepath.Join(dir, "window.json")

		rA := newDraftRig(t, prefsPath, nil)
		rA.daemon.slow = make(chan error, 4)
		rA.say("first-a", 0)
		rA.tt.Type("live pending in A")
		rA.app.startNew()
		settle(rA.tt)

		// Build B opens while A is still alive and blocked on NewSession.
		rB := newDraftRig(t, prefsPath, nil)
		if rB.shows(deletedDraftWhy) || len(rB.app.unsent.Peek()) != 0 {
			t.Fatalf("build B prematurely exposed A's live pending follow-up: %+v", rB.app.unsent.Peek())
		}
		rB.app.Close()
		rA.app.Close()
		close(rA.daemon.slow)

		// After A closes (abandoning the blocked creation), a fresh launch recovers it.
		rC := newDraftRig(t, prefsPath, nil)
		if !rC.shows(deletedDraftWhy) {
			t.Fatalf("abandoned follow-up not recovered after A closed: %q", rC.tt.Texts())
		}
	})
}
