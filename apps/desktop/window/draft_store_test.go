package window

import (
	"context"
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

func TestDraftStoreUndoAndIMEIsolation(t *testing.T) {
	sessions := []contract.SessionInfo{{ID: "s1", Title: "Alpha"}, {ID: "s2", Title: "Beta"}}
	r := newDraftRig(t, "", sessions)

	r.app.open("s1")
	r.until("s1 is read", func() bool { return r.app.convs.byID["s1"].read.Peek() })
	r.tt.Type("alpha")
	r.tt.Advance(2 * time.Second)
	r.tt.Type(" more")

	// Switching to s2 resets undo history so Cmd+Z never leaks s1's text into s2.
	r.app.open("s2")
	r.until("s2 is read", func() bool { return r.app.convs.byID["s2"].read.Peek() })
	r.tt.Key(ui.Cmd, ui.KeyZ)
	settle(r.tt)
	if got := r.app.draft.Peek(); got != "" {
		t.Fatalf("Cmd+Z in empty s2 leaked s1 text %q", got)
	}

	// Typing in s2 then Cmd+Z undoes only s2, never resurrecting s1.
	r.tt.Type("beta")
	r.tt.Advance(2 * time.Second)
	r.tt.Type(" two")
	r.tt.Key(ui.Cmd, ui.KeyZ)
	settle(r.tt)
	if got := r.app.draft.Peek(); got != "beta" {
		t.Fatalf("Cmd+Z in s2 = %q, want %q", got, "beta")
	}

	// Active IME composition in s2 is cleared when switching back to s1.
	r.tt.Compose("ni", 2)
	if !r.app.draft.composing() {
		t.Fatal("expected composing state in s2")
	}
	r.app.open("s1")
	settle(r.tt)
	if r.app.draft.composing() {
		t.Fatal("IME composition leaked across conversation switch")
	}
	if got := r.app.draft.Peek(); got != "alpha more" {
		t.Fatalf("s1 draft = %q, want %q", got, "alpha more")
	}

	// Empty-to-empty switch after typing+deleting also resets undo history,
	// and multi-byte Chinese drafts place the caret at the rune end on switch.
	r.app.startNew()
	settle(r.tt)
	r.tt.Type("temp")
	r.tt.Advance(2 * time.Second)
	for range 4 {
		r.tt.Key(0, ui.KeyBackspace)
	}
	settle(r.tt)
	r.app.open("s2")
	settle(r.tt)
	r.app.draft.write("你好世界")
	settle(r.tt)
	r.app.startNew()
	settle(r.tt)
	r.tt.Key(ui.Cmd, ui.KeyZ)
	settle(r.tt)
	if got := r.app.draft.Peek(); got != "" {
		t.Fatalf("Cmd+Z after empty-to-empty switch leaked %q", got)
	}
	r.app.open("s2")
	settle(r.tt)
	r.tt.Type("！")
	if got := r.app.draft.Peek(); got != "你好世界！" {
		t.Fatalf("Chinese draft caret after switch gave %q, want %q", got, "你好世界！")
	}
}

func TestDraftStoreDeletedElsewhereRewindAndMerge(t *testing.T) {
	t.Run("rewind pick cleared and existing new draft kept without blank lines", func(t *testing.T) {
		r := newDraftRig(t, "", []contract.SessionInfo{{ID: "s1", Title: "Alpha"}})
		r.tt.Type("existing new draft")
		r.app.open("s1")
		r.until("s1 is read", func() bool { return r.app.convs.byID["s1"].read.Peek() })
		r.app.draft.rewindTo(&timeline.Item{ID: "m1", Message: "m1"})
		settle(r.tt)

		r.app.deletedElsewhere("s1")
		settle(r.tt)
		if got := r.app.draft.back.Peek(); got != (goingBack{}) {
			t.Fatalf("stale rewind pick survived deletion: %+v", got)
		}
		if got := r.app.draft.Peek(); got != "existing new draft" {
			t.Fatalf("merged empty composer + new draft = %q, want %q", got, "existing new draft")
		}
	})

	t.Run("open deleted draft merges over existing new-conversation draft", func(t *testing.T) {
		r := newDraftRig(t, "", []contract.SessionInfo{{ID: "s1", Title: "Alpha"}})
		r.tt.Type("in new")
		r.app.open("s1")
		r.until("s1 is read", func() bool { return r.app.convs.byID["s1"].read.Peek() })
		r.tt.Type("in s1")

		r.app.deletedElsewhere("s1")
		settle(r.tt)
		if got, want := r.app.draft.Peek(), "in s1\n\nin new"; got != want {
			t.Fatalf("merged draft = %q, want %q", got, want)
		}
	})
}

func TestDraftStoreBackgroundDeleteAndOwnDelete(t *testing.T) {

	t.Run("background deleted draft is rescued via Restore draft banner", func(t *testing.T) {
		r := newDraftRig(t, "", []contract.SessionInfo{{ID: "s1", Title: "Alpha"}, {ID: "s2", Title: "Beta"}})
		r.app.open("s1")
		r.until("s1 is read", func() bool { return r.app.convs.byID["s1"].read.Peek() })
		r.tt.Type("unsent in s1")
		r.app.open("s2")
		r.until("s2 is read", func() bool { return r.app.convs.byID["s2"].read.Peek() })
		r.tt.Type("working in s2")

		r.app.deletedElsewhere("s1")
		settle(r.tt)
		if !r.shows("A conversation with an unsent draft was deleted.") {
			t.Fatalf("expected rescue banner for background-deleted draft, got %q", r.tt.Texts())
		}
		r.clickNamed("Restore draft")
		settle(r.tt)
		if r.app.convs.selected.Peek() != "" || r.app.draft.Peek() != "unsent in s1" {
			t.Fatalf("restored selected=%q draft=%q", r.app.convs.selected.Peek(), r.app.draft.Peek())
		}
		r.app.open("s2")
		settle(r.tt)
		if got := r.app.draft.Peek(); got != "working in s2" {
			t.Fatalf("s2 draft = %q, want %q", got, "working in s2")
		}
	})

	t.Run("idle background deleted conversation rescues draft via session list refresh", func(t *testing.T) {
		r := newDraftRig(t, "", []contract.SessionInfo{{ID: "s1", Title: "Alpha"}, {ID: "s2", Title: "Beta"}})
		r.app.open("s1")
		r.until("s1 is read", func() bool { return r.app.convs.byID["s1"].read.Peek() })
		r.tt.Type("unsent in idle s1")
		r.app.open("s2")
		r.until("s2 is read", func() bool { return r.app.convs.byID["s2"].read.Peek() })
		r.tt.Type("working in s2")
		// Idle s1 is no longer followed; another Client deletes it and the Daemon refreshes the list.
		r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s2", Title: "Beta"}})
		settle(r.tt)
		if !r.shows(deletedDraftWhy) {
			t.Fatalf("expected rescue banner after idle session vanished from list, got %q", r.tt.Texts())
		}
		r.clickNamed("Restore draft")
		settle(r.tt)
		if r.app.convs.selected.Peek() != "" || r.app.draft.Peek() != "unsent in idle s1" {
			t.Fatalf("restored selected=%q draft=%q", r.app.convs.selected.Peek(), r.app.draft.Peek())
		}
	})

	t.Run("pending rename in flight is not mistaken for own delete", func(t *testing.T) {
		r := newDraftRig(t, "", []contract.SessionInfo{{ID: "s1", Title: "Alpha"}})
		r.app.open("s1")
		r.until("s1 is read", func() bool { return r.app.convs.byID["s1"].read.Peek() })
		r.tt.Type("keep during rename")
		// Simulate an in-flight non-delete change (e.g. rename) keyed by s1.
		renameGate := make(chan struct{})
		r.app.convs.sessions.change(change[[]contract.SessionInfo]{key: "s1", send: func(Backend, context.Context) error {
			<-renameGate
			return nil
		}}, func(error) {})
		r.app.deletedElsewhere("s1")
		close(renameGate)
		settle(r.tt)
		if got := r.app.draft.Peek(); got != "keep during rename" {
			t.Fatalf("draft dropped during pending rename: got %q, want %q", got, "keep during rename")
		}
	})

	t.Run("own delete discards draft even if stream ends before HTTP reply", func(t *testing.T) {
		r := newDraftRig(t, "", []contract.SessionInfo{{ID: "s1", Title: "Alpha"}})
		r.daemon.deleteGate = make(chan struct{})
		r.app.open("s1")
		r.until("s1 is read", func() bool { return r.app.convs.byID["s1"].read.Peek() })
		r.tt.Type("discard me")
		r.app.remove("s1")
		// Stream LossSession arrives before Delete HTTP responds.
		r.app.deletedElsewhere("s1")
		close(r.daemon.deleteGate)
		settle(r.tt)
		if got := r.app.draft.Peek(); got != "" {
			t.Fatalf("own delete leaked draft %q into new conversation", got)
		}
	})
}

func TestDraftStoreFollowUpMovedWhenMadeElsewhere(t *testing.T) {
	r := slowRig(t)
	r.say("first", 0)
	r.tt.Type("follow-up for first")
	r.app.open("s2")
	r.tt.Type("draft for s2")
	r.made()
	settle(r.tt)
	if r.app.convs.selected.Peek() != "s2" || r.app.draft.Peek() != "draft for s2" {
		t.Fatalf("s2 state disrupted: selected=%q draft=%q", r.app.convs.selected.Peek(), r.app.draft.Peek())
	}
	r.app.startNew()
	settle(r.tt)
	if got := r.app.draft.Peek(); got != "" {
		t.Fatalf("new conversation kept stale follow-up %q", got)
	}
	r.app.open("s1")
	settle(r.tt)
	if got := r.app.draft.Peek(); got != "follow-up for first" {
		t.Fatalf("s1 missed follow-up draft: got %q, want %q", got, "follow-up for first")
	}
}

func TestDraftStoreCorruptBannerAndTotalImageCap(t *testing.T) {
	t.Run("corrupt drafts.json surfaces windowProblem banner", func(t *testing.T) {
		dir := t.TempDir()
		prefsPath := filepath.Join(dir, "window.json")
		draftsPath := filepath.Join(dir, draftsFile)
		if err := os.WriteFile(draftsPath, []byte("{corrupt"), draftsFileMode); err != nil {
			t.Fatal(err)
		}
		r := newDraftRig(t, prefsPath, nil)
		if !r.shows("Unsent drafts could not be read") {
			t.Fatalf("expected corrupt drafts banner, got %q", r.tt.Texts())
		}
	})

	t.Run("total pasted image budget caps aggregate bytes across conversations", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, draftsFile)
		base := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
		ds := newDraftStore(path, func() time.Time { return base })
		chunk := make([]byte, maxPersistedImageBytes) // 512 KiB each; 4 fit in 2 MiB, 5th exceeds total budget
		for i := range 5 {
			id := fmt.Sprintf("s%d", i)
			img := contract.Attachment{Label: "Image #1", Data: chunk}
			files := map[string]handed{img.Label: {Attachment: img, key: id}}
			ds.bySession[id] = savedDraft{
				text:    written("[Image #1] note "+id, files),
				files:   files,
				updated: base.Add(time.Duration(i) * time.Second),
			}
		}
		d := newDraft()
		h := newHanding(d, nil, nil, nil)
		ds.active = "other"
		ds.flush(d, &h)

		reloaded := newDraftStore(path, nil)
		if len(reloaded.bySession["s4"].files) != 1 || len(reloaded.bySession["s1"].files) != 1 {
			t.Fatal("most-recent 4 images within 2 MiB cap should persist")
		}
		oldest := reloaded.bySession["s0"]
		if len(oldest.files) != 0 {
			t.Fatalf("5th image exceeded 2 MiB total cap and should be dropped, got %d files", len(oldest.files))
		}
		if got := said(oldest.text); got != " note s0" {
			t.Fatalf("5th draft text = %q, want dropped mark stripped", got)
		}
	})
}

func TestDraftStoreNoFalseRescueForUnlistedOrPreListDrafts(t *testing.T) {
	dir := t.TempDir()
	prefsPath := filepath.Join(dir, "window.json")
	draftsPath := filepath.Join(dir, draftsFile)
	seed := persistedDrafts{
		Version: draftsVersion,
		Drafts: map[string]persistedDraft{
			"s1":       {Text: "keep s1", UpdatedAt: time.Now()},
			"helper-1": {Text: "keep helper", UpdatedAt: time.Now()},
		},
	}
	raw, err := json.Marshal(seed)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(draftsPath, raw, draftsFileMode); err != nil {
		t.Fatal(err)
	}
	// Start without initial list, simulate convs.add before first list, then refresh list without helper-1.
	r := newDraftRig(t, prefsPath, nil)
	r.app.convs.add(contract.SessionInfo{ID: "s-new", Title: "Just created"})
	settle(r.tt)
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "Alpha"}, {ID: "s-new", Title: "Just created"}})
	settle(r.tt)
	if len(r.app.unsent.Peek()) != 0 {
		t.Fatalf("unexpected false rescue into unsent: %+v", r.app.unsent.Peek())
	}
	r.app.open("s1")
	settle(r.tt)
	if got := r.app.draft.Peek(); got != "keep s1" {
		t.Fatalf("s1 draft = %q, want %q", got, "keep s1")
	}
	r.app.open("helper-1")
	settle(r.tt)
	if got := r.app.draft.Peek(); got != "keep helper" {
		t.Fatalf("helper-1 draft = %q, want %q", got, "keep helper")
	}
}

func TestDraftStoreRescuedDraftSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	prefsPath := filepath.Join(dir, "window.json")
	notePath := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(notePath, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	sessions := []contract.SessionInfo{{ID: "s1", Title: "Alpha"}, {ID: "s2", Title: "Beta"}}

	r1 := newDraftRig(t, prefsPath, sessions)
	r1.app.open("s1")
	r1.until("s1 is read", func() bool { return r1.app.convs.byID["s1"].read.Peek() })
	r1.app.handing.handPaths([]string{notePath})
	r1.pasteImage(pngOf(t, 4, 4, teal))
	r1.tt.Type("rescue across restart")
	r1.app.open("s2")
	r1.until("s2 is read", func() bool { return r1.app.convs.byID["s2"].read.Peek() })
	r1.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s2", Title: "Beta"}})
	settle(r1.tt)
	if !r1.shows(deletedDraftWhy) {
		t.Fatalf("expected rescue banner before restart, got %q", r1.tt.Texts())
	}
	// Quit WITHOUT restoring or dismissing.
	r1.app.Close()

	// Fresh App must still offer the rescued draft with text and attachments intact.
	r2 := newDraftRig(t, prefsPath, []contract.SessionInfo{{ID: "s2", Title: "Beta"}})
	if !r2.shows(deletedDraftWhy) {
		t.Fatalf("rescued draft lost after restart: %q", r2.tt.Texts())
	}
	r2.clickNamed("Restore draft")
	settle(r2.tt)
	if got, want := said(r2.app.draft.Peek()), "[File #1] [Image #2]rescue across restart"; got != want {
		t.Fatalf("restored text = %q, want %q", got, want)
	}
	if got := r2.tiles(); !slices.Equal(got, []string{"File #1", "Image #2"}) {
		t.Fatalf("restored tiles = %q, want [File #1 Image #2]", got)
	}
	r2.app.Close()

	// Restarting after restoration must not re-show the rescue banner.
	r3 := newDraftRig(t, prefsPath, []contract.SessionInfo{{ID: "s2", Title: "Beta"}})
	if r3.shows(deletedDraftWhy) {
		t.Fatal("rescued banner reappeared after already restored")
	}
}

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

func TestDraftStoreStartNewBeforeMadeAndForkUndoReset(t *testing.T) {
	t.Run("startNew before made keeps follow-up with created session", func(t *testing.T) {
		r := slowRig(t)
		r.say("first", 0)
		r.tt.Type("follow-up for first")
		r.app.startNew()
		settle(r.tt)
		if got := r.app.draft.Peek(); got != "" {
			t.Fatalf("second new conversation inherited follow-up %q", got)
		}
		r.tt.Type("second new conv")
		r.made()
		settle(r.tt)
		if r.app.convs.selected.Peek() != "" || r.app.draft.Peek() != "second new conv" {
			t.Fatalf("second new conv disrupted: selected=%q draft=%q", r.app.convs.selected.Peek(), r.app.draft.Peek())
		}
		r.app.open("s1")
		settle(r.tt)
		if got := r.app.draft.Peek(); got != "follow-up for first" {
			t.Fatalf("s1 missed follow-up after startNew: got %q, want %q", got, "follow-up for first")
		}
	})

	t.Run("intermediate switch before startNew still keeps follow-up with created session", func(t *testing.T) {
		r := slowRig(t)
		r.say("first", 0)
		r.tt.Type("follow-up via s2")
		r.app.open("s2")
		settle(r.tt)
		r.app.startNew()
		settle(r.tt)
		if got := r.app.draft.Peek(); got != "" {
			t.Fatalf("new conversation inherited follow-up after intermediate switch: %q", got)
		}
		r.tt.Type("fresh new draft")
		r.made()
		settle(r.tt)
		if r.app.convs.selected.Peek() != "" || r.app.draft.Peek() != "fresh new draft" {
			t.Fatalf("new conv state disrupted: selected=%q draft=%q", r.app.convs.selected.Peek(), r.app.draft.Peek())
		}
		r.app.open("s1")
		settle(r.tt)
		if got := r.app.draft.Peek(); got != "follow-up via s2" {
			t.Fatalf("s1 missed follow-up after intermediate switch: got %q, want %q", got, "follow-up via s2")
		}
	})

	t.Run("fork preserves draft while resetting source undo history", func(t *testing.T) {
		r := sampledRig(t)
		r.tt.Type("discarded source")
		r.tt.Advance(2 * time.Second)
		r.app.draft.write("keep for fork")
		settle(r.tt)
		r.pick("More")
		r.tt.Key(0, ui.KeyF)
		r.until("fork opens", func() bool { return r.app.convs.selected.Peek() == "s1-fork" })
		settle(r.tt)
		if got := r.app.draft.Peek(); got != "keep for fork" {
			t.Fatalf("fork draft = %q, want %q", got, "keep for fork")
		}
		r.tt.Key(ui.Cmd, ui.KeyZ)
		settle(r.tt)
		if got := r.app.draft.Peek(); got != "keep for fork" {
			t.Fatalf("Cmd+Z in fork recovered source text %q", got)
		}
	})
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

func TestDraftStorePendingFollowUpSurvivesQuitWhileCreating(t *testing.T) {
	dir := t.TempDir()
	prefsPath := filepath.Join(dir, "window.json")

	r1 := newDraftRig(t, prefsPath, nil)
	r1.daemon.slow = make(chan error, 4)
	r1.say("first", 0)
	r1.tt.Type("pending follow-up across quit")
	r1.app.startNew()
	settle(r1.tt)
	// Quit while NewSession is still blocked; unblock channel after Close to clean up goroutine.
	r1.app.Close()
	close(r1.daemon.slow)

	r2 := newDraftRig(t, prefsPath, nil)
	if !r2.shows(deletedDraftWhy) {
		t.Fatalf("expected persisted follow-up rescue banner on restart, got %q", r2.tt.Texts())
	}
	r2.clickNamed("Restore draft")
	settle(r2.tt)
	if got := r2.app.draft.Peek(); got != "pending follow-up across quit" {
		t.Fatalf("restored follow-up = %q, want %q", got, "pending follow-up across quit")
	}
}

func TestDraftStoreFailedCreationAndIdenticalPendingFollowUpsSurviveQuit(t *testing.T) {
	t.Run("failed creation while in another session keeps follow-up durable across restart", func(t *testing.T) {
		dir := t.TempDir()
		prefsPath := filepath.Join(dir, "window.json")
		sessions := []contract.SessionInfo{{ID: "s2", Title: "Beta"}}

		r1 := newDraftRig(t, prefsPath, sessions)
		r1.daemon.slow = make(chan error, 4)
		r1.say("first", 0)
		r1.tt.Type("follow-up on failed create")
		r1.app.startNew()
		settle(r1.tt)
		r1.app.open("s2")
		r1.until("s2 is read", func() bool { return r1.app.convs.byID["s2"].read.Peek() })
		r1.daemon.slow <- errRefused
		r1.until("refusal queued", func() bool { return len(r1.app.unsent.Peek()) >= 2 })
		r1.app.Close()
		close(r1.daemon.slow)

		r2 := newDraftRig(t, prefsPath, sessions)
		r2.clickNamed("Restore draft")
		settle(r2.tt)
		if got := r2.app.draft.Peek(); got != "follow-up on failed create" {
			t.Fatalf("restored failed-creation follow-up = %q, want %q", got, "follow-up on failed create")
		}
	})

	t.Run("completing one of two identical pending creations keeps the second backup", func(t *testing.T) {
		dir := t.TempDir()
		prefsPath := filepath.Join(dir, "window.json")

		r1 := newDraftRig(t, prefsPath, nil)
		r1.daemon.slow = make(chan error, 8)
		r1.say("first-a", 0)
		r1.tt.Type("identical follow-up")
		r1.app.startNew()
		settle(r1.tt)

		r1.say("first-b", 0)
		r1.tt.Type("identical follow-up")
		r1.app.startNew()
		settle(r1.tt)

		// Let only the first creation + its first prompt finish; keep the second creation blocked.
		r1.daemon.slow <- nil
		r1.daemon.slow <- nil
		r1.until("s1 created", func() bool { return r1.app.convs.byID["s1"] != nil })
		r1.app.Close()
		close(r1.daemon.slow)

		r2 := newDraftRig(t, prefsPath, []contract.SessionInfo{{ID: "s1", Title: "First"}})
		if !r2.shows(deletedDraftWhy) {
			t.Fatalf("second identical pending follow-up disappeared after first completed: %q", r2.tt.Texts())
		}
		r2.clickNamed("Restore draft")
		settle(r2.tt)
		if got := r2.app.draft.Peek(); got != "identical follow-up" {
			t.Fatalf("restored second follow-up = %q, want %q", got, "identical follow-up")
		}
		r2.app.open("s1")
		settle(r2.tt)
		if got := r2.app.draft.Peek(); got != "identical follow-up" {
			t.Fatalf("first session s1 lost its follow-up: got %q, want %q", got, "identical follow-up")
		}
	})
}

func TestDraftStoreStaleRescueAndDetachedCreationFailureIsolation(t *testing.T) {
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

		// Both builds load the initial draft; A updates and rescues it, then B rescues its stale copy.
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

	t.Run("failed detached creation does not contaminate a second pending new conversation", func(t *testing.T) {
		r := slowRig(t)
		// Start creation A with a follow-up, then detach into creation B with its own follow-up.
		r.say("first-a", 0)
		r.tt.Type("follow-up A")
		r.app.startNew()
		settle(r.tt)
		r.say("first-b", 0)
		r.tt.Type("follow-up B")

		// Fail creation A while creation B is awaiting NewSession.
		r.daemon.slow <- errRefused
		r.until("A failure queued without touching B", func() bool { return len(r.app.unsent.Peek()) >= 1 })
		if got := r.app.draft.Peek(); got != "follow-up B" {
			t.Fatalf("detached creation A contaminated B's composer: got %q, want %q", got, "follow-up B")
		}
		// Let creation B finish; B keeps only follow-up B.
		r.daemon.slow <- nil
		r.daemon.slow <- nil
		r.until("B created", func() bool { return r.app.convs.byID["s1"] != nil })
		if got := r.app.draft.Peek(); got != "follow-up B" {
			t.Fatalf("created conversation B holds %q, want %q", got, "follow-up B")
		}
	})
}
