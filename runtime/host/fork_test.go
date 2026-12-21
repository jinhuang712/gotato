package host_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/core/ref"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// clone forks the rig's Session to before the user Message with a text, with
// the history copied, and goes on in the new Session.
func (r *rewindRig) clone(text string) {
	r.t.Helper()
	child, err := r.runner.Fork(context.Background(), host.ForkRequest{SessionID: r.id, Before: r.message(text), Clone: true})
	if err != nil {
		r.t.Fatalf("clone before %q: %v", text, err)
	}
	r.id = child.ID
}

// remove deletes a Session.
func (r *rewindRig) remove(id string) {
	r.t.Helper()
	if err := r.runner.DeleteSession(context.Background(), id); err != nil {
		r.t.Fatal(err)
	}
}

// Either kind of fork from before a Message sends the model what the Session
// sent then, also when a compaction has closed the Message since, and leaves
// the Session it was forked from as it is.
func TestAForkFromBeforeAMessageSendsWhatWasSentThen(t *testing.T) {
	t.Parallel()
	for name, cloned := range map[string]bool{"by reference": false, "cloned": true} {
		t.Run(name, func(t *testing.T) {
			rig := newRewindRig(t, nil)
			rig.say("one", "two", "three")
			rig.compact()
			rig.say("four", "five", "six")
			rig.compact()
			parent, five := rig.id, rig.message("five")
			before := texts(viewOf(t, rig.st, parent).Messages())

			child, err := rig.runner.Fork(context.Background(), host.ForkRequest{SessionID: parent, Before: five, Clone: cloned})
			if err != nil {
				t.Fatal(err)
			}
			rig.id = child.ID
			rig.say("five")

			sent := rig.firstRequests("five")
			if len(sent) != 2 || sent[0] != sent[1] {
				t.Fatalf("the Session sent\n%s\nand the fork\n%s", sent[0], sent[len(sent)-1])
			}
			if got := texts(viewOf(t, rig.st, parent).Messages()); !equal(got, before) {
				t.Errorf("the Session that was forked holds %q, want %q", got, before)
			}
		})
	}
}

// A clone shares nothing with the Session it was made from: once that one is
// deleted, it still reads back its Segments and its large results, and goes
// back to a Message from before the clone.
func TestACloneOutlivesTheSessionItWasMadeFrom(t *testing.T) {
	t.Parallel()
	look, err := models.NewFuncTool("look", "looks", func(context.Context, struct{}) (string, error) {
		return "a look" + strings.Repeat(" more", compaction.DefaultPageBytes), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rig := newRewindRigWith(t, noWarm, look)
	rig.say("one", "two")
	rig.compact()
	rig.say("three", "four")
	parent := rig.id
	rig.clone("four")
	rig.remove(parent)

	originals := compaction.OriginalsOf(viewOf(t, rig.st, rig.id), rig.st.Records)
	messages, complete, err := originals.Segment(context.Background(), 1)
	if err != nil || !complete || !slices.Equal(userTexts(messages), []string{"one", "two"}) {
		t.Errorf("segment 1 reads back %q, complete %v, %v", userTexts(messages), complete, err)
	}
	for _, call := range []string{"call-one", "call-three"} {
		message, err := originals.Ref(context.Background(), ref.Result(call))
		if err != nil {
			t.Errorf("read %s: %v", call, err)
			continue
		}
		if got := models.TextOf(message); !strings.HasPrefix(got, "a look more") {
			t.Errorf("%s reads back %.20q", call, got)
		}
	}
	rig.say("four again")
	rig.back("two")
	rig.say("two again")
	if got := userTexts(viewOf(t, rig.st, rig.id).Messages()); !slices.Equal(got, []string{"one", "two again"}) {
		t.Errorf("after going back the clone holds %q", got)
	}
}

// A clone is a Session of its own from its first write: its Events name it, its
// Record has an epoch of its own, it says where it was forked, and it keeps the
// cache key, also when it is cloned in turn. Of the Events that were copied,
// only its creation is published.
func TestACloneIsASessionOfItsOwn(t *testing.T) {
	t.Parallel()
	rig := newRewindRig(t, nil)
	rig.say("one", "two")
	parent := rig.id
	ctx := t.Context()
	sub, err := rig.runner.SubscribeInstance(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sub.Close() }()
	published := testkit.RecordSubscription(sub)
	rig.clone("two")
	child := rig.id

	of := func(id string) (rec *record.Record, events []core.Event) {
		events, err := rig.runner.Events(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return viewOf(t, rig.st, id), events
	}
	was, _ := of(parent)
	is, events := of(child)
	for i, event := range events {
		if head := event.Head(); string(head.SessionID) != child || head.Number != uint64(i+1) {
			t.Fatalf("Event %d (%s) names Session %q and number %d", i+1, event.Kind(), head.SessionID, head.Number)
		}
	}
	info := is.Info()
	if is.RecordEpoch() == was.RecordEpoch() || info.ParentID != parent || !info.CreatedAt.After(was.Info().CreatedAt) {
		t.Errorf("the clone is %+v with the epoch %q, of %+v with %q", info, is.RecordEpoch(), was.Info(), was.RecordEpoch())
	}
	if _, busy := is.Holder(); busy {
		t.Error("the clone is busy before its first Run")
	}
	rig.say("two again")
	waitFor(t, func() bool { return slices.Contains(published.Kinds(), core.EventKindRunEnded) })
	if n := count(published.Kinds(), core.EventKindSessionCreated); n != 1 {
		t.Errorf("%d session_created Events were published, want 1", n)
	}
	if n := count(published.Kinds(), core.EventKindRunStarted); n != 1 {
		t.Errorf("%d run_started Events were published, want the clone's own", n)
	}
	rig.clone("one")
	rig.say("one again")
	keys := map[string]bool{}
	for _, request := range rig.model.Requests() {
		keys[request.CacheKey] = true
	}
	if len(keys) != 1 {
		t.Errorf("the requests had %d cache keys, want one", len(keys))
	}
}

// A clone takes what the caller sets of its metadata, and the notices that
// waited then, without those of the kinds the caller names.
func TestACloneTakesTheMetadataAndTheNoticesGiven(t *testing.T) {
	t.Parallel()
	rig := newRewindRig(t, nil)
	ctx := context.Background()
	rig.say("one")
	for _, kind := range []string{"news", "weather"} {
		if _, err := rig.runner.Notice(ctx, host.NoticeRequest{SessionID: rig.id, Kind: kind, Text: kind + " then"}); err != nil {
			t.Fatal(err)
		}
	}
	rig.say("two")
	request := host.ForkRequest{SessionID: rig.id, NewID: "mine", Before: rig.message("two"), Clone: true,
		DropNotices: []string{"weather"}, Metadata: map[string]string{"title": "a fork"}}
	child, err := rig.runner.Fork(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	rig.id = child.ID
	if waiting := rig.waiting(); child.ID != "mine" || child.Metadata["title"] != "a fork" || !slices.Equal(waiting, []string{"news then"}) {
		t.Errorf("the clone is %+v with the notices %q", child, waiting)
	}
	if _, err := rig.runner.Fork(ctx, request); !errors.Is(err, host.ErrSessionExists) {
		t.Errorf("a clone under a taken ID = %v", err)
	}
	request.NewID, request.Metadata = "", map[string]string{host.ReservedPrefix + "agent": "other"}
	if _, err := rig.runner.Fork(ctx, request); !models.IsCode(err, models.CodeInvalidArgument) {
		t.Errorf("a fork with a reserved key = %v", err)
	}
}

// While a Run goes, a Session is cloned from before a Message and not as it
// stands. A Message that started no Run is refused.
func TestACloneWhileARunGoes(t *testing.T) {
	t.Parallel()
	st := memStore()
	model := newStagedModel(false, "first reply", "second reply")
	runner := messageRunner(t, st, "a", "", model)
	ctx := context.Background()
	created, err := runner.CreateSession(ctx, host.CreateSessionRequest{})
	if err != nil {
		t.Fatal(err)
	}
	first := startRun(t, runner, created.ID, "one")
	waitCall(t, model, 0)
	close(model.release[0])
	settled(t, first)
	second := startRun(t, runner, created.ID, "two")
	waitCall(t, model, 1)

	var two models.MessageID
	for _, message := range viewOf(t, st, created.ID).Messages() {
		if models.TextOf(message) == "two" {
			two = message.ID
		}
	}
	if _, err := runner.Fork(ctx, host.ForkRequest{SessionID: created.ID, Clone: true}); !models.IsCode(err, models.CodeBusy) {
		t.Errorf("a clone in the middle of a Run = %v, want busy", err)
	}
	if _, err := runner.Fork(ctx, host.ForkRequest{SessionID: created.ID, Before: "no-such-message", Clone: true}); !models.IsCode(err, models.CodeInvalidArgument) {
		t.Errorf("a clone before no Message = %v, want invalid_argument", err)
	}
	child, err := runner.Fork(ctx, host.ForkRequest{SessionID: created.ID, Before: two, Clone: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(texts(viewOf(t, st, child.ID).Messages())); !strings.Contains(got, "first reply") || strings.Contains(got, "two") {
		t.Errorf("the clone holds %s", got)
	}
	events, err := runner.Events(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	liveSeq := eventNumber(t, events, func(e core.Event) bool {
		mc, ok := e.(core.MessageCommitted)
		return ok && mc.Message.ID == two
	})
	midLive, err := runner.Fork(ctx, host.ForkRequest{SessionID: created.ID, At: liveSeq, Clone: true})
	if err != nil {
		t.Fatalf("fork at live entry %d: %v", liveSeq, err)
	}
	if got := fmt.Sprint(texts(viewOf(t, st, midLive.ID).Messages())); !strings.Contains(got, "first reply") || !strings.Contains(got, "two") {
		t.Errorf("the mid-live clone holds %s", got)
	}
	close(model.release[1])
	settled(t, second)
}

// prunedStore is a Store whose team removed the log entries of its Records.
type prunedStore struct{ parts }

func (s prunedStore) Log(ctx context.Context, id string, after uint64, limit int) ([]record.Entry, error) {
	entries, err := s.parts.Log(ctx, id, after, limit)
	return slices.DeleteFunc(entries, func(e record.Entry) bool { return e.Layer == record.LayerLog }), err
}

// A Session with Entries removed is forked by reference and not cloned, since
// the copy would pass for the whole history.
func TestASessionWithAPrunedLogIsNotCloned(t *testing.T) {
	t.Parallel()
	rig := newRewindRig(t, func(cfg *host.Config) { cfg.Store = asStore(prunedStore{partsOf(cfg.Store)}) })
	rig.say("one", "two")
	if _, err := rig.runner.Fork(context.Background(), host.ForkRequest{SessionID: rig.id}); err != nil {
		t.Errorf("a fork of a pruned Session = %v", err)
	}
	if _, err := rig.runner.Fork(context.Background(), host.ForkRequest{SessionID: rig.id, Clone: true}); !models.IsCode(err, models.CodeInvalidState) {
		t.Errorf("a clone of a pruned Session = %v, want invalid_state", err)
	}
}

func eventNumber(t *testing.T, events []core.Event, match func(core.Event) bool) uint64 {
	t.Helper()
	for _, e := range events {
		if match(e) {
			return e.Head().Number
		}
	}
	t.Fatal("matching event not found")
	return 0
}

// A clone cut at an Entry in the middle of a Run settles that Run as
// interrupted, starts idle, keeps the parent's cache key, and can continue with
// a new Run while leaving the parent untouched.
func TestAForkAtMidRunAfterToolResultSettlesAndContinues(t *testing.T) {
	t.Parallel()
	rig := newRewindRig(t, noWarm)
	rig.say("first")
	ctx := context.Background()
	events, err := rig.runner.Events(ctx, rig.id)
	if err != nil {
		t.Fatal(err)
	}
	toolResultSeq := eventNumber(t, events, func(e core.Event) bool {
		return e.Kind() == core.EventKindToolResultCommitted
	})
	child, err := rig.runner.Fork(ctx, host.ForkRequest{SessionID: rig.id, At: toolResultSeq, Clone: true})
	if err != nil {
		t.Fatalf("fork at %d: %v", toolResultSeq, err)
	}
	rec := viewOf(t, rig.st, child.ID)
	if _, busy := rec.Holder(); busy {
		t.Error("the mid-Run clone is busy before its next Run")
	}
	if runs := rec.Runs(); len(runs) != 1 || runs[0].Status != core.RunStatusFailed || runs[0].Error != "interrupted" {
		t.Fatalf("mid-Run clone runs = %+v, want one interrupted run", runs)
	}
	if got := texts(rec.Messages()); len(got) != 3 || got[0] != "user:first" || got[2] != "tool_result:a result" {
		t.Fatalf("mid-Run clone messages = %q, want user + call + tool result", got)
	}
	parentCache := rig.model.Requests()[0].CacheKey
	rig.id = child.ID
	rig.say("redirect")
	req := rig.model.Requests()[len(rig.model.Requests())-2]
	if req.CacheKey != parentCache {
		t.Errorf("fork cache key = %q, want parent's %q", req.CacheKey, parentCache)
	}
	if got := texts(req.Messages); len(got) != 4 || got[0] != "user:first" || got[2] != "tool_result:a result" || got[3] != "user:redirect" {
		t.Fatalf("fork next request messages = %q", got)
	}
}

// A clone cut at a reply with unanswered tool calls commits fork-specific
// repair results durably, and reload repair scopes started calls to their
// originating assistant message even when CallIDs repeat across turns.
func TestAForkAtUnansweredToolCallsRepairsOnLoad(t *testing.T) {
	t.Parallel()
	rig := newRewindRig(t, noWarm)
	rig.say("first")
	ctx := context.Background()
	events, err := rig.runner.Events(ctx, rig.id)
	if err != nil {
		t.Fatal(err)
	}
	toolStartedSeq := eventNumber(t, events, func(e core.Event) bool {
		return e.Kind() == core.EventKindToolStarted
	})
	for _, cloned := range []bool{true, false} {
		child, err := rig.runner.Fork(ctx, host.ForkRequest{SessionID: rig.id, At: toolStartedSeq, Clone: cloned})
		if err != nil {
			t.Fatalf("fork(clone=%v) at %d: %v", cloned, toolStartedSeq, err)
		}
		msgs := viewOf(t, rig.st, child.ID).Messages()
		if len(msgs) != 3 || msgs[2].Role != models.RoleToolResult || msgs[2].ToolResult == nil || !msgs[2].ToolResult.Executed || !strings.Contains(models.TextOf(msgs[2]), "when the Session was forked") {
			t.Fatalf("fork(clone=%v) repaired messages = %+v", cloned, msgs)
		}
	}
}

// Cutting at ToolResultCommitted keeps companion ToolLoaded entries, cutting at
// ReplyCutOff keeps its reply_cut_off notice, and cutting at Entry 1 of a
// compacted by-reference fork keeps its inherited SegmentClosed entries.
func TestAForkAtKeepsAtomicCompanionEntries(t *testing.T) {
	t.Parallel()
	rig := newRewindRig(t, noWarm)
	ctx := context.Background()
	created, err := rig.runner.CreateSession(ctx, host.CreateSessionRequest{})
	if err != nil {
		t.Fatal(err)
	}
	writer, err := store.OpenWriter(ctx, rig.st.Records, created.ID, "other")
	if err != nil {
		t.Fatal(err)
	}
	h := core.NewHeader(models.SessionID(created.ID), "run-c", 1)
	cutMsg := models.Message{ID: "a-cut", RunID: "run-c", Role: models.RoleAssistant, StopReason: models.StopReasonCutOff, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "half"}}}
	cutNotice := models.Message{ID: "n-cut", RunID: "run-c", Role: models.RoleNotice, Notice: &models.NoticeInfo{Kind: core.NoticeReplyCutOff, Source: models.NoticeSourceGotato}, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "The reply above was cut off here."}}}
	resMsg := models.Message{ID: "tr1", RunID: "run-c", Role: models.RoleToolResult, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "Loaded files.read"}}, ToolResult: &models.ToolResult{CallID: "c1", Status: models.ToolResultStatusOK}}
	written, err := writer.Write(ctx, []core.Event{
		core.RunStarted{Header: h},
		core.MessageCommitted{Header: h, Message: models.Message{ID: "u1", RunID: "run-c", Role: models.RoleUser, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "find"}}}, Source: core.MessageSourcePrompt},
		core.ReplyEnded{Header: h, Message: models.Message{ID: "a1", RunID: "run-c", Role: models.RoleAssistant, ToolCalls: []models.ToolCall{{ID: "c1", ToolID: "search_tools"}}}},
		core.ToolResultCommitted{Header: h, Message: resMsg, CallID: "c1", Status: models.ToolResultStatusOK},
		core.ToolLoaded{Header: h, ToolID: "files.read", Why: core.ToolLoadedWhyNames},
		core.ReplyCutOff{Header: h, Message: cutMsg, Cause: models.CodeModelFailure},
	})
	if err != nil {
		t.Fatal(err)
	}
	cutSeq := written[len(written)-1].Head().Number
	cutNotice.Notice.CausedBy = cutSeq
	if _, err := writer.Write(ctx, []core.Event{
		core.NoticeCommitted{Header: h, Message: cutNotice},
		core.RunEnded{Header: h, Status: core.RunStatusFailed, Cause: models.CodeModelFailure},
	}); err != nil {
		t.Fatal(err)
	}
	if err := writer.Release(ctx); err != nil {
		t.Fatal(err)
	}

	toolResSeq := written[3].Head().Number
	atTool, err := rig.runner.Fork(ctx, host.ForkRequest{SessionID: created.ID, At: toolResSeq, Clone: true})
	if err != nil {
		t.Fatalf("fork at tool result: %v", err)
	}
	if loaded := viewOf(t, rig.st, atTool.ID).LoadedTools(); !slices.Equal(loaded, []string{"files.read"}) {
		t.Fatalf("fork at tool result loaded tools = %v, want [files.read]", loaded)
	}

	atCut, err := rig.runner.Fork(ctx, host.ForkRequest{SessionID: created.ID, At: cutSeq, Clone: true})
	if err != nil {
		t.Fatalf("fork at reply_cut_off: %v", err)
	}
	msgs := viewOf(t, rig.st, atCut.ID).Messages()
	last := msgs[len(msgs)-1]
	if last.Role != models.RoleNotice || last.Notice == nil || last.Notice.Kind != core.NoticeReplyCutOff {
		t.Fatalf("fork at reply_cut_off missing cut-off notice: %+v", msgs)
	}

	// Compacted by-reference fork cut at Entry 1 must include inherited SegmentClosed entries.
	rig.say("one", "two")
	rig.compact()
	byRef, err := rig.runner.Fork(ctx, host.ForkRequest{SessionID: rig.id})
	if err != nil {
		t.Fatal(err)
	}
	atOne, err := rig.runner.Fork(ctx, host.ForkRequest{SessionID: byRef.ID, At: 1, Clone: true})
	if err != nil {
		t.Fatalf("fork compacted by-ref at entry 1: %v", err)
	}
	if segs := viewOf(t, rig.st, atOne.ID).Segments(); len(segs) == 0 {
		t.Fatal("fork compacted by-ref at entry 1 lost inherited segments")
	}
}

// Reusing a synthetic CallID in a later turn does not mutate an earlier
// unanswered tool call's repaired Executed state on reload.
func TestRepeatedCallIDDoesNotFlipEarlierUnstartedRepair(t *testing.T) {
	t.Parallel()
	rig := newRewindRig(t, noWarm)
	ctx := context.Background()
	created, err := rig.runner.CreateSession(ctx, host.CreateSessionRequest{})
	if err != nil {
		t.Fatal(err)
	}
	writer, err := store.OpenWriter(ctx, rig.st.Records, created.ID, "other")
	if err != nil {
		t.Fatal(err)
	}
	h1 := core.NewHeader(models.SessionID(created.ID), "run-1", 1)
	h2 := core.NewHeader(models.SessionID(created.ID), "run-2", 1)
	if _, err := writer.Write(ctx, []core.Event{
		core.RunStarted{Header: h1},
		core.MessageCommitted{Header: h1, Message: models.Message{ID: "u1", RunID: "run-1", Role: models.RoleUser, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "one"}}}, Source: core.MessageSourcePrompt},
		core.ReplyEnded{Header: h1, Message: models.Message{ID: "a1", RunID: "run-1", Role: models.RoleAssistant, ToolCalls: []models.ToolCall{{ID: "call_1", ToolID: "look"}}}},
		core.RunEnded{Header: h1, Status: core.RunStatusFailed, Cause: "interrupted"},
		core.RunStarted{Header: h2},
		core.MessageCommitted{Header: h2, Message: models.Message{ID: "u2", RunID: "run-2", Role: models.RoleUser, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "two"}}}, Source: core.MessageSourcePrompt},
		core.ReplyEnded{Header: h2, Message: models.Message{ID: "a2", RunID: "run-2", Role: models.RoleAssistant, ToolCalls: []models.ToolCall{{ID: "call_1", ToolID: "look"}}}},
		core.ToolStarted{Header: h2, CallID: "call_1", ToolID: "look"},
		core.ToolResultCommitted{Header: h2, Message: models.Message{ID: "tr2", RunID: "run-2", Role: models.RoleToolResult, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "ok"}}, ToolResult: &models.ToolResult{CallID: "call_1", Status: models.ToolResultStatusOK}}, CallID: "call_1", Status: models.ToolResultStatusOK},
		core.RunEnded{Header: h2, Status: core.RunStatusCompleted},
	}); err != nil {
		t.Fatal(err)
	}
	if err := writer.Release(ctx); err != nil {
		t.Fatal(err)
	}
	msgs := viewOf(t, rig.st, created.ID).Messages()
	if len(msgs) < 3 || msgs[2].ToolResult == nil || msgs[2].ToolResult.Executed {
		t.Fatalf("first unstarted call flipped to Executed=true: %+v", msgs)
	}
}

// A clone cut at an Entry after a Run settled adds no interrupted RunEnded and
// validates cut-point arguments.
func TestAForkAtIdleBoundaryAndValidation(t *testing.T) {
	t.Parallel()
	rig := newRewindRig(t, noWarm)
	rig.say("one", "two")
	ctx := context.Background()
	events, err := rig.runner.Events(ctx, rig.id)
	if err != nil {
		t.Fatal(err)
	}
	firstRunEnd := eventNumber(t, events, func(e core.Event) bool {
		return e.Kind() == core.EventKindRunEnded
	})
	child, err := rig.runner.Fork(ctx, host.ForkRequest{SessionID: rig.id, At: firstRunEnd, Clone: true})
	if err != nil {
		t.Fatalf("fork at idle %d: %v", firstRunEnd, err)
	}
	rec := viewOf(t, rig.st, child.ID)
	if runs := rec.Runs(); len(runs) != 1 || runs[0].Status != core.RunStatusCompleted {
		t.Fatalf("idle fork runs = %+v, want 1 completed run", runs)
	}
	if got := userTexts(rec.Messages()); !slices.Equal(got, []string{"one"}) {
		t.Fatalf("idle fork user texts = %q, want [one]", got)
	}
	empty, err := rig.runner.Fork(ctx, host.ForkRequest{SessionID: rig.id, At: 1, Clone: true})
	if err != nil {
		t.Fatalf("fork at 1: %v", err)
	}
	if got := viewOf(t, rig.st, empty.ID).Len(); got != 0 {
		t.Fatalf("fork at 1 messages = %d, want 0", got)
	}
	if _, err := rig.runner.Fork(ctx, host.ForkRequest{SessionID: rig.id, Before: rig.message("two"), At: firstRunEnd, Clone: true}); !models.IsCode(err, models.CodeInvalidArgument) {
		t.Errorf("fork with Before and At = %v, want invalid_argument", err)
	}
	head := events[len(events)-1].Head().Number
	if _, err := rig.runner.Fork(ctx, host.ForkRequest{SessionID: rig.id, At: head + 1, Clone: true}); !models.IsCode(err, models.CodeInvalidArgument) {
		t.Errorf("fork past head = %v, want invalid_argument", err)
	}
}

// A clone cut at a ReplyPartKept stores the partial reply as a Cut-off reply
// with its notice and settles the open Run as interrupted.
func TestAForkAtPartialReplyStoresCutOffAndNotice(t *testing.T) {
	t.Parallel()
	rig := newRewindRig(t, noWarm)
	ctx := context.Background()
	created, err := rig.runner.CreateSession(ctx, host.CreateSessionRequest{})
	if err != nil {
		t.Fatal(err)
	}
	writer, err := store.OpenWriter(ctx, rig.st.Records, created.ID, "other")
	if err != nil {
		t.Fatal(err)
	}
	h := core.NewHeader(models.SessionID(created.ID), "run-part", 1)
	if _, err := writer.Write(ctx, []core.Event{
		core.RunStarted{Header: h},
		core.MessageCommitted{Header: h, Message: models.Message{ID: "u1", RunID: "run-part", Role: models.RoleUser, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "draft"}}}, Source: core.MessageSourcePrompt},
		core.ReplyPartKept{Header: h, MessageID: "a1", Text: "partial answer"},
	}); err != nil {
		t.Fatal(err)
	}
	head := writer.Record().Head()
	child, err := rig.runner.Fork(ctx, host.ForkRequest{SessionID: created.ID, At: head, Clone: true})
	if err != nil {
		t.Fatalf("fork at partial reply %d: %v", head, err)
	}
	msgs := viewOf(t, rig.st, child.ID).Messages()
	if len(msgs) != 3 || msgs[1].StopReason != models.StopReasonCutOff || models.TextOf(msgs[1]) != "partial answer" || msgs[2].Role != models.RoleNotice || msgs[2].Notice.Kind != core.NoticeReplyCutOff {
		t.Fatalf("cut-off clone messages = %+v", msgs)
	}
}
