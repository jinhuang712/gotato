package harness

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// numbered returns events with the numbers a Record gives them.
func numbered(t *testing.T, events ...core.Event) []core.Event {
	t.Helper()
	out, err := record.New().Write(t.Context(), events)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// pageOf is the page of events that args ask for, and its JSON.
func pageOf(t *testing.T, events []core.Event, args contract.PeekArgs) (contract.PeekPage, string) {
	t.Helper()
	args.SessionID = peekPeer
	args, errMsg := validatePeek(peekCaller, args)
	if errMsg != "" {
		t.Fatal(errMsg)
	}
	encoded, err := peekJSON(newPeekView(events).entries, args)
	if err != nil {
		t.Fatal(err)
	}
	if len(encoded) > maxPeekBytes {
		t.Errorf("the page takes %d bytes, want at most %d", len(encoded), maxPeekBytes)
	}
	var page contract.PeekPage
	if err := json.Unmarshal([]byte(encoded), &page); err != nil {
		t.Fatalf("the page is no JSON: %v\n%s", err, encoded)
	}
	return page, encoded
}

// readForward and readBack page through all of events, and return the texts in
// the order of the conversation.
func readForward(t *testing.T, events []core.Event, limit int) []string {
	t.Helper()
	var texts []string
	for cursor, more := uint64(0), true; more; {
		page, _ := pageOf(t, events, contract.PeekArgs{After: new(cursor), Limit: limit})
		texts, cursor, more = append(texts, textsOf(page)...), page.After, page.HasNewer
	}
	return texts
}

func readBack(t *testing.T, events []core.Event, limit int) []string {
	t.Helper()
	page, _ := pageOf(t, events, contract.PeekArgs{Limit: limit})
	texts := textsOf(page)
	for page.HasOlder {
		page, _ = pageOf(t, events, contract.PeekArgs{Before: new(page.Before), Limit: limit})
		texts = append(textsOf(page), texts...)
	}
	return texts
}

func answered(result models.ToolResult, parts ...models.ContentPart) core.Event {
	return core.ToolResultCommitted{
		Header: core.NewHeader("", "", 0), CallID: result.CallID, Status: result.Status,
		Message: models.Message{Role: models.RoleToolResult, Parts: parts, ToolResult: &result},
	}
}

func textPart(text string) models.ContentPart {
	return models.ContentPart{Kind: models.ContentKindText, Text: text}
}

// peekConversation holds an entry of each kind a peer is shown, and beside them
// what it is not.
func peekConversation(t *testing.T) []core.Event {
	t.Helper()
	thought := models.ContentPart{Kind: models.ContentKindReasoning, Text: "hidden-thought", Signature: []byte("hidden-signature")}
	reply := replied("Reading both.",
		models.ToolCall{ID: "raw-call-1", ToolID: "read", Arguments: []byte(`{"path":"a.go"}`)},
		models.ToolCall{ID: "raw-call-2", ToolID: "bash", Arguments: []byte(`{"command":"make"}`)},
	)
	reply.Message.Parts = append([]models.ContentPart{thought}, reply.Message.Parts...)
	silent := replied("")
	silent.Message.Parts = []models.ContentPart{thought}
	return numbered(t,
		core.RunStarted{Header: core.NewHeader("", "raw-run", 0)},
		said(contract.FormatAgentMessage("origin-1", contract.SendExpectNotifyOnly, "look at a.go")),
		core.NoticeCommitted{Header: core.NewHeader("", "", 0), Message: models.Message{
			Role:   models.RoleNotice,
			Parts:  []models.ContentPart{textPart("notice-secret")},
			Notice: &models.NoticeInfo{Kind: "workspace_context"},
		}},
		reply,
		answered(models.ToolResult{CallID: "raw-call-1", Status: models.ToolResultStatusOK, Metadata: map[string]string{"path": "metadata-secret"}},
			textPart("package a"), models.ContentPart{Kind: models.ContentKindImage, Data: []byte("binary-secret"), MIMEType: "image/png"}),
		answered(models.ToolResult{CallID: "raw-call-2", Status: models.ToolResultStatusFailed, SafeError: "make: no rule"}),
		silent,
		core.ReplyCutOff{Header: core.NewHeader("", "", 0), Message: models.AssistantMessage("Half a sen")},
		core.RunEnded{Header: core.NewHeader("", "raw-run", 0), Status: core.RunStatusFailed, Cause: "model_failure", Error: "the provider is overloaded"},
	)
}

func TestPeekShowsTheConversationAndNothingInternal(t *testing.T) {
	t.Parallel()
	page, encoded := pageOf(t, peekConversation(t), contract.PeekArgs{})
	for i := range page.Entries {
		if page.Entries[i].At.IsZero() {
			t.Errorf("entry %d has no time", i)
		}
		page.Entries[i].At = page.Entries[0].At
	}
	at := page.Entries[0].At
	want := []contract.PeekEntry{
		{Sequence: 2, At: at, Role: contract.PeekRoleUser, From: "origin-1", Text: "look at a.go"},
		{Sequence: 4, At: at, Role: contract.PeekRoleAssistant, Text: "Reading both.", ToolCalls: []contract.PeekToolCall{
			{Tool: "read", Arguments: `{"path":"a.go"}`}, {Tool: "bash", Arguments: `{"command":"make"}`},
		}},
		{Sequence: 5, At: at, Role: contract.PeekRoleToolResult, Tool: "read", CallSequence: 4, CallNumber: 1, Status: "ok", Text: "package a\n[1 image not shown]"},
		{Sequence: 6, At: at, Role: contract.PeekRoleToolResult, Tool: "bash", CallSequence: 4, CallNumber: 2, Status: "failed", Text: "make: no rule"},
		{Sequence: 8, At: at, Role: contract.PeekRoleAssistant, Text: "Half a sen", Incomplete: true},
		{Sequence: 9, At: at, Role: contract.PeekRoleRunError, Status: "failed", Text: "the provider is overloaded"},
	}
	if !reflect.DeepEqual(page.Entries, want) {
		t.Errorf("entries =\n%+v, want\n%+v", page.Entries, want)
	}
	for _, secret := range []string{"hidden", "secret", "YmluYXJ5", "aGlkZGVu", "raw-", "agent_message", "model_failure"} {
		if strings.Contains(encoded, secret) {
			t.Errorf("the page holds %q:\n%s", secret, encoded)
		}
	}
}

func TestPeekPagesBackAndForward(t *testing.T) {
	t.Parallel()
	var all []string
	var events []core.Event
	for i := range 12 {
		all = append(all, fmt.Sprintf("m%d", i+1))
		// Entries nobody is shown leave gaps in the sequence.
		events = append(events, said(all[i]), core.TurnStarted{Header: core.NewHeader("", "", 0)})
	}
	events = numbered(t, events...)

	latest, _ := pageOf(t, events, contract.PeekArgs{})
	wantTexts(t, "latest page", latest, all[2:]...)
	older, _ := pageOf(t, events, contract.PeekArgs{Before: new(latest.Before)})
	wantTexts(t, "page before", older, all[:2]...)
	next, _ := pageOf(t, events, contract.PeekArgs{After: new(older.After), Limit: 3})
	wantTexts(t, "page after the oldest", next, all[2:5]...)
	end, _ := pageOf(t, events, contract.PeekArgs{After: new(latest.After)})
	wantTexts(t, "page after the last entry", end)
	type cursors struct {
		older, newer  bool
		before, after uint64
	}
	for what, c := range map[string]struct {
		page contract.PeekPage
		want cursors
	}{
		"latest": {latest, cursors{older: true, before: 5, after: 23}},
		"oldest": {older, cursors{newer: true, after: 3}},
		"empty":  {end, cursors{older: true, before: 24, after: 23}},
	} {
		if got := (cursors{c.page.HasOlder, c.page.HasNewer, c.page.Before, c.page.After}); got != c.want {
			t.Errorf("cursors of the %s page = %+v, want %+v", what, got, c.want)
		}
	}
	if got := readForward(t, events, 5); !slices.Equal(got, all) {
		t.Errorf("paging forward read %q, want %q", got, all)
	}
	if got := readBack(t, events, 5); !slices.Equal(got, all) {
		t.Errorf("paging back read %q, want %q", got, all)
	}
}

func TestPeekShowsOnlyTheCurrentBranch(t *testing.T) {
	t.Parallel()
	events := numbered(t, said("first"), said("second"), rewound(1), said("third"), rewound(2))
	for upTo, want := range map[int][]string{
		3: {"first"},
		4: {"first", "third"},
		// Going back to before the first rewind brings back what it left behind.
		5: {"first", "second"},
	} {
		page, _ := pageOf(t, events[:upTo], contract.PeekArgs{})
		wantTexts(t, fmt.Sprintf("after %d events", upTo), page, want...)
	}
	leftBehind := uint64(2)
	page, _ := pageOf(t, events[:4], contract.PeekArgs{After: &leftBehind})
	wantTexts(t, "after a message left behind", page, "third")
}

// A follow adds one Event at a time, which gives what reading them all does.
func TestPeekViewGrowsAsItsEventsAreStored(t *testing.T) {
	t.Parallel()
	call := models.ToolCall{ID: "again", ToolID: "bash"}
	done := models.ToolResult{CallID: "again", Status: models.ToolResultStatusOK}
	events := numbered(t, said("first"), replied("a", call), answered(done), replied("b", models.ToolCall{ID: "x", ToolID: "read"}, call),
		answered(done), rewound(3), said("second"), answered(done), rewound(5), replied("c"))
	view := newPeekView(nil)
	for i, event := range events {
		view.add(event)
		whole := newPeekView(slices.Clone(events[:i+1]))
		if !reflect.DeepEqual(view.entries, whole.entries) || view.head() != whole.head() || view.last() != whole.last() {
			t.Errorf("after event %d the view holds\n%+v, want\n%+v", i+1, view.entries, whole.entries)
		}
	}
}

func TestPeekViewReadsNothingAgainForEventsItDoesNotShow(t *testing.T) {
	t.Parallel()
	events := numbered(t, said("first"),
		core.TurnStarted{Header: core.NewHeader("", "", 0)},
		core.ReplyPartKept{Header: core.NewHeader("", "", 0), MessageID: "m", Text: "stream"},
		core.MetadataChanged{Header: core.NewHeader("", "", 0), Key: "title", Value: "t"},
		core.RunEnded{Header: core.NewHeader("", "", 0), Status: core.RunStatusCompleted})
	view := newPeekView(events[:1])
	first := &view.entries[0]
	for _, event := range events[1:] {
		view.add(event)
		if len(view.entries) != 1 || &view.entries[0] != first {
			t.Errorf("%s made the entries anew", event.Kind())
		}
	}
	if view.head() != uint64(len(events)) || view.last() != 1 {
		t.Errorf("head %d and last %d, want %d and 1", view.head(), view.last(), len(events))
	}
}

func TestPeekCutsLongTextAndStaysWithinAPage(t *testing.T) {
	t.Parallel()
	// Just over what a page shares out, so that a page of one entry cuts it too.
	const line = "héllo 世界\n"
	long := strings.Repeat(line, peekTextBytes/len(line)+1)
	events := numbered(t, slices.Repeat([]core.Event{replied(long)}, contract.PeekMaxLimit)...)
	for _, limit := range []int{1, contract.PeekDefaultLimit, contract.PeekMaxLimit} {
		page, encoded := pageOf(t, events, contract.PeekArgs{Limit: limit})
		if len(page.Entries) != limit || strings.ContainsRune(encoded, utf8.RuneError) {
			t.Fatalf("limit %d: %d entries, or a character cut in half", limit, len(page.Entries))
		}
		body, note, _ := strings.Cut(page.Entries[0].Text, "\n[cut: ")
		share := peekTextBytes / limit
		if !strings.HasPrefix(long, body) || len(body) > share || len(body) <= share/2 {
			t.Errorf("limit %d: %d bytes of text, want the start of it, near %d", limit, len(body), share)
		}
		if want := fmt.Sprintf("the first %d of %d bytes]", len(body), len(long)); note != want {
			t.Errorf("limit %d: the cut says %q, want %q", limit, note, want)
		}
	}
}

// A result the runtime moved out of the Context ends with a reference that only
// the peer can read.
func TestPeekLeavesOutTheReferenceOfASpilledResult(t *testing.T) {
	t.Parallel()
	const note = "\n[Result cut: 88 KiB, 3 pages. Read it page by page with read_result(ref=\"result:big\", page=1).]"
	page, _ := pageOf(t, numbered(t, answered(
		models.ToolResult{CallID: "big", Status: models.ToolResultStatusOK, Spilled: &models.SpilledResult{Seq: 9, Bytes: 90000, NoteBytes: len(note)}},
		textPart("the start"+note))), contract.PeekArgs{})
	wantTexts(t, "a spilled result", page, "the start\n[cut: the first 9 of 90000 bytes]")
}

// One entry can be larger than a page however short its texts are cut.
func TestPeekCutsAnEntryThatIsLargerThanAPage(t *testing.T) {
	t.Parallel()
	const many = 2000
	calls := make([]models.ToolCall, many)
	for i := range calls {
		calls[i] = models.ToolCall{ID: models.ToolCallID(strconv.Itoa(i)), ToolID: "bash", Arguments: fmt.Appendf(nil, `{"n":%d,"q":"%s"}`, i, strings.Repeat(`\"`, 200))}
	}
	huge := strings.Repeat("x", maxPeekBytes)
	for what, event := range map[string]core.Event{
		"many calls":              replied("", calls...),
		"text that JSON escapes":  replied(strings.Repeat("\x01", maxPeekBytes)),
		"a tool of a long name":   replied("", models.ToolCall{ID: "1", ToolID: huge}),
		"a sender of a long name": said("[agent_message from=" + huge + " expect=" + string(contract.SendExpectNotifyOnly) + "]\nhello"),
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			events := numbered(t, said("before"), event, said("after"))
			first := uint64(1)
			page, _ := pageOf(t, events, contract.PeekArgs{After: &first, Limit: 1})
			if len(page.Entries) != 1 || page.Entries[0].Sequence != 2 {
				t.Fatalf("page = %+v, want the entry", page)
			}
			older, _ := pageOf(t, events, contract.PeekArgs{Before: new(page.Before)})
			wantTexts(t, "page before it", older, "before")
			newer, _ := pageOf(t, events, contract.PeekArgs{After: new(page.After)})
			wantTexts(t, "page after it", newer, "after")

			if what != "many calls" {
				return
			}
			entry := page.Entries[0]
			if shown := len(entry.ToolCalls); shown == 0 || shown+entry.ToolCallsOmitted != many || !strings.HasPrefix(entry.ToolCalls[shown-1].Arguments, fmt.Sprintf(`{"n":%d,`, shown-1)) {
				t.Errorf("%d calls shown and %d omitted, want the first of %d", shown, entry.ToolCallsOmitted, many)
			}
		})
	}
}

// Replies with more calls than a page holds give fewer entries, and the cursors
// still lead to every one.
func TestPeekSkipsNothingWhenEntriesDoNotFitAPage(t *testing.T) {
	t.Parallel()
	calls := slices.Repeat([]models.ToolCall{{ID: "c", ToolID: "bash", Arguments: []byte(strings.Repeat("x", 500))}}, 40)
	var all []string
	var events []core.Event
	for i := range 20 {
		all = append(all, fmt.Sprintf("r%d", i))
		events = append(events, replied(all[i], calls...))
	}
	events = numbered(t, events...)
	latest, _ := pageOf(t, events, contract.PeekArgs{Limit: 20})
	if n := len(latest.Entries); n == 0 || n == 20 || !latest.HasOlder || latest.Entries[n-1].Text != "r19" || latest.Entries[0].ToolCallsOmitted != 0 {
		t.Fatalf("latest page = %q, older %v, want the newest that fit, whole", textsOf(latest), latest.HasOlder)
	}
	if got := readForward(t, events, 20); !slices.Equal(got, all) {
		t.Errorf("paging forward read %q, want %q", got, all)
	}
	if got := readBack(t, events, 20); !slices.Equal(got, all) {
		t.Errorf("paging back read %q, want %q", got, all)
	}
}

// A text cut at a number of bytes ends between two characters, for a report as for
// an entry of a page.
func TestALongReportIsCutBetweenTwoCharacters(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("中", maxCallbackBytes)
	if got := trimCallbackBody(long); !utf8.ValidString(got) || !strings.HasPrefix(got, "中") {
		t.Errorf("the report ends in %q", got[maxCallbackBytes-3:])
	}
	for limit, want := range []string{"", "", "", "中", "中"} {
		if got := cutBytes("中中", limit); got != want {
			t.Errorf("cut at %d bytes: %q, want %q", limit, got, want)
		}
	}
}
