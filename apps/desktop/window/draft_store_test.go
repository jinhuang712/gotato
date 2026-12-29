package window

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

func newDraftRig(t *testing.T, prefsPath string, listed []contract.SessionInfo) *rig {
	t.Helper()
	r := &rig{
		t:      t,
		daemon: &fakeDaemon{keySet: true, events: make(chan core.Event, 64), cut: make(chan error), listed: listed},
		posts:  make(chan func(), 256),
	}
	r.app = New(Config{
		Backend:   r.daemon,
		Post:      func(fn func()) { r.posts <- fn },
		Home:      "/Users/sam",
		PrefsPath: prefsPath,
	})
	dealInOrder(r.app)
	t.Cleanup(r.app.Close)
	r.tt = ui.NewTesterWith(r.app.View, rigWidth, rigHeight, ui.TesterOptions{Dark: true})
	r.app.Start()
	r.until("the catalog and the lists load", func() bool {
		return r.app.status.heard() && r.app.catalog.heard() && r.app.convs.sessions.Peek() != nil && r.app.tasks.Peek() != nil
	})
	return r
}

func TestDraftStoreIsolatesConversationsAndCaret(t *testing.T) {
	sessions := []contract.SessionInfo{{ID: "s1", Title: "Alpha"}, {ID: "s2", Title: "Beta"}}
	r := newDraftRig(t, "", sessions)
	dir := t.TempDir()
	notePath := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(notePath, []byte("notes"), 0o600); err != nil {
		t.Fatal(err)
	}

	r.tt.Type("draft for new")
	r.app.open("s1")
	r.until("s1 is read", func() bool { return r.app.convs.byID["s1"].read.Peek() })
	r.app.handing.handPaths([]string{notePath})
	r.pasteImage(pngOf(t, 4, 4, teal))
	r.tt.Type("inspect s1")

	r.app.open("s2")
	r.until("s2 is read", func() bool { return r.app.convs.byID["s2"].read.Peek() })
	if got := r.app.draft.Peek(); got != "" {
		t.Fatalf("s2 opened with leaked draft %q", got)
	}
	r.tt.Type("draft for s2")

	// Returning to s1 restores its text, attachments, and places caret at end.
	r.app.open("s1")
	settle(r.tt)
	if got, want := said(r.app.draft.Peek()), "[File #1] [Image #2]inspect s1"; got != want {
		t.Fatalf("s1 draft = %q, want %q", got, want)
	}
	if got := r.tiles(); !slices.Equal(got, []string{"File #1", "Image #2"}) {
		t.Fatalf("s1 tiles = %q, want [File #1 Image #2]", got)
	}
	r.tt.Type(" more")
	if got, want := said(r.app.draft.Peek()), "[File #1] [Image #2]inspect s1 more"; got != want {
		t.Fatalf("typing after return gave %q, want %q", got, want)
	}

	// Switching to new conversation restores its isolated draft.
	r.app.startNew()
	settle(r.tt)
	if got := r.app.draft.Peek(); got != "draft for new" {
		t.Fatalf("new conversation draft = %q, want %q", got, "draft for new")
	}

	// Forking an unrelated session from s2 leaves s2's draft untouched.
	r.app.open("s2")
	settle(r.tt)
	r.app.forkWhole("s1")
	r.until("the fork opens", func() bool { return r.app.convs.selected.Peek() == "s1-fork" })
	settle(r.tt)
	if got := r.app.draft.Peek(); got != "" {
		t.Fatalf("fork of unrelated session leaked draft %q", got)
	}
	r.app.open("s2")
	settle(r.tt)
	if got := r.app.draft.Peek(); got != "draft for s2" {
		t.Fatalf("s2 lost draft after unrelated fork: %q", got)
	}
}

func TestDraftStorePersistsAcrossRestartAndClearsOnSendOrDelete(t *testing.T) {
	dir := t.TempDir()
	prefsPath := filepath.Join(dir, "window.json")
	draftsPath := filepath.Join(dir, draftsFile)
	notePath := filepath.Join(dir, "spec.md")
	if err := os.WriteFile(notePath, []byte("# spec"), 0o600); err != nil {
		t.Fatal(err)
	}
	sessions := []contract.SessionInfo{{ID: "s1", Title: "Alpha"}, {ID: "s2", Title: "Beta"}}

	r1 := newDraftRig(t, prefsPath, sessions)
	r1.tt.Type("fresh start draft")
	r1.app.open("s1")
	r1.until("s1 is read", func() bool { return r1.app.convs.byID["s1"].read.Peek() })
	r1.app.handing.handPaths([]string{notePath})
	r1.pasteImage(pngOf(t, 4, 4, teal))
	r1.tt.Type("review this")

	r1.app.open("s2")
	r1.until("s2 is read", func() bool { return r1.app.convs.byID["s2"].read.Peek() })
	r1.tt.Type("debounced s2 draft")

	// Debounced timer writes drafts.json without waiting for Close.
	r1.tt.Advance(draftSaveDelay + 100*time.Millisecond)
	info, err := os.Stat(draftsPath)
	if err != nil {
		t.Fatalf("expected debounced drafts.json: %v", err)
	}
	if mode := info.Mode().Perm(); mode != draftsFileMode {
		t.Errorf("drafts.json mode = %o, want %o", mode, draftsFileMode)
	}
	r1.app.Close()

	// Fresh App restores "", s1 (with attachments), and s2.
	r2 := newDraftRig(t, prefsPath, sessions)
	if got := r2.app.draft.Peek(); got != "fresh start draft" {
		t.Fatalf("startup draft = %q, want %q", got, "fresh start draft")
	}
	r2.app.open("s1")
	r2.until("s1 is read", func() bool { return r2.app.convs.byID["s1"].read.Peek() })
	if got, want := said(r2.app.draft.Peek()), "[File #1] [Image #2]review this"; got != want {
		t.Fatalf("restored s1 draft = %q, want %q", got, want)
	}
	if got := r2.tiles(); !slices.Equal(got, []string{"File #1", "Image #2"}) {
		t.Fatalf("restored s1 tiles = %q, want [File #1 Image #2]", got)
	}

	// Sending s2 clears its persisted draft immediately.
	r2.app.open("s2")
	r2.until("s2 is read", func() bool { return r2.app.convs.byID["s2"].read.Peek() })
	if got := r2.app.draft.Peek(); got != "debounced s2 draft" {
		t.Fatalf("restored s2 draft = %q, want %q", got, "debounced s2 draft")
	}
	r2.say("", 0)
	r2.until("s2 prompt sent", func() bool { return r2.daemon.count(func() int { return len(r2.daemon.prompts) }) == 1 })

	// Deleting s1 drops its persisted draft.
	r2.app.remove("s1")
	r2.until("s1 deleted", func() bool { return r2.app.convs.byID["s1"] == nil })
	r2.app.Close()

	// Restarting again must not resurrect sent s2 or deleted s1.
	r3 := newDraftRig(t, prefsPath, sessions)
	if got := r3.app.draft.Peek(); got != "fresh start draft" {
		t.Fatalf("third startup draft = %q, want %q", got, "fresh start draft")
	}
	r3.app.open("s1")
	settle(r3.tt)
	if got := r3.app.draft.Peek(); got != "" {
		t.Fatalf("deleted s1 resurrected draft %q", got)
	}
	r3.app.open("s2")
	settle(r3.tt)
	if got := r3.app.draft.Peek(); got != "" {
		t.Fatalf("sent s2 resurrected draft %q", got)
	}
}

func TestDraftStoreOversizedImageLRUCapAndCorruptFallback(t *testing.T) {
	t.Run("oversized image dropped without orphan mark", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, draftsFile)
		now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
		ds := newDraftStore(path, func() time.Time { return now })
		bigImg := contract.Attachment{Label: "Image #1", Data: make([]byte, maxPersistedImageBytes+1)}
		note := contract.Attachment{Label: "File #2", Path: filepath.Join(dir, "a.txt")}
		files := map[string]handed{
			bigImg.Label: {Attachment: bigImg, key: "big"},
			note.Label:   {Attachment: note, key: "note"},
		}
		ds.bySession["s1"] = savedDraft{text: written("[Image #1] [File #2] keep text", files), files: files, updated: now}
		ds.bySession["s2"] = savedDraft{text: written("[Image #1]", map[string]handed{bigImg.Label: files[bigImg.Label]}), files: map[string]handed{bigImg.Label: files[bigImg.Label]}, updated: now}
		d := newDraft()
		h := newHanding(d, nil, nil, nil)
		ds.active = "other"
		ds.flush(d, &h)

		reloaded := newDraftStore(path, nil)
		if _, exists := reloaded.bySession["s2"]; exists {
			t.Fatal("oversized-only draft should not persist")
		}
		got := reloaded.bySession["s1"]
		if s := said(got.text); s != " [File #2] keep text" {
			t.Fatalf("reloaded s1 text = %q, want oversized mark stripped", s)
		}
		if len(got.files) != 1 || got.files["File #2"].Path != note.Path {
			t.Fatalf("reloaded s1 files = %+v, want only File #2", got.files)
		}
	})

	t.Run("caps persisted drafts at LRU limit", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, draftsFile)
		base := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
		ds := newDraftStore(path, func() time.Time { return base })
		for i := range maxSavedDrafts + 5 {
			id := fmt.Sprintf("s-%03d", i)
			ds.bySession[id] = savedDraft{text: "draft " + id, updated: base.Add(time.Duration(i) * time.Second)}
		}
		d := newDraft()
		h := newHanding(d, nil, nil, nil)
		ds.active = "active-empty"
		ds.flush(d, &h)

		reloaded := newDraftStore(path, nil)
		if len(reloaded.bySession) != maxSavedDrafts {
			t.Fatalf("persisted %d drafts, want %d", len(reloaded.bySession), maxSavedDrafts)
		}
		if _, ok := reloaded.bySession["s-000"]; ok {
			t.Error("oldest draft s-000 was not evicted")
		}
		if _, ok := reloaded.bySession[fmt.Sprintf("s-%03d", maxSavedDrafts+4)]; !ok {
			t.Error("newest draft was lost")
		}
	})

	for name, content := range map[string]string{
		"corrupt json":   "{not valid json",
		"future version": `{"version":99,"drafts":{"s1":{"text":"future"}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), draftsFile)
			if err := os.WriteFile(path, []byte(content), draftsFileMode); err != nil {
				t.Fatal(err)
			}
			ds := newDraftStore(path, nil)
			if !ds.corrupt {
				t.Fatal("expected read-only fallback")
			}
			d := newDraft()
			h := newHanding(d, nil, nil, nil)
			d.words.Set("typed in memory")
			ds.switchTo("s1", d, &h)
			ds.flush(d, &h)
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(raw) != content {
				t.Fatalf("corrupt/future drafts.json was overwritten: %q", string(raw))
			}
		})
	}
}

func TestDraftStoreMidEditPersistsUnderlyingDraft(t *testing.T) {
	dir := t.TempDir()
	prefsPath := filepath.Join(dir, "window.json")
	draftsPath := filepath.Join(dir, draftsFile)
	r := newDraftRig(t, prefsPath, []contract.SessionInfo{{ID: "s1", Title: "Alpha"}})
	r.app.open("s1")
	r.until("s1 is read", func() bool { return r.app.convs.byID["s1"].read.Peek() })
	r.tt.Type("keep this draft")
	r.app.editMessage(&timeline.Item{ID: "m1", Message: "m1", Text: "old message"})
	settle(r.tt)
	if got := r.app.draft.Peek(); got != "old message" {
		t.Fatalf("composer during edit = %q", got)
	}
	r.app.FlushDrafts()
	raw, err := os.ReadFile(draftsPath)
	if err != nil {
		t.Fatalf("expected drafts.json after FlushDrafts: %v", err)
	}
	var saved persistedDrafts
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if got := saved.Drafts["s1"].Text; got != "keep this draft" {
		t.Fatalf("persisted mid-edit draft = %q, want %q", got, "keep this draft")
	}
}
