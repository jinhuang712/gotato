package harness

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

const (
	peekCaller = "caller"
	peekPeer   = "peer"
	peekGroup  = "group-1"
	// peekShortWait ends a follow that is meant to find nothing.
	peekShortWait = 50 * time.Millisecond
)

// peekRig is a rig whose Sessions a test writes itself, entry by entry, as
// another Instance on the same store does.
type peekRig struct {
	*rig

	records *peekStore
}

// peekStore tells when a stream opens on the peer. A follow opens it after it
// has read the Record it goes on from, so what is written next is new to it.
type peekStore struct {
	*store.MemoryStore

	opened chan struct{}
}

func (s *peekStore) Load(ctx context.Context, id string) (record.Loaded, error) {
	loaded, err := s.MemoryStore.Load(ctx, id)
	if id == peekPeer {
		signalOnce(s.opened)
	}
	return loaded, err
}

func newPeekRig(t *testing.T) *peekRig {
	t.Helper()
	records := &peekStore{MemoryStore: store.NewMemoryStore(), opened: make(chan struct{}, 1)}
	r, _ := newFuncRig(t, func(context.Context, models.ModelRequest) (testkit.Script, error) {
		return testkit.Text("ok"), nil
	}, func(c *testConfig) {
		c.DataDir = ""
		c.Store = store.Store{Records: records, Liveness: records}
		c.StreamPoll = pollEvery
	})
	p := &peekRig{rig: r, records: records}
	p.write(peekCaller, peekGroup)
	return p
}

// peekLog is the log of one Session that a test writes.
type peekLog struct {
	t      *testing.T
	rec    *record.Record
	writer *store.Writer
}

// write creates a Session of group and commits events to it.
func (p *peekRig) write(id, group string, events ...core.Event) *peekLog {
	p.t.Helper()
	meta := map[string]string{contract.SessionWorkspace: "/work"}
	if group != "" {
		meta[contract.SessionCollabGroup] = group
	}
	rec := record.New(record.WithID(id), record.WithMetadata(meta))
	writer, err := store.CreateWriter(context.Background(), p.records, rec, "elsewhere")
	if err != nil {
		p.t.Fatal(err)
	}
	log := &peekLog{t: p.t, rec: rec, writer: writer}
	log.commit(events...)
	return log
}

// commit writes events and returns the number of the last entry.
func (l *peekLog) commit(events ...core.Event) uint64 {
	l.t.Helper()
	for _, event := range events {
		l.rec.Emit(l.t.Context(), event)
	}
	if err := l.writer.Flush(context.Background()); err != nil {
		l.t.Fatal(err)
	}
	return l.rec.Head()
}

func said(text string) core.Event {
	return core.MessageCommitted{Header: core.NewHeader("", "", 0), Source: core.MessageSourcePrompt, Message: models.UserMessage(text)}
}

// saidBy is a message that the Session from sent.
func saidBy(from, words string) core.Event {
	sender := contract.Sender{Kind: contract.SenderAgent, ID: from, Expect: contract.SendExpectNotifyOnly}
	text, metadata := wording.Said{From: &sender, Words: words}.Written("", "")
	message := models.UserMessage(text)
	message.Parts[0].Metadata = metadata
	return core.MessageCommitted{Header: core.NewHeader("", "", 0), Source: core.MessageSourceSteer, Message: message}
}

func replied(text string, calls ...models.ToolCall) core.ReplyEnded {
	message := models.AssistantMessage(text)
	message.ToolCalls = calls
	return core.ReplyEnded{Header: core.NewHeader("", "", 0), Message: message}
}

// rewound takes the Session back to the entry kept. It holds the metadata, as
// every rewind does.
func rewound(kept uint64) core.Event {
	return core.SessionRewound{Header: core.NewHeader("", "", 0), Kept: kept, Metadata: map[string]string{contract.SessionCollabGroup: peekGroup}}
}

// call peeks as the caller, and waits as long as wait for a follow.
func (p *peekRig) call(ctx context.Context, args contract.PeekArgs, wait time.Duration) models.ToolResult {
	p.t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		p.t.Fatal(err)
	}
	return p.h.peek(ctx, models.ToolUse{SessionID: peekCaller, Arguments: raw}, wait)
}

// follow starts a follow of the peer, and returns once it waits for what comes.
func (p *peekRig) follow(ctx context.Context, after *uint64, wait time.Duration) <-chan models.ToolResult {
	p.t.Helper()
	select {
	case <-p.records.opened:
	default:
	}
	done := make(chan models.ToolResult, 1)
	go func() { done <- p.call(ctx, contract.PeekArgs{SessionID: peekPeer, After: after, Follow: true}, wait) }()
	select {
	case <-p.records.opened:
	case result := <-done:
		p.t.Fatalf("the follow did not wait: %+v", result)
	}
	return done
}

// page peeks at the peer, and fails unless it is given a page.
func (p *peekRig) page(args contract.PeekArgs) contract.PeekPage {
	p.t.Helper()
	args.SessionID = peekPeer
	return pageIn(p.t, p.call(p.t.Context(), args, peekShortWait))
}

func pageIn(t *testing.T, result models.ToolResult) contract.PeekPage {
	t.Helper()
	if result.Status != models.ToolResultStatusOK || len(result.Content) != 1 {
		t.Fatalf("peek = %+v, want one page", result)
	}
	var page contract.PeekPage
	if err := json.Unmarshal([]byte(result.Content[0].Text), &page); err != nil {
		t.Fatalf("peek answered no JSON: %v\n%s", err, result.Content[0].Text)
	}
	return page
}

func textsOf(page contract.PeekPage) []string {
	texts := make([]string, len(page.Entries))
	for i, entry := range page.Entries {
		texts[i] = entry.Text
	}
	return texts
}

func wantTexts(t *testing.T, what string, page contract.PeekPage, want ...string) {
	t.Helper()
	if got := textsOf(page); !slices.Equal(got, want) {
		t.Errorf("%s = %q, want %q", what, got, want)
	}
}

func wantRefused(t *testing.T, what string, result models.ToolResult, reason string) {
	t.Helper()
	if result.Status != models.ToolResultStatusFailed || !strings.Contains(result.SafeError, reason) || len(result.Content) != 0 {
		t.Errorf("%s = %+v, want it refused with %q", what, result, reason)
	}
}

// A Record keeps the last 1000 Events in memory; peek reads on past them.
func TestPeekReadsPastTheEventsARecordRetains(t *testing.T) {
	t.Parallel()
	p := newPeekRig(t)
	log := p.write(peekPeer, peekGroup, said("the very first"))
	filler := make([]core.Event, 1200)
	for i := range filler {
		filler[i] = core.TurnStarted{Header: core.NewHeader("", "", 0)}
	}
	log.commit(filler...)
	log.commit(said("the last"))

	wantTexts(t, "all of a long Session", p.page(contract.PeekArgs{}), "the very first", "the last")
	start := uint64(0)
	wantTexts(t, "its start", p.page(contract.PeekArgs{After: &start, Limit: 1}), "the very first")
}

func TestPeekRefusesWhatItMayNotRead(t *testing.T) {
	t.Parallel()
	p := newPeekRig(t)
	last := p.write(peekPeer, peekGroup).commit(said("peer-content"))
	zero, older, newer, past := uint64(0), uint64(2), uint64(3), last+1
	p.write("outsider", "group-2", said("outsider-content"))
	p.write("alone", "", said("alone-content"))
	for what, c := range map[string]struct {
		args   contract.PeekArgs
		reason string
	}{
		"no session":        {contract.PeekArgs{}, "session_id is required"},
		"itself":            {contract.PeekArgs{SessionID: peekCaller}, "same session"},
		"another group":     {contract.PeekArgs{SessionID: "outsider"}, "same collaboration group"},
		"no group":          {contract.PeekArgs{SessionID: "alone"}, "same collaboration group"},
		"a missing session": {contract.PeekArgs{SessionID: "nobody"}, "does not exist"},
		"two cursors":       {contract.PeekArgs{SessionID: peekPeer, Before: &newer, After: &older}, "before or after, not both"},
		"before and follow": {contract.PeekArgs{SessionID: peekPeer, Before: &newer, Follow: true}, "follow"},
		"before the start":  {contract.PeekArgs{SessionID: peekPeer, Before: &zero}, "before must be"},
		"past the end":      {contract.PeekArgs{SessionID: peekPeer, After: &past}, "past the end"},
		"a limit too high":  {contract.PeekArgs{SessionID: peekPeer, Limit: contract.PeekMaxLimit + 1}, "limit must be"},
		"a negative limit":  {contract.PeekArgs{SessionID: peekPeer, Limit: -1}, "limit must be"},
	} {
		wantRefused(t, what, p.call(t.Context(), c.args, peekShortWait), c.reason)
	}
	bad := p.h.peek(t.Context(), models.ToolUse{SessionID: peekCaller, Arguments: json.RawMessage(`{"session_id":7}`)}, 0)
	wantRefused(t, "bad arguments", bad, "Invalid peek arguments")
	// A caller with no group shares it with nobody, not even another without one.
	p.write("loner", "")
	alone := p.h.peek(t.Context(), models.ToolUse{SessionID: "loner", Arguments: json.RawMessage(`{"session_id":"alone"}`)}, 0)
	wantRefused(t, "a caller with no group", alone, "same collaboration group")
}

// The harness has cached the facts of a Session that another Daemon then
// deleted, and a Session of another group took its ID. Peek goes by the Record.
func TestPeekChecksTheGroupOfTheRecordItReads(t *testing.T) {
	t.Parallel()
	replace := func(t *testing.T, before, now string) *peekRig {
		t.Helper()
		p := newPeekRig(t)
		p.write(peekPeer, before)
		known := p.h.authorizeSend(t.Context(), peekCaller, peekPeer)
		if err := p.records.Delete(t.Context(), peekPeer); err != nil {
			t.Fatal(err)
		}
		p.write(peekPeer, now, said("of "+now))
		if still := p.h.authorizeSend(t.Context(), peekCaller, peekPeer); still != known {
			t.Fatalf("the cached facts say %q after %q, so this test shows nothing", still, known)
		}
		return p
	}
	t.Run("out of the group", func(t *testing.T) {
		t.Parallel()
		p := replace(t, peekGroup, "group-2")
		wantRefused(t, "a peer replaced", p.call(t.Context(), contract.PeekArgs{SessionID: peekPeer}, 0), "same collaboration group")
	})
	t.Run("into the group", func(t *testing.T) {
		t.Parallel()
		wantTexts(t, "a peer replaced", replace(t, "group-2", peekGroup).page(contract.PeekArgs{}), "of "+peekGroup)
	})
}

func TestPeekLeavesThePeerAsItWas(t *testing.T) {
	t.Parallel()
	p := newPeekRig(t)
	head := p.write(peekPeer, peekGroup).commit(said("hello"))
	p.h.stopByPerson(t, peekPeer)
	for p.h.sessions.takeActivity(peekPeer) {
	}

	wantTexts(t, "a stopped peer at its activity limit", p.page(contract.PeekArgs{}), "hello")
	if page := p.page(contract.PeekArgs{Follow: true}); len(page.Entries) != 0 {
		t.Errorf("follow of a stopped peer = %+v, want nothing", page)
	}
	doc, err := p.h.Runner().Record(t.Context(), peekPeer)
	if err != nil || doc.Seq != head {
		t.Errorf("head after peeks = %d (%v), want %d", doc.Seq, err, head)
	}
	if !p.h.personStopped(t, peekPeer) || p.h.isRunning(peekPeer) || p.h.Runner().ActiveRuns() != 0 {
		t.Error("a peek woke the peer")
	}
	if spec := p.h.peekTool().Spec(); spec.Effect != models.ToolEffectRead || spec.Sequential {
		t.Errorf("spec = %+v, want a read that runs beside others", spec)
	}
}

func TestPeekFollowWaitsForSomethingNew(t *testing.T) {
	t.Parallel()
	p := newPeekRig(t)
	log := p.write(peekPeer, peekGroup, said("old"))

	// Entries nobody is shown do not end the wait: the page would be empty.
	followed := p.follow(t.Context(), nil, testkit.HangLimit)
	log.commit(core.TurnStarted{Header: core.NewHeader("", "", 0)}, core.ReplyPartKept{Header: core.NewHeader("", "", 0), MessageID: "m", Text: "stream"})
	log.commit(replied("new"))
	page := pageIn(t, <-followed)
	wantTexts(t, "follow from the head", page, "new")

	// A rewind shows nothing new; the message after it does.
	page = p.page(contract.PeekArgs{})
	followed = p.follow(t.Context(), new(page.After), testkit.HangLimit)
	log.commit(rewound(page.Entries[0].Sequence))
	log.commit(said("another way"))
	wantTexts(t, "follow across a rewind", pageIn(t, <-followed), "another way")
}

// What came between two calls is given at once, oldest first.
func TestPeekFollowOpensNoStreamWhenThereIsSomethingNew(t *testing.T) {
	t.Parallel()
	p := newPeekRig(t)
	log := p.write(peekPeer, peekGroup)
	seen := log.commit(said("seen"))
	log.commit(said("next 1"), said("next 2"))
	page := pageIn(t, p.call(t.Context(), contract.PeekArgs{SessionID: peekPeer, After: new(seen), Follow: true, Limit: 1}, testkit.HangLimit))
	wantTexts(t, "follow after a cursor", page, "next 1")
	if !page.HasNewer || len(p.records.opened) != 0 {
		t.Errorf("page = %+v, streams opened = %d, want newer entries and no stream", page, len(p.records.opened))
	}
}

func TestPeekFollowEndsEmptyWithACursorToGoOnFrom(t *testing.T) {
	t.Parallel()
	p := newPeekRig(t)
	log := p.write(peekPeer, peekGroup)

	// A peer that has said nothing yet still gives a cursor that misses nothing.
	page := p.page(contract.PeekArgs{Follow: true})
	if page.Entries == nil || len(page.Entries) != 0 || page.HasNewer || page.HasOlder {
		t.Fatalf("follow of a silent peer = %+v, want an empty page", page)
	}
	log.commit(said("one"))
	page = p.page(contract.PeekArgs{After: new(page.After), Follow: true})
	wantTexts(t, "follow from the first cursor", page, "one")

	empty := p.page(contract.PeekArgs{Follow: true})
	if len(empty.Entries) != 0 || empty.After != page.After {
		t.Fatalf("follow with nothing new = %+v, want after %d", empty, page.After)
	}
	log.commit(said("two"))
	wantTexts(t, "follow from the cursor of an empty page", p.page(contract.PeekArgs{After: new(empty.After), Follow: true}), "two")
}

func TestPeekFollowEndsWithItsCallerAndWithADrain(t *testing.T) {
	t.Parallel()
	p := newPeekRig(t)
	p.write(peekPeer, peekGroup, said("hello"))

	// Either follow would wait an hour for an entry.
	ctx, cancel := context.WithCancel(t.Context())
	followed := p.follow(ctx, nil, time.Hour)
	cancel()
	if result := <-followed; result.Status != models.ToolResultStatusCanceled {
		t.Errorf("canceled follow = %+v", result)
	}
	followed = p.follow(t.Context(), nil, time.Hour)
	p.h.beginDrain()
	if page := pageIn(t, <-followed); len(page.Entries) != 0 || page.After == 0 {
		t.Errorf("follow ended by a drain = %+v, want an empty page with a cursor", page)
	}
}

// The peer is deleted while it is followed, and another Session takes its ID.
func TestPeekFollowNeverReadsTheSessionThatReplacedThePeer(t *testing.T) {
	t.Parallel()
	for _, group := range []string{peekGroup, "group-2"} {
		t.Run(group, func(t *testing.T) {
			t.Parallel()
			p := newPeekRig(t)
			p.write(peekPeer, peekGroup, said("hello"))
			followed := p.follow(t.Context(), nil, testkit.HangLimit)
			if err := p.records.Delete(t.Context(), peekPeer); err != nil {
				t.Fatal(err)
			}
			p.write(peekPeer, group, said("replaced 1"), said("replaced 2"), said("replaced 3"))
			wantRefused(t, "follow of a replaced peer", <-followed, "was replaced")
		})
	}
}

// The peer is replaced after its Record was read and before its stream opens,
// by a longer one, so that only the epoch tells the two apart.
func TestPeekReadsOnFromTheRecordItCheckedAlone(t *testing.T) {
	t.Parallel()
	p := newPeekRig(t)
	filler := make([]core.Event, 1200)
	for i := range filler {
		filler[i] = core.TurnStarted{Header: core.NewHeader("", "", 0)}
	}
	p.write(peekPeer, peekGroup, said("hello")).commit(filler...)
	log, err := p.h.readPeerLog(t.Context(), peekPeer, peekGroup)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.records.Delete(t.Context(), peekPeer); err != nil {
		t.Fatal(err)
	}
	longer := slices.Concat(filler, []core.Event{said("nor this")})
	p.write(peekPeer, "group-2", said("not for the caller")).commit(longer...)

	head := log.view.head()
	if err := p.h.awaitPeer(t.Context(), log, head, testkit.HangLimit); !errors.Is(err, host.ErrCannotResume) || log.view.head() != head {
		t.Errorf("follow = %v at %d, want ErrCannotResume at %d", err, log.view.head(), head)
	}
	if events, err := p.h.eventsBefore(t.Context(), peekPeer, log.epoch, head); !errors.Is(err, host.ErrCannotResume) {
		t.Errorf("read back = %d events, %v, want ErrCannotResume", len(events), err)
	}
}

// The model of a Session spawns a peer and reads it with peek.
func TestPeekReadsASpawnedPeerFromARun(t *testing.T) {
	t.Parallel()
	r, _ := newFuncRig(t, func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		user, results := testkit.UserText(req), testkit.ToolResults(req)
		switch {
		case strings.Contains(user, "peer-task"):
			return testkit.Text("peer-answer"), nil
		case len(results) == 0:
			return testkit.ToolCalls(spawnOf(t, "sp", contract.SpawnArgs{Prompt: "peer-task"})), nil
		case len(results) == 1:
			id, _, _ := strings.Cut(strings.TrimPrefix(results[0], "[spawn session="), "]")
			raw, err := json.Marshal(contract.PeekArgs{SessionID: id, Limit: 1})
			return testkit.ToolCalls(models.ToolCall{ID: "pk", ToolID: contract.ToolPeek, Arguments: raw}), err
		}
		return testkit.Text("done"), nil
	}, nil)
	caller := r.create(t.TempDir())
	if status, code := r.prompt(caller.ID, contract.Prompt{Text: "start"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	testkit.Eventually(t, "the run ended", func() bool { return r.runsEnded(caller.ID, core.RunStatusCompleted) == 1 })
	result, text := r.findToolResult(caller.ID, "pk")
	if result == nil || result.Status != models.ToolResultStatusOK {
		t.Fatalf("peek = %+v %q", result, text)
	}
	var page contract.PeekPage
	if err := json.Unmarshal([]byte(text), &page); err != nil {
		t.Fatal(err)
	}
	wantTexts(t, "the peer", page, "peer-answer")
}
