package window

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

func TestHandingSentScopedBySessionAndFIFO(t *testing.T) {
	th := newThumbs(t.Context(), nil, func(fn func()) { fn() })
	h := newHanding(newDraft(), nil, &th, nil)

	mk := func(path, key string) []handed {
		att := contract.Attachment{Path: path, Label: "Image 1"}
		return []handed{{Attachment: att, key: key}}
	}
	a, b, c, d := mk("/tmp/a.png", "k-a"), mk("/tmp/b.png", "k-b"), mk("/tmp/c.png", "k-c"), mk("/tmp/d.png", "k-d")

	h.recordSent("req-a", "s1", "check [Image 1]", a)
	h.recordSent("req-b", "s1", "check [Image 1]", b)
	h.recordSent("req-c", "s2", "check [Image 1]", c)
	h.recordSent("req-d", "", "check [Image 1]", d)

	// Another session must never steal an unmade session's pending entry.
	if _, ok := h.popSent("s3", "", "check [Image 1]"); ok {
		t.Fatal("s3 consumed unmade session entry")
	}
	// Refusing req-a removes only req-a, preserving req-b in s1.
	h.discardSentByRequest("req-a")
	gotB, okB := h.popSent("s1", "", "check [Image 1]")
	if !okB || gotB[0].key != "k-b" {
		t.Fatalf("expected req-b after discarding req-a, got %v (ok=%v)", gotB, okB)
	}
	// Assigning the unmade request binds it to s-new cleanly.
	h.assignSession([]string{"req-d"}, "s-new")
	gotD, okD := h.popSent("s-new", "", "check [Image 1]")
	if !okD || gotD[0].key != "k-d" {
		t.Fatalf("expected req-d bound to s-new, got %v (ok=%v)", gotD, okD)
	}
	// Binding and discarding by MessageID removes only the targeted entry.
	h.bindMessage("req-c", "msg-c")
	h.discardSentByMessage("msg-c")
	if len(h.sent) != 0 {
		t.Fatalf("expected empty sent queue after discardSentByMessage, left=%+v", h.sent)
	}
}

func TestHandingOutOfOrderArrivalWithdrawalAndDropPreservesThumbnails(t *testing.T) {
	th := newThumbs(t.Context(), nil, func(fn func()) { fn() })
	h := newHanding(newDraft(), nil, &th, nil)
	seedThumb := func(key string) *ui.Signal[ui.ImageSource] {
		sig := ui.NewSignal[ui.ImageSource](nil)
		th.made[key] = sig
		th.order = append(th.order, key)
		return sig
	}
	mk := func(key string) []handed {
		return []handed{{Label: "Image 1", key: key}}
	}

	// 1. Out-of-order commit: steer B (msg-b) arrives before follow-up A (msg-a), both image-only "[Image 1]".
	sigA, sigB := seedThumb("draft-a"), seedThumb("draft-b")
	h.recordSent("req-a", "s1", "[Image 1]", mk("draft-a"))
	h.recordSent("req-b", "s1", "[Image 1]", mk("draft-b"))
	h.bindMessage("req-a", "msg-a")
	h.bindMessage("req-b", "msg-b")

	if !h.claimThumbs("s1", "msg-b", "[Image 1]", mk("saved-b")) || !h.claimThumbs("s1", "msg-a", "[Image 1]", mk("saved-a")) {
		t.Fatal("expected out-of-order commits to match their pending entries")
	}
	if th.made["saved-b"] != sigB || th.made["saved-a"] != sigA {
		t.Fatalf("out-of-order commit swapped thumbnails: saved-a=%p(want %p) saved-b=%p(want %p)",
			th.made["saved-a"], sigA, th.made["saved-b"], sigB)
	}

	// 2. Out-of-order withdrawal: queue A and B, withdraw B, commit A -> A keeps A's thumbnail.
	sigA2, sigB2 := seedThumb("draft-a2"), seedThumb("draft-b2")
	h.recordSent("req-a2", "s1", "[Image 1]", mk("draft-a2"))
	h.recordSent("req-b2", "s1", "[Image 1]", mk("draft-b2"))
	h.bindMessage("req-a2", "msg-a2")
	h.bindMessage("req-b2", "msg-b2")

	h.discardSentByMessage("msg-b2")
	if !h.claimThumbs("s1", "msg-a2", "[Image 1]", mk("saved-a2")) {
		t.Fatal("expected msg-a2 to match after withdrawing msg-b2")
	}
	if th.made["saved-a2"] != sigA2 || th.made["saved-a2"] == sigB2 {
		t.Fatalf("withdrawing msg-b2 corrupted msg-a2 thumbnail: got=%p want=%p", th.made["saved-a2"], sigA2)
	}

	// 3. Idempotent drop: drop msg-d1, resend identical text as msg-d2, duplicate drop discard leaves msg-d2 intact.
	sigD2 := seedThumb("draft-d2")
	h.recordSent("req-d1", "s1", "[Image 1]", mk("draft-d1"))
	h.bindMessage("req-d1", "msg-d1")
	h.discardSentByMessage("msg-d1")
	h.recordSent("req-d2", "s1", "[Image 1]", mk("draft-d2"))
	h.bindMessage("req-d2", "msg-d2")
	h.discardSentByMessage("msg-d1") // idempotent repeat
	if !h.claimThumbs("s1", "msg-d2", "[Image 1]", mk("saved-d2")) {
		t.Fatal("expected msg-d2 to match after duplicate drop discard")
	}
	if th.made["saved-d2"] != sigD2 {
		t.Fatalf("duplicate drop discard clobbered resent msg-d2 thumbnail")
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

	// First refused message returns above active typing.
	r.app.giveBack(unsent{session: r.app.convs.selected.Peek(), text: "earlier", why: "failed"})
	settle(r.tt)

	want := "earlier\n\nhello world"
	if got := r.app.draft.Peek(); got != want {
		t.Fatalf("draft = %q, want %q", got, want)
	}
	start, end := r.app.draft.field.TextSelection()
	wantPos := len("earlier\n\n") + 5
	if start != wantPos || end != wantPos {
		t.Fatalf("caret after 1st refusal = (%d,%d), want (%d,%d)", start, end, wantPos, wantPos)
	}

	// Second refused message inserts between regained and active typing; caret stays at "hello| world".
	r.app.giveBack(unsent{session: r.app.convs.selected.Peek(), text: "second", why: "failed again"})
	settle(r.tt)

	want2 := "earlier\n\nsecond\n\nhello world"
	if got := r.app.draft.Peek(); got != want2 {
		t.Fatalf("draft after 2nd refusal = %q, want %q", got, want2)
	}
	start, end = r.app.draft.field.TextSelection()
	wantPos2 := len("earlier\n\nsecond\n\n") + 5
	if start != wantPos2 || end != wantPos2 {
		t.Fatalf("caret after 2nd refusal = (%d,%d), want (%d,%d)", start, end, wantPos2, wantPos2)
	}
}

func TestPlacePickerOfferEqualAcrossUnrelatedSessionAndWorkspaceUpdates(t *testing.T) {
	r := newRig(t)
	ws := contract.WorkspaceList{Workspaces: []contract.WorkspaceInfo{{ID: "w1", Name: "Alpha", Dir: "/work/a"}}}
	r.app.spaces.list.hear(ws)
	r.app.convs.sessions.hear([]contract.SessionInfo{
		{ID: "s1", Workspace: "/work/a", Title: "One"},
		{ID: "s2", Workspace: "/work/b", Title: "Two"},
	})
	settle(r.tt)
	r.app.spaces.pickOpen.Set(true)
	settle(r.tt)

	// Move focus onto the "No folder" row and verify focus is held.
	for range 4 {
		if r.tt.Focused("No folder") {
			break
		}
		r.tt.Key(0, ui.KeyDown)
		settle(r.tt)
	}
	if !r.tt.Focused("No folder") {
		t.Fatal("failed to focus No folder row in PlacePicker")
	}

	// Unrelated session title update and identical workspace list reload must not rebuild or reset focus.
	r.app.convs.sessions.hear([]contract.SessionInfo{
		{ID: "s1", Workspace: "/work/a", Title: "Updated Title"},
		{ID: "s2", Workspace: "/work/b", Title: "Two"},
	})
	r.app.spaces.list.hear(ws)
	settle(r.tt)
	if !r.tt.Focused("No folder") {
		t.Fatal("background session or workspace update reset PlacePicker focus")
	}
}

func TestFindRevealsToolLineAndMidRunNoticeAndClearsOnClose(t *testing.T) {
	k := newTalk(t)
	k.asks("Run a long batch.")
	k.works(36)
	k.feed(core.NoticeCommitted{
		Header: k.head(),
		Message: models.Message{
			ID:     "n-mid",
			Role:   models.RoleNotice,
			Notice: &models.NoticeInfo{Kind: core.NoticeReplyCutOff},
			Parts:  []models.ContentPart{{Kind: models.ContentKindText, Text: "Mid-run notice checkpoint"}},
		},
	})
	k.works(4)
	k.says("Finished.", 0)

	// Find jumps to the 40th tool call deep inside the folded work block.
	k.tt.Key(ui.Cmd, ui.KeyF)
	k.tt.Type("call-40")
	k.rest()
	if !k.seen("call-40") {
		t.Fatalf("Find did not reveal deep tool call call-40")
	}

	// Replace query with a mid-run notice inside the same folded work block.
	k.tt.Key(ui.Cmd, ui.KeyA)
	k.tt.Type("Mid-run notice checkpoint")
	k.rest()
	if !k.seen("Mid-run notice checkpoint") {
		t.Fatalf("Find did not reveal mid-run notice inside work block")
	}

	// Closing Find clears foundRow so refolding/reopening never jumps back.
	k.tt.Key(0, ui.KeyEscape)
	k.rest()
	cv := k.app.convs.currentPeek()
	if cv.view.found.Peek() != (foundRow{}) {
		t.Fatalf("foundRow not cleared when Find closed: %+v", cv.view.found.Peek())
	}
}

func TestLiveToolOutputFollowsBottomPausesOnScrollUpAndResumes(t *testing.T) {
	lines := ui.NewSignal("")
	live := ui.NewSignal(true)
	appendLines := func(from, count int) {
		var b strings.Builder
		b.WriteString(lines.Peek())
		for i := from; i < from+count; i++ {
			fmt.Fprintf(&b, "output-line-%02d\n", i)
		}
		lines.Set(b.String())
	}
	appendLines(1, 30)

	var place *ui.ScrollState
	tt := ui.NewTester(func() {
		ui.Column().Children(func() {
			place = outputBlockLive(lines.Get, live.Get)
		})
	}, 400, 320)
	settle(tt)

	// Appending while live auto-follows the newest output at the bottom.
	appendLines(31, 15)
	settle(tt)
	if place.MaxY() <= 0 || place.MaxY()-place.Y() > 8 {
		t.Fatalf("live tool output did not follow bottom: y=%v maxY=%v", place.Y(), place.MaxY())
	}

	// Scrolling up pauses auto-follow when more output arrives.
	place.ScrollTo(0, 0)
	settle(tt)
	appendLines(46, 15)
	settle(tt)
	if place.Y() > 8 {
		t.Fatalf("auto-follow jumped away after user scrolled up: y=%v maxY=%v", place.Y(), place.MaxY())
	}

	// Scrolling back to bottom resumes auto-follow on subsequent output.
	place.ScrollTo(0, place.MaxY())
	settle(tt)
	appendLines(61, 15)
	settle(tt)
	if place.MaxY()-place.Y() > 8 {
		t.Fatalf("auto-follow did not resume at bottom: y=%v maxY=%v", place.Y(), place.MaxY())
	}
}
