package window

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
)

func TestDraftStoreCappedRescueDismissal(t *testing.T) {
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
	r.app.drafts.now = func() time.Time { return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC) }
	r.app.open("s1")
	r.until("s1 read", func() bool { return r.app.convs.byID["s1"].read.Peek() })
	r.pasteImage(pngOf(t, 4, 4, teal))
	r.tt.Type("captioned image rescue")
	r.app.open("s2")
	r.until("s2 read", func() bool { return r.app.convs.byID["s2"].read.Peek() })
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s2", Title: "Beta"}})
	settle(r.tt)

	// Verify the aggregate disk cap stripped the image on disk (one entry, no duplicate)
	// while the live in-memory rescue kept its image intact.
	beforeDismiss, ok, err := readDraftsFile(filepath.Join(dir, draftsFile))
	if err != nil || !ok || len(beforeDismiss.Rescued) != 1 || len(beforeDismiss.Rescued[0].Files) != 0 {
		t.Fatalf("expected one stripped text-only rescue on disk before dismissal, got %+v (err=%v)", beforeDismiss.Rescued, err)
	}
	live := r.app.unsent.Peek()
	if len(live) != 1 || len(live[0].files) != 1 {
		t.Fatalf("expected live in-memory rescue to keep its image, got %+v", live)
	}

	r.clickNamed("Dismiss")
	settle(r.tt)
	r.app.Close()

	reloaded := newDraftStore(filepath.Join(dir, draftsFile), nil)
	if len(reloaded.initialRescued) != 0 {
		t.Fatalf("capped rescue reappeared after dismissal: %+v", reloaded.initialRescued)
	}
}

func TestDraftStoreConflictAndCrashedPIDDismissal(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, draftsFile)
	t0 := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)

	// Seed two equal-timestamp conflicting copies under the same deleted ID plus one crashed dead-PID backup.
	copyA := persistedDraft{ID: "deleted:s1", Text: "copy A", UpdatedAt: t0}
	copyB := persistedDraft{ID: "deleted:s1", Text: "copy B", UpdatedAt: t0}
	crashed := persistedDraft{ID: "pending:999999-1", PendingPID: 999999, Text: "crashed backup", UpdatedAt: t0}
	if _, err := updateDraftsFile(path, draftDelta{rescuedAdded: []persistedDraft{copyA, copyB, crashed}}); err != nil {
		t.Fatal(err)
	}

	// Dismissing copyA twice (second stale dismissal) must NOT delete conflicting copyB.
	if _, err := updateDraftsFile(path, draftDelta{rescuedRemoved: []persistedDraft{copyA}}); err != nil {
		t.Fatal(err)
	}
	if _, err := updateDraftsFile(path, draftDelta{rescuedRemoved: []persistedDraft{copyA}}); err != nil {
		t.Fatal(err)
	}
	afterConflict, _, err := readDraftsFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(afterConflict.Rescued, func(pd persistedDraft) bool { return pd.Text == "copy B" }) {
		t.Fatalf("stale dismissal of copy A deleted unseen conflict copy B: %+v", afterConflict.Rescued)
	}

	// Two builds hydrate the crashed dead-PID backup; A dismisses it, B saves an unrelated draft -> stays dismissed.
	storeA := newDraftStore(path, nil)
	storeB := newDraftStore(path, nil)
	dA, dB := newDraft(), newDraft()
	hA, hB := newHanding(dA, nil, nil, nil), newHanding(dB, nil, nil, nil)
	var resA []unsent
	resB := slices.Clone(storeB.initialRescued)
	storeA.rescued = func() []unsent { return resA }
	storeB.rescued = func() []unsent { return resB }
	storeA.flush(dA, &hA) // A dismisses all rescued entries including crashed backup

	storeB.active = "s-other"
	dB.words.Set("unrelated in B")
	storeB.flush(dB, &hB)
	dB.words.Set("unrelated in B v2")
	storeB.flush(dB, &hB)

	reloaded := newDraftStore(path, nil)
	if len(reloaded.initialRescued) != 0 {
		t.Fatalf("crashed-PID rescue resurrected after dismissal: %+v", reloaded.initialRescued)
	}
}

func TestDraftStoreLivePeerPendingIsolation(t *testing.T) {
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
}

func TestDraftStoreRevisionAwareSameKeyMerge(t *testing.T) {
	t.Run("active conversation external delete rescues newer peer draft", func(t *testing.T) {
		dir := t.TempDir()
		prefsPath := filepath.Join(dir, "window.json")
		draftsPath := filepath.Join(dir, draftsFile)
		t0 := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
		t1 := t0.Add(time.Minute)
		sessions := []contract.SessionInfo{{ID: "s1", Title: "Alpha"}}

		rB := newDraftRig(t, prefsPath, sessions)
		rB.app.drafts.now = func() time.Time { return t0 }
		rB.app.open("s1")
		rB.until("s1 read", func() bool { return rB.app.convs.byID["s1"].read.Peek() })
		rB.tt.Type("older in B")
		rB.app.FlushDrafts()

		// Build A saves a newer revision for s1 and quits.
		storeA := newDraftStore(draftsPath, func() time.Time { return t1 })
		dA := newDraft()
		hA := newHanding(dA, nil, nil, nil)
		storeA.active = "s1"
		dA.words.Set("newer in A")
		storeA.flush(dA, &hA)

		// s1 is deleted externally while active in B: B keeps its composer and rescues A's newer revision.
		rB.app.deletedElsewhere("s1")
		settle(rB.tt)
		if got := rB.app.draft.Peek(); got != "older in B" {
			t.Fatalf("expected local active draft in composer, got %q", got)
		}
		unsentList := rB.app.unsent.Peek()
		if !slices.ContainsFunc(unsentList, func(m unsent) bool { return m.text == "newer in A" }) {
			t.Fatalf("expected newer peer draft to be rescued, got %+v", unsentList)
		}
		rB.app.Close()
		reloaded := newDraftStore(draftsPath, nil)
		if !slices.ContainsFunc(reloaded.initialRescued, func(m unsent) bool { return m.text == "newer in A" }) {
			t.Fatalf("newer peer draft lost on disk after active delete: %+v", reloaded.initialRescued)
		}
	})

	t.Run("sending older draft preserves newer peer draft and concurrent empty-key writes preserve displaced copy", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, draftsFile)
		t0 := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
		t1 := t0.Add(time.Minute)
		t2 := t1.Add(time.Minute)

		storeB := newDraftStore(path, func() time.Time { return t0 })
		dB := newDraft()
		hB := newHanding(dB, nil, nil, nil)
		storeB.active = "s1"
		dB.words.Set("older s1")
		storeB.flush(dB, &hB)

		// Peer A updates s1 to newer revision and quits; B then clears/sends s1.
		storeA := newDraftStore(path, func() time.Time { return t1 })
		dA := newDraft()
		hA := newHanding(dA, nil, nil, nil)
		storeA.active = "s1"
		dA.words.Set("newer s1")
		storeA.flush(dA, &hA)

		storeB.drop("s1", dB, &hB)
		afterSend := newDraftStore(path, nil)
		if got := afterSend.bySession["s1"].text; got != "newer s1" {
			t.Fatalf("older clear erased newer peer s1 draft: got %q", got)
		}

		// Two builds open concurrently on "" (new conversation): B saves first, A types over it and sends.
		sB := newDraftStore(path, func() time.Time { return t1 })
		sA := newDraftStore(path, func() time.Time { return t2 })
		dNewB, dNewA := newDraft(), newDraft()
		hNewB, hNewA := newHanding(dNewB, nil, nil, nil), newHanding(dNewA, nil, nil, nil)
		dNewB.words.Set("new conv from B")
		sB.flush(dNewB, &hNewB)

		dNewA.words.Set("new conv from A")
		sA.flush(dNewA, &hNewA)
		sA.drop("", dNewA, &hNewA)

		reloaded := newDraftStore(path, nil)
		if !slices.ContainsFunc(reloaded.initialRescued, func(m unsent) bool { return m.text == "new conv from B" }) {
			t.Fatalf("displaced peer empty-key draft was lost: %+v", reloaded.initialRescued)
		}
	})
}

func TestDraftStorePendingLifecycleAndExternalDeleteIsolation(t *testing.T) {
	t.Run("live pending follow-up is hidden before startNew and recovered on close", func(t *testing.T) {
		dir := t.TempDir()
		prefsPath := filepath.Join(dir, "window.json")

		rA := newDraftRig(t, prefsPath, nil)
		rA.daemon.slow = make(chan error, 4)
		rA.say("first-live", 0)
		rA.tt.Type("un-detached follow-up")
		rA.app.FlushDrafts() // flushed WITHOUT calling startNew()

		rB := newDraftRig(t, prefsPath, nil)
		if got := rB.app.draft.Peek(); got != "" {
			t.Fatalf("build B exposed A's un-detached live pending follow-up in composer: %q", got)
		}
		if len(rB.app.unsent.Peek()) != 0 {
			t.Fatalf("build B exposed A's un-detached live pending follow-up in unsent: %+v", rB.app.unsent.Peek())
		}
		rB.app.Close()
		rA.app.Close()
		close(rA.daemon.slow)

		rC := newDraftRig(t, prefsPath, nil)
		if !slices.ContainsFunc(rC.app.unsent.Peek(), func(m unsent) bool { return m.text == "un-detached follow-up" }) {
			t.Fatalf("abandoned un-detached follow-up not recovered after A closed: %+v", rC.app.unsent.Peek())
		}
	})

	t.Run("external deletion of another conversation does not attach its draft to pending creation", func(t *testing.T) {
		dir := t.TempDir()
		prefsPath := filepath.Join(dir, "window.json")
		sessions := []contract.SessionInfo{{ID: "s2", Title: "Beta"}}

		r := newDraftRig(t, prefsPath, sessions)
		r.daemon.slow = make(chan error, 4)
		r.say("first-delayed", 0)
		r.tt.Type("pending follow-up")
		r.app.open("s2")
		r.until("s2 read", func() bool { return r.app.convs.byID["s2"].read.Peek() })
		r.tt.Type("s2 unrelated draft")

		r.app.deletedElsewhere("s2")
		settle(r.tt)
		if got := r.app.draft.Peek(); got != "s2 unrelated draft" {
			t.Fatalf("expected s2 draft preserved in composer, got %q", got)
		}

		// Finish NewSession: the new conversation must receive ONLY its own follow-up, never s2's draft.
		r.daemon.slow <- nil
		r.until("new session created", func() bool { return r.app.convs.byID["s1"] != nil })
		if got := r.app.draft.Peek(); got != "s2 unrelated draft" {
			t.Fatalf("composer changed after pending creation finished: %q", got)
		}
		r.app.open("s1")
		r.until("s1 read", func() bool { return r.app.convs.byID["s1"].read.Peek() })
		if got := r.app.draft.Peek(); got != "pending follow-up" {
			t.Fatalf("expected new session s1 to hold only its own follow-up, got %q", got)
		}
		r.app.Close()
	})

	t.Run("failed first message after plain switch persists across restart", func(t *testing.T) {
		dir := t.TempDir()
		prefsPath := filepath.Join(dir, "window.json")
		sessions := []contract.SessionInfo{{ID: "s2", Title: "Beta"}}

		r := newDraftRig(t, prefsPath, sessions)
		r.daemon.slow = make(chan error, 4)
		r.say("first-switched-fail", 0)
		r.app.open("s2")
		r.until("s2 read", func() bool { return r.app.convs.byID["s2"].read.Peek() })
		r.daemon.slow <- fmt.Errorf("create failed")
		r.until("failed prompt queued", func() bool { return len(r.app.unsent.Peek()) == 1 })
		r.app.Close()

		r2 := newDraftRig(t, prefsPath, sessions)
		if !slices.ContainsFunc(r2.app.unsent.Peek(), func(m unsent) bool { return m.text == "first-switched-fail" }) {
			t.Fatalf("failed first message after plain switch lost across restart: %+v", r2.app.unsent.Peek())
		}
	})
}

func TestDraftStoreMultiConflictAndPeerBackgroundDelete(t *testing.T) {
	t.Run("three successive empty-key conflicts keep all three drafts and sending displaced draft clears its conflict copy", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), draftsFile)
		t0 := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)

		sA := newDraftStore(path, func() time.Time { return t0 })
		sB := newDraftStore(path, func() time.Time { return t0.Add(time.Second) })
		sC := newDraftStore(path, func() time.Time { return t0.Add(2 * time.Second) })
		dA, dB, dC := newDraft(), newDraft(), newDraft()
		hA, hB, hC := newHanding(dA, nil, nil, nil), newHanding(dB, nil, nil, nil), newHanding(dC, nil, nil, nil)

		dA.words.Set("draft A")
		sA.flush(dA, &hA)
		dB.words.Set("draft B")
		sB.flush(dB, &hB)
		dC.words.Set("draft C")
		sC.flush(dC, &hC)

		reloaded := newDraftStore(path, nil)
		if got := reloaded.bySession[""].text; got != "draft C" {
			t.Fatalf("expected newest draft C in active slot, got %q", got)
		}
		hasA := slices.ContainsFunc(reloaded.initialRescued, func(m unsent) bool { return m.text == "draft A" })
		hasB := slices.ContainsFunc(reloaded.initialRescued, func(m unsent) bool { return m.text == "draft B" })
		if !hasA || !hasB {
			t.Fatalf("expected both displaced drafts A and B to survive, got %+v", reloaded.initialRescued)
		}

		// When build A later sends/clears draft A, its displaced conflict copy is cleaned up while B and C remain.
		sA.drop("", dA, &hA)
		afterSend := newDraftStore(path, nil)
		if got := afterSend.bySession[""].text; got != "draft C" {
			t.Fatalf("sending displaced draft A clobbered newer draft C: %q", got)
		}
		if slices.ContainsFunc(afterSend.initialRescued, func(m unsent) bool { return m.text == "draft A" }) {
			t.Fatalf("sent displaced draft A remained in Rescued: %+v", afterSend.initialRescued)
		}
		if !slices.ContainsFunc(afterSend.initialRescued, func(m unsent) bool { return m.text == "draft B" }) {
			t.Fatalf("clearing A dropped unrelated displaced draft B: %+v", afterSend.initialRescued)
		}
	})

	t.Run("background session deletion rescues a peer-only draft written after this window started", func(t *testing.T) {
		dir := t.TempDir()
		prefsPath := filepath.Join(dir, "window.json")
		draftsPath := filepath.Join(dir, draftsFile)
		sessions := []contract.SessionInfo{{ID: "s1", Title: "Alpha"}, {ID: "s2", Title: "Beta"}}

		rB := newDraftRig(t, prefsPath, sessions)
		rB.app.open("s1")
		rB.until("s1 read", func() bool { return rB.app.convs.byID["s1"].read.Peek() })

		// Build A saves a draft for s2 after B started (so B has no local s2 draft).
		storeA := newDraftStore(draftsPath, nil)
		dA := newDraft()
		hA := newHanding(dA, nil, nil, nil)
		storeA.active = "s2"
		dA.words.Set("peer-only s2 draft")
		storeA.flush(dA, &hA)

		// s2 vanishes from B's session list: B must rescue A's peer-only draft from disk.
		rB.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "Alpha"}})
		settle(rB.tt)
		if !slices.ContainsFunc(rB.app.unsent.Peek(), func(m unsent) bool { return m.text == "peer-only s2 draft" }) {
			t.Fatalf("expected peer-only s2 draft to surface in B's unsent queue, got %+v", rB.app.unsent.Peek())
		}
		rB.app.Close()

		reloaded := newDraftStore(draftsPath, nil)
		if !slices.ContainsFunc(reloaded.initialRescued, func(m unsent) bool { return m.text == "peer-only s2 draft" }) {
			t.Fatalf("peer-only s2 draft not rescued on disk: %+v", reloaded.initialRescued)
		}
		if _, stranded := reloaded.bySession["s2"]; stranded {
			t.Fatalf("deleted s2 draft remained stranded in Drafts")
		}
	})
}

func TestDraftStoreRefusedPromptForkAndCrossSessionRestore(t *testing.T) {
	t.Run("refused first prompt after NewSession succeeds and switch preserves session across restart", func(t *testing.T) {
		dir := t.TempDir()
		prefsPath := filepath.Join(dir, "window.json")
		sessions := []contract.SessionInfo{{ID: "s2", Title: "Beta"}}

		r := newDraftRig(t, prefsPath, sessions)
		r.daemon.slow = make(chan error, 4)
		r.say("first-prompt-refused", 0)
		r.app.open("s2")
		r.until("s2 read", func() bool { return r.app.convs.byID["s2"].read.Peek() })

		// NewSession succeeds (creating s1), then Prompt is definitively refused while viewing s2.
		r.daemon.slow <- nil
		r.daemon.slow <- errRefused
		r.until("refused prompt queued", func() bool {
			return slices.ContainsFunc(r.app.unsent.Peek(), func(m unsent) bool { return m.text == "first-prompt-refused" && m.session == "s1" })
		})
		r.app.Close()

		// After restart with s1 present, the refused prompt stays scoped to s1 and restores into s1.
		restartedSessions := []contract.SessionInfo{{ID: "s1", Title: "New"}, {ID: "s2", Title: "Beta"}}
		r2 := newDraftRig(t, prefsPath, restartedSessions)
		if !slices.ContainsFunc(r2.app.unsent.Peek(), func(m unsent) bool { return m.text == "first-prompt-refused" && m.session == "s1" }) {
			t.Fatalf("refused first prompt lost its session across restart: %+v", r2.app.unsent.Peek())
		}
		if r2.shows("Restore draft") {
			t.Fatalf("s1 refused prompt leaked onto unrelated new conversation banner")
		}
		r2.app.open("s1")
		r2.until("s1 read", func() bool { return r2.app.convs.byID["s1"].read.Peek() })
		r2.clickNamed("Restore draft")
		settle(r2.tt)
		if got := r2.app.convs.selected.Peek(); got != "s1" {
			t.Fatalf("expected restore to stay in s1, got %q", got)
		}
		if got := r2.app.draft.Peek(); got != "first-prompt-refused" {
			t.Fatalf("expected refused prompt restored into s1 composer, got %q", got)
		}
		r2.app.Close()
	})

	t.Run("forking an idle sidebar conversation while NewSession is blocked does not steal pending follow-up", func(t *testing.T) {
		dir := t.TempDir()
		prefsPath := filepath.Join(dir, "window.json")
		sessions := []contract.SessionInfo{{ID: "s2", Title: "Beta"}}

		r := newDraftRig(t, prefsPath, sessions)
		r.daemon.slow = make(chan error, 4)
		r.say("first-before-fork", 0)
		r.tt.Type("pending follow-up for new conv")

		// Fork idle sidebar conversation s2 while still on "" with NewSession blocked.
		r.app.forkWhole("s2")
		r.until("fork opened", func() bool { return r.app.convs.selected.Peek() != "" })
		if got := r.app.draft.Peek(); got != "" {
			t.Fatalf("fork stole pending creation follow-up into composer: %q", got)
		}

		// Finish NewSession: the new session receives its own follow-up intact.
		r.daemon.slow <- nil
		r.until("new session created", func() bool { return r.app.convs.byID["s1"] != nil })
		r.app.open("s1")
		r.until("s1 read", func() bool { return r.app.convs.byID["s1"].read.Peek() })
		if got := r.app.draft.Peek(); got != "pending follow-up for new conv" {
			t.Fatalf("expected pending follow-up delivered to s1, got %q", got)
		}
		r.app.Close()
	})

	t.Run("restoring a rescued draft from another conversation switches before dropping rescue on disk", func(t *testing.T) {
		dir := t.TempDir()
		prefsPath := filepath.Join(dir, "window.json")
		draftsPath := filepath.Join(dir, draftsFile)
		sessions := []contract.SessionInfo{{ID: "s1", Title: "Alpha"}, {ID: "s2", Title: "Beta"}}

		r := newDraftRig(t, prefsPath, sessions)
		r.app.open("s1")
		r.until("s1 read", func() bool { return r.app.convs.byID["s1"].read.Peek() })
		r.tt.Type("rescued text")
		r.app.open("s2")
		r.until("s2 read", func() bool { return r.app.convs.byID["s2"].read.Peek() })
		r.tt.Type("s2 stays saved")
		r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s2", Title: "Beta"}})
		settle(r.tt)

		// Click Restore draft while on s2: restores to "" and commits both s2 and "" on disk cleanly.
		r.clickNamed("Restore draft")
		settle(r.tt)
		if got := r.app.draft.Peek(); got != "rescued text" {
			t.Fatalf("expected rescued text in composer, got %q", got)
		}
		saved, ok, err := readDraftsFile(draftsPath)
		if err != nil || !ok || saved.Drafts[""].Text != "rescued text" || saved.Drafts["s2"].Text != "s2 stays saved" || len(saved.Rescued) != 0 {
			t.Fatalf("unexpected drafts.json after cross-session restore: %+v (ok=%v err=%v)", saved, ok, err)
		}
		r.app.Close()
	})
}

func TestDraftStoreDelayedDeletionAndPaginationGuard(t *testing.T) {
	t.Run("delayed deletion in second build does not resurrect rescue dismissed by first build", func(t *testing.T) {
		dir := t.TempDir()
		prefsPath := filepath.Join(dir, "window.json")
		draftsPath := filepath.Join(dir, draftsFile)
		sessions := []contract.SessionInfo{{ID: "s1", Title: "Alpha"}, {ID: "s2", Title: "Beta"}}

		seed := newDraftStore(draftsPath, nil)
		dSeed := newDraft()
		hSeed := newHanding(dSeed, nil, nil, nil)
		seed.active = "s1"
		dSeed.words.Set("shared draft")
		seed.flush(dSeed, &hSeed)

		rA := newDraftRig(t, prefsPath, sessions)
		rB := newDraftRig(t, prefsPath, sessions)
		rA.app.open("s2")
		rA.until("A s2 read", func() bool { return rA.app.convs.byID["s2"].read.Peek() })
		rB.app.open("s2")
		rB.until("B s2 read", func() bool { return rB.app.convs.byID["s2"].read.Peek() })

		// Build A receives the external deletion first and dismisses the rescue.
		rA.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s2", Title: "Beta"}})
		settle(rA.tt)
		rA.clickNamed("Dismiss")
		settle(rA.tt)

		// Build B receives the same deletion later with its unchanged local copy: no resurrection.
		rB.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s2", Title: "Beta"}})
		settle(rB.tt)
		if len(rB.app.unsent.Peek()) != 0 {
			t.Fatalf("delayed deletion resurrected dismissed rescue in B's unsent: %+v", rB.app.unsent.Peek())
		}
		rA.app.Close()
		rB.app.Close()

		reloaded := newDraftStore(draftsPath, nil)
		if len(reloaded.initialRescued) != 0 {
			t.Fatalf("delayed deletion resurrected dismissed rescue on disk: %+v", reloaded.initialRescued)
		}
	})

	t.Run("paginated session list at 5000 cap does not falsely rescue aged-out session draft", func(t *testing.T) {
		dir := t.TempDir()
		prefsPath := filepath.Join(dir, "window.json")
		initial := make([]contract.SessionInfo, sessionListCap)
		for i := range initial {
			initial[i] = contract.SessionInfo{ID: fmt.Sprintf("s-%d", i), Title: fmt.Sprintf("S%d", i)}
		}

		r := newDraftRig(t, prefsPath, initial[:2])
		r.app.open("s-1")
		r.until("s-1 read", func() bool { return r.app.convs.byID["s-1"].read.Peek() })
		r.tt.Type("aged-out draft")
		r.app.open("s-0")
		r.until("s-0 read", func() bool { return r.app.convs.byID["s-0"].read.Peek() })

		// Feed a full 5000-item list containing s-1, then push s-1 past the 5000 cap with a newer list.
		r.app.convs.sessions.hear(initial)
		settle(r.tt)
		shifted := make([]contract.SessionInfo, sessionListCap)
		shifted[0] = contract.SessionInfo{ID: "s-newest", Title: "Newest"}
		shifted[1] = initial[0]
		for i := 2; i < sessionListCap; i++ {
			shifted[i] = contract.SessionInfo{ID: fmt.Sprintf("s-%d", i), Title: fmt.Sprintf("S%d", i)}
		}
		r.app.convs.sessions.hear(shifted)
		settle(r.tt)

		if len(r.app.unsent.Peek()) != 0 {
			t.Fatalf("paginated 5000-item list falsely rescued aged-out session draft: %+v", r.app.unsent.Peek())
		}
		if got := r.app.drafts.bySession["s-1"].text; got != "aged-out draft" {
			t.Fatalf("aged-out session draft was removed from bySession: got %q", got)
		}
		r.app.Close()
	})
}

func TestDraftStoreEvictionAndBackgroundUnsentRescue(t *testing.T) {
	t.Run("LRU-evicted and image-only budget-evicted drafts are still rescued on external deletion", func(t *testing.T) {
		dir := t.TempDir()
		prefsPath := filepath.Join(dir, "window.json")
		draftsPath := filepath.Join(dir, draftsFile)
		baseTime := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)

		// 1. Seed 101 drafts via one window so s-0 is evicted from drafts.json by the 100-draft cap.
		sessions := make([]contract.SessionInfo, maxSavedDrafts+2)
		for i := range sessions {
			sessions[i] = contract.SessionInfo{ID: fmt.Sprintf("s-%d", i), Title: fmt.Sprintf("S%d", i)}
		}
		r := newDraftRig(t, prefsPath, sessions)
		tick := 0
		r.app.drafts.now = func() time.Time {
			tick++
			return baseTime.Add(time.Duration(tick) * time.Second)
		}
		for i := range maxSavedDrafts + 1 {
			id := fmt.Sprintf("s-%d", i)
			r.app.drafts.bySession[id] = savedDraft{text: "draft-" + id, updated: baseTime.Add(time.Duration(i) * time.Second)}
		}
		r.app.open("s-101")
		r.until("s-101 read", func() bool { return r.app.convs.byID["s-101"].read.Peek() })
		r.app.FlushDrafts()

		diskBefore, ok, err := readDraftsFile(draftsPath)
		if err != nil || !ok {
			t.Fatalf("expected drafts.json written: ok=%v err=%v", ok, err)
		}
		if _, exists := diskBefore.Drafts["s-0"]; exists {
			t.Fatalf("expected oldest draft s-0 to be LRU-evicted from disk")
		}

		// Externally delete s-0: its in-memory draft must be rescued, never mistaken for a dismissal.
		r.app.convs.sessions.hear(sessions[1:])
		settle(r.tt)
		if !slices.ContainsFunc(r.app.unsent.Peek(), func(m unsent) bool { return m.text == "draft-s-0" }) {
			t.Fatalf("LRU-evicted draft s-0 was dropped instead of rescued: %+v", r.app.unsent.Peek())
		}
		r.app.Close()

		// 2. Image-only draft omitted by 2 MiB budget is still rescued with its image intact on external deletion.
		dir2 := t.TempDir()
		prefs2 := filepath.Join(dir2, "window.json")
		drafts2 := filepath.Join(dir2, draftsFile)
		seed := newDraftStore(drafts2, func() time.Time { return baseTime })
		dSeed := newDraft()
		hSeed := newHanding(dSeed, nil, nil, nil)
		big := make([]byte, maxPersistedImageBytes)
		for i := range 4 {
			id := fmt.Sprintf("cap-%d", i)
			img := contract.Attachment{Label: "Image #1", Data: big}
			files := map[string]handed{img.Label: {Attachment: img, key: id}}
			seed.bySession[id] = savedDraft{text: written("[Image #1] cap", files), files: files, updated: baseTime.Add(time.Duration(i+1) * time.Minute)}
		}
		seed.active = "other"
		seed.flush(dSeed, &hSeed)

		rImg := newDraftRig(t, prefs2, []contract.SessionInfo{{ID: "s1", Title: "Alpha"}, {ID: "s2", Title: "Beta"}})
		rImg.app.drafts.now = func() time.Time { return baseTime }
		rImg.app.open("s1")
		rImg.until("s1 read", func() bool { return rImg.app.convs.byID["s1"].read.Peek() })
		rImg.pasteImage(pngOf(t, 4, 4, teal))
		rImg.app.open("s2")
		rImg.until("s2 read", func() bool { return rImg.app.convs.byID["s2"].read.Peek() })

		diskImg, _, err := readDraftsFile(drafts2)
		if err != nil {
			t.Fatal(err)
		}
		if _, exists := diskImg.Drafts["s1"]; exists {
			t.Fatalf("expected image-only s1 draft over 2 MiB budget to be omitted from disk")
		}
		rImg.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s2", Title: "Beta"}})
		settle(rImg.tt)
		live := rImg.app.unsent.Peek()
		if len(live) != 1 || len(live[0].files) != 1 {
			t.Fatalf("image-only budget-evicted draft was dropped instead of rescued: %+v", live)
		}
		rImg.app.Close()
	})

	t.Run("background deletion of idle session surfaces persisted refused prompt immediately", func(t *testing.T) {
		dir := t.TempDir()
		prefsPath := filepath.Join(dir, "window.json")
		sessions := []contract.SessionInfo{{ID: "s1", Title: "Alpha"}, {ID: "s2", Title: "Beta"}}

		r := newDraftRig(t, prefsPath, sessions)
		r.app.open("s1")
		r.until("s1 read", func() bool { return r.app.convs.byID["s1"].read.Peek() })
		r.app.open("s2")
		r.until("s2 read", func() bool { return r.app.convs.byID["s2"].read.Peek() })
		r.app.sent("s1", contract.Prompt{RequestID: "req-1", Text: "refused in s1"}, errRefused)
		r.app.Close()

		// Restart with s1 and s2 present, never open s1, then delete s1 in background refresh.
		r2 := newDraftRig(t, prefsPath, sessions)
		if r2.shows("Restore draft") {
			t.Fatalf("expected s1 refused prompt to stay scoped to s1 before deletion")
		}
		r2.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s2", Title: "Beta"}})
		settle(r2.tt)
		if !r2.shows("Restore draft") {
			t.Fatalf("expected Restore draft banner immediately after idle s1 was deleted externally")
		}
		if !slices.ContainsFunc(r2.app.unsent.Peek(), func(m unsent) bool { return m.text == "refused in s1" && m.session == "" }) {
			t.Fatalf("expected refused prompt session to detach to empty on deletion: %+v", r2.app.unsent.Peek())
		}
		r2.app.Close()
	})
}

func TestDraftStoreRevisionMergeAndOfflineDelete(t *testing.T) {
	t.Run("older disk rescue never overwrites newer evicted live draft", func(t *testing.T) {
		dir := t.TempDir()
		prefsPath := filepath.Join(dir, "window.json")
		draftsPath := filepath.Join(dir, draftsFile)
		t0 := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
		t1 := t0.Add(time.Minute)
		sessions := []contract.SessionInfo{{ID: "s1", Title: "Alpha"}, {ID: "s2", Title: "Beta"}}

		// Build B saves newer draft s1 (t1), then 100 newer drafts evict s1 from drafts.json while B stays open.
		rB := newDraftRig(t, prefsPath, sessions)
		rB.app.drafts.now = func() time.Time { return t1 }
		rB.app.open("s1")
		rB.until("s1 read", func() bool { return rB.app.convs.byID["s1"].read.Peek() })
		rB.tt.Type("newer live draft in B")
		rB.app.open("s2")
		rB.until("s2 read", func() bool { return rB.app.convs.byID["s2"].read.Peek() })

		// Peer A evicts s1 from disk Drafts and writes an older rescue copy (t0) first.
		if _, err := updateDraftsFile(draftsPath, draftDelta{
			deleted: map[string]persistedDraft{"s1": {Text: "newer live draft in B", UpdatedAt: t1}},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := updateDraftsFile(draftsPath, draftDelta{
			rescuedAdded: []persistedDraft{{ID: "deleted:s1", Text: "older rescue from A", UpdatedAt: t0}},
		}); err != nil {
			t.Fatal(err)
		}
		beforeB, ok, err := readDraftsFile(draftsPath)
		if err != nil || !ok || len(beforeB.Rescued) != 1 || beforeB.Rescued[0].Text != "older rescue from A" {
			t.Fatalf("expected older disk rescue seeded before B deletion, got %+v (ok=%v err=%v)", beforeB.Rescued, ok, err)
		}

		// Build B hears s1 deleted: its newer t1 draft must upgrade disk, never be downgraded to A's t0 copy.
		rB.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s2", Title: "Beta"}})
		settle(rB.tt)
		if !slices.ContainsFunc(rB.app.unsent.Peek(), func(m unsent) bool { return m.text == "newer live draft in B" }) {
			t.Fatalf("older disk rescue overwrote newer live draft in B: %+v", rB.app.unsent.Peek())
		}
		rB.app.Close()
		reloaded := newDraftStore(draftsPath, nil)
		if !slices.ContainsFunc(reloaded.initialRescued, func(m unsent) bool { return m.text == "newer live draft in B" }) {
			t.Fatalf("older disk rescue survived over newer B draft on disk: %+v", reloaded.initialRescued)
		}
	})

	t.Run("offline deletion surfaces persisted refused prompt on full list while convs.add does not detach it", func(t *testing.T) {
		dir := t.TempDir()
		prefsPath := filepath.Join(dir, "window.json")
		sessions := []contract.SessionInfo{{ID: "s1", Title: "Alpha"}, {ID: "s2", Title: "Beta"}}

		r := newDraftRig(t, prefsPath, sessions)
		r.app.open("s1")
		r.until("s1 read", func() bool { return r.app.convs.byID["s1"].read.Peek() })
		r.app.open("s2")
		r.until("s2 read", func() bool { return r.app.convs.byID["s2"].read.Peek() })
		r.app.sent("s1", contract.Prompt{RequestID: "req-offline", Text: "refused before offline delete"}, errRefused)
		r.app.Close()

		// Restart before Backend.Sessions runs: optimistic convs.add must NOT detach s1's refused prompt.
		posts := make(chan func(), 64)
		d2 := &fakeDaemon{keySet: true, events: make(chan core.Event, 64), cut: make(chan error), listed: []contract.SessionInfo{{ID: "s2", Title: "Beta"}}}
		a2 := New(Config{Backend: d2, Post: func(fn func()) { posts <- fn }, Home: "/Users/sam", PrefsPath: prefsPath})
		dealInOrder(a2)
		t.Cleanup(a2.Close)
		r2 := &rig{t: t, app: a2, daemon: d2, posts: posts}
		r2.tt = ui.NewTesterWith(a2.View, rigWidth, rigHeight, ui.TesterOptions{Dark: true})
		a2.convs.add(contract.SessionInfo{ID: "s-new", Title: "New"})
		settle(r2.tt)
		if !slices.ContainsFunc(a2.unsent.Peek(), func(m unsent) bool { return m.text == "refused before offline delete" && m.session == "s1" }) {
			t.Fatalf("optimistic convs.add prematurely detached s1 refused prompt: %+v", a2.unsent.Peek())
		}

		// Once Start() fetches the full Backend.Sessions listing lacking s1, the refused prompt detaches and shows Restore draft.
		a2.Start()
		r2.until("offline-deleted refused prompt surfaced", func() bool {
			return r2.shows("Restore draft") && slices.ContainsFunc(a2.unsent.Peek(), func(m unsent) bool { return m.text == "refused before offline delete" && m.session == "" })
		})
		a2.Close()
	})
}

func TestDraftStorePendingDismissalAcrossBuilds(t *testing.T) {
	t.Run("delayed deletion does not resurrect a refused pending prompt dismissed by another build", func(t *testing.T) {
		dir := t.TempDir()
		prefsPath := filepath.Join(dir, "window.json")
		draftsPath := filepath.Join(dir, draftsFile)
		sessions := []contract.SessionInfo{{ID: "s1", Title: "Alpha"}, {ID: "s2", Title: "Beta"}}

		rSeed := newDraftRig(t, prefsPath, sessions)
		rSeed.app.open("s1")
		rSeed.until("s1 read", func() bool { return rSeed.app.convs.byID["s1"].read.Peek() })
		rSeed.app.open("s2")
		rSeed.until("s2 read", func() bool { return rSeed.app.convs.byID["s2"].read.Peek() })
		rSeed.app.sent("s1", contract.Prompt{RequestID: "req-dup", Text: "refused shared"}, errRefused)
		rSeed.app.Close()

		// Both builds load the persisted refused prompt scoped to s1.
		rA := newDraftRig(t, prefsPath, sessions)
		rB := newDraftRig(t, prefsPath, sessions)
		rA.app.open("s1")
		rA.until("A s1 read", func() bool { return rA.app.convs.byID["s1"].read.Peek() })
		rA.clickNamed("Dismiss")
		settle(rA.tt)

		// Build B hears s1 deleted later: detaching s1 -> "" must NOT resurrect the dismissed pending prompt.
		rB.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s2", Title: "Beta"}})
		settle(rB.tt)
		if len(rB.app.unsent.Peek()) != 0 {
			t.Fatalf("delayed deletion resurrected dismissed pending prompt in B: %+v", rB.app.unsent.Peek())
		}
		rA.app.Close()
		rB.app.Close()

		reloaded := newDraftStore(draftsPath, nil)
		if len(reloaded.initialRescued) != 0 {
			t.Fatalf("delayed deletion resurrected dismissed pending prompt on disk: %+v", reloaded.initialRescued)
		}

		// Reverse ordering: B detaches s1 -> "" first, then A dismisses its original s1 copy.
		rSeed2 := newDraftRig(t, prefsPath, sessions)
		rSeed2.app.open("s1")
		rSeed2.until("seed2 s1 read", func() bool { return rSeed2.app.convs.byID["s1"].read.Peek() })
		rSeed2.app.open("s2")
		rSeed2.until("seed2 s2 read", func() bool { return rSeed2.app.convs.byID["s2"].read.Peek() })
		rSeed2.app.sent("s1", contract.Prompt{RequestID: "req-rev", Text: "refused reverse"}, errRefused)
		rSeed2.app.Close()

		rRevA := newDraftRig(t, prefsPath, sessions)
		rRevB := newDraftRig(t, prefsPath, sessions)
		rRevB.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s2", Title: "Beta"}})
		settle(rRevB.tt)
		rRevA.app.open("s1")
		rRevA.until("revA s1 read", func() bool { return rRevA.app.convs.byID["s1"].read.Peek() })
		rRevA.clickNamed("Dismiss")
		settle(rRevA.tt)
		rRevA.app.Close()
		rRevB.app.Close()

		reloadedRev := newDraftStore(draftsPath, nil)
		if len(reloadedRev.initialRescued) != 0 {
			t.Fatalf("reverse-order dismissal left detached pending prompt on disk: %+v", reloadedRev.initialRescued)
		}
	})
}
