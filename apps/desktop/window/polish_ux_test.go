package window

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

func TestHandingSentScopedBySessionAndFIFO(t *testing.T) {
	th := newThumbs(t.Context(), nil, func(fn func()) { fn() })
	h := newHanding(newDraft(), nil, &th, nil)

	mk := func(path, key string) []handed {
		att := contract.Attachment{Path: path, Label: "Image 1"}
		return []handed{{Attachment: att, key: key}}
	}
	a, b, c := mk("/tmp/a.png", "k-a"), mk("/tmp/b.png", "k-b"), mk("/tmp/c.png", "k-c")

	h.recordSent("s1", "check [Image 1]", a)
	h.recordSent("s1", "check [Image 1]", b)
	h.recordSent("s2", "check [Image 1]", c)

	// Refusal in s2 must not drop s1's entries.
	h.discardSent("s2", "check [Image 1]")
	if len(h.sent) != 1 || len(h.sent[sentEntryKey{session: "s1", text: sentKey("check [Image 1]")}]) != 2 {
		t.Fatalf("unexpected sent map after s2 discard: %+v", h.sent)
	}

	// FIFO pop in s1 yields a then b, then map becomes empty.
	first, ok1 := h.popHead(sentEntryKey{session: "s1", text: sentKey("check [Image 1]")})
	second, ok2 := h.popHead(sentEntryKey{session: "s1", text: sentKey("check [Image 1]")})
	if !ok1 || !ok2 || first[0].key != "k-a" || second[0].key != "k-b" || len(h.sent) != 0 {
		t.Fatalf("FIFO pop mismatch: first=%v second=%v left=%d", first, second, len(h.sent))
	}
}

func TestSessionDiffCachedMatchesUncachedAndReusesEntries(t *testing.T) {
	edits := []timeline.FileEdit{
		{Kind: timeline.FileEditCreate, After: "line1\nline2\n"},
		{Kind: timeline.FileEditReplace, Before: "line1\n", After: "LINE1\n"},
	}
	cache := map[timeline.FileEdit][]diffRow{}
	got1 := sessionDiffCached(edits, cache)
	want := sessionDiff(edits)
	if len(got1) != len(want) || len(cache) != 2 {
		t.Fatalf("got %d rows (cache=%d), want %d rows", len(got1), len(cache), len(want))
	}
	// Adding a third edit reuses the 2 cached entries and adds only 1.
	edits = append(edits, timeline.FileEdit{Kind: timeline.FileEditAppend, After: "line3\n"})
	got2 := sessionDiffCached(edits, cache)
	if len(got2) != len(sessionDiff(edits)) || len(cache) != 3 {
		t.Fatalf("after 3rd edit: got %d rows (cache=%d)", len(got2), len(cache))
	}
}

func TestRefusedMessagePreservesMidDraftCaret(t *testing.T) {
	r := newRig(t)
	r.tt.Type("hello world")
	settle(r.tt)
	// Place caret between "hello" and " world" (offset 5).
	r.app.draft.field.SetTextSelection(5, 5)
	settle(r.tt)

	// Simulate a refused message returning above the active draft.
	r.app.giveBack(unsent{session: r.app.convs.selected.Peek(), text: "earlier", why: "failed"})
	settle(r.tt)

	want := "earlier\n\nhello world"
	if got := r.app.draft.Peek(); got != want {
		t.Fatalf("draft = %q, want %q", got, want)
	}
	start, end := r.app.draft.field.TextSelection()
	wantPos := len("earlier\n\n") + 5
	if start != wantPos || end != wantPos {
		t.Fatalf("caret = (%d,%d), want (%d,%d)", start, end, wantPos, wantPos)
	}
}

func TestPlacePickerOfferEqualAcrossUnrelatedSessionUpdates(t *testing.T) {
	a := placeOffer{
		picked:  "/work/a",
		spaces:  []pickRow{{dir: "/work/a", label: "A"}},
		folders: []pickRow{{dir: "/work/b", label: "b"}},
	}
	b := placeOffer{
		picked:  "/work/a",
		spaces:  []pickRow{{dir: "/work/a", label: "A"}},
		folders: []pickRow{{dir: "/work/b", label: "b"}},
	}
	if !samePlaceOffer(a, b) {
		t.Fatal("identical placeOffer snapshots compared unequal")
	}
	// Changing focus flag does not trigger memo invalidation.
	b.focus = true
	if !samePlaceOffer(a, b) {
		t.Fatal("focus flag caused placeOffer inequality")
	}
	// Verify PlacePicker opens and survives a background session update without losing focus.
	r := newRig(t)
	r.app.convs.sessions.hear([]contract.SessionInfo{
		{ID: "s1", Workspace: "/work/a", Title: "One"},
		{ID: "s2", Workspace: "/work/b", Title: "Two"},
	})
	settle(r.tt)
	r.app.spaces.pickOpen.Set(true)
	settle(r.tt)
	r.tt.Key(0, ui.KeyDown)
	settle(r.tt)
	wasFocused := r.tt.Focused("b") || r.tt.Focused("No folder")
	r.app.convs.sessions.hear([]contract.SessionInfo{
		{ID: "s1", Workspace: "/work/a", Title: "Updated Title"},
		{ID: "s2", Workspace: "/work/b", Title: "Two"},
	})
	settle(r.tt)
	stillFocused := r.tt.Focused("b") || r.tt.Focused("No folder")
	if wasFocused && !stillFocused {
		t.Fatal("background session update reset PlacePicker focus")
	}
}
