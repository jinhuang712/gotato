package window

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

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
