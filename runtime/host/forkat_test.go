package host_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/store"
)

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
		if len(msgs) != 3 || msgs[2].Role != models.RoleToolResult || msgs[2].ToolResult == nil || !msgs[2].ToolResult.Executed ||
			!strings.Contains(models.TextOf(msgs[2]), "when the Session was forked") {
			t.Fatalf("fork(clone=%v) repaired messages = %+v", cloned, msgs)
		}
	}
}

// Cutting at ReplyCutOff keeps its reply_cut_off notice, and cutting at Entry 1
// of a compacted by-reference fork keeps its inherited SegmentClosed entries.
func TestAForkAtKeepsAtomicCompanionEntries(t *testing.T) {
	t.Parallel()
	rig := newRewindRig(t, noWarm)
	ctx := context.Background()
	created, err := rig.runner.CreateSession(ctx, host.CreateSessionRequest{})
	if err != nil {
		t.Fatal(err)
	}
	writer := openAsAnother(t, rig.st.Records, created.ID)
	h := core.NewHeader(models.SessionID(created.ID), "run-c", 1)
	cutMsg := textMessage("a-cut", "run-c", models.RoleAssistant, "half")
	cutMsg.StopReason = models.StopReasonCutOff
	cutNotice := textMessage("n-cut", "run-c", models.RoleNotice, "The reply above was cut off here.")
	cutNotice.Notice = &models.NoticeInfo{Kind: core.NoticeReplyCutOff, Source: models.NoticeSourceGotato}
	resMsg := textMessage("tr1", "run-c", models.RoleToolResult, "files.read")
	resMsg.ToolResult = &models.ToolResult{CallID: "c1", Status: models.ToolResultStatusOK}
	picked := models.Message{ID: "a1", RunID: "run-c", Role: models.RoleAssistant, ToolCalls: []models.ToolCall{{ID: "c1", ToolID: models.PickToolName}}}
	written := writeAll(t, writer,
		core.RunStarted{Header: h},
		core.MessageCommitted{Header: h, Message: textMessage("u1", "run-c", models.RoleUser, "find"), Source: core.MessageSourcePrompt},
		core.ReplyEnded{Header: h, Message: picked},
		core.ToolResultCommitted{Header: h, Message: resMsg, CallID: "c1", Status: models.ToolResultStatusOK},
		core.ReplyCutOff{Header: h, Message: cutMsg, Cause: models.CodeModelFailure},
	)
	cutSeq := written[len(written)-1].Head().Number
	cutNotice.Notice.CausedBy = cutSeq
	writeAll(t, writer,
		core.NoticeCommitted{Header: h, Message: cutNotice},
		core.RunEnded{Header: h, Status: core.RunStatusFailed, Cause: models.CodeModelFailure},
	)
	if err := writer.Release(ctx); err != nil {
		t.Fatal(err)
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
	writer := openAsAnother(t, rig.st.Records, created.ID)
	h1 := core.NewHeader(models.SessionID(created.ID), "run-1", 1)
	h2 := core.NewHeader(models.SessionID(created.ID), "run-2", 1)
	looks := func(id models.MessageID, run models.RunID) models.Message {
		return models.Message{ID: id, RunID: run, Role: models.RoleAssistant, ToolCalls: []models.ToolCall{{ID: "call_1", ToolID: "look"}}}
	}
	result := textMessage("tr2", "run-2", models.RoleToolResult, "ok")
	result.ToolResult = &models.ToolResult{CallID: "call_1", Status: models.ToolResultStatusOK}
	writeAll(t, writer,
		core.RunStarted{Header: h1},
		core.MessageCommitted{Header: h1, Message: textMessage("u1", "run-1", models.RoleUser, "one"), Source: core.MessageSourcePrompt},
		core.ReplyEnded{Header: h1, Message: looks("a1", "run-1")},
		core.RunEnded{Header: h1, Status: core.RunStatusFailed, Cause: "interrupted"},
		core.RunStarted{Header: h2},
		core.MessageCommitted{Header: h2, Message: textMessage("u2", "run-2", models.RoleUser, "two"), Source: core.MessageSourcePrompt},
		core.ReplyEnded{Header: h2, Message: looks("a2", "run-2")},
		core.ToolStarted{Header: h2, CallID: "call_1", ToolID: "look"},
		core.ToolResultCommitted{Header: h2, Message: result, CallID: "call_1", Status: models.ToolResultStatusOK},
		core.RunEnded{Header: h2, Status: core.RunStatusCompleted},
	)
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
	both := host.ForkRequest{SessionID: rig.id, Before: rig.message("two"), At: firstRunEnd, Clone: true}
	if _, err := rig.runner.Fork(ctx, both); !models.IsCode(err, models.CodeInvalidArgument) {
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
	writer := openAsAnother(t, rig.st.Records, created.ID)
	h := core.NewHeader(models.SessionID(created.ID), "run-part", 1)
	writeAll(t, writer,
		core.RunStarted{Header: h},
		core.MessageCommitted{Header: h, Message: textMessage("u1", "run-part", models.RoleUser, "draft"), Source: core.MessageSourcePrompt},
		core.ReplyPartKept{Header: h, MessageID: "a1", Text: "partial answer"},
	)
	head := writer.Record().Head()
	child, err := rig.runner.Fork(ctx, host.ForkRequest{SessionID: created.ID, At: head, Clone: true})
	if err != nil {
		t.Fatalf("fork at partial reply %d: %v", head, err)
	}
	msgs := viewOf(t, rig.st, child.ID).Messages()
	if len(msgs) != 3 || msgs[1].StopReason != models.StopReasonCutOff || models.TextOf(msgs[1]) != "partial answer" ||
		msgs[2].Role != models.RoleNotice || msgs[2].Notice.Kind != core.NoticeReplyCutOff {
		t.Fatalf("cut-off clone messages = %+v", msgs)
	}
}

// openAsAnother opens a Writer of a Session as another instance would.
func openAsAnother(t *testing.T, st store.Records, id string) *store.Writer {
	t.Helper()
	writer, err := store.OpenWriter(context.Background(), st, id, "other")
	if err != nil {
		t.Fatal(err)
	}
	return writer
}

// writeAll writes Events and returns them as the Record numbers them.
func writeAll(t *testing.T, writer *store.Writer, events ...core.Event) []core.Event {
	t.Helper()
	written, err := writer.Write(context.Background(), events)
	if err != nil {
		t.Fatal(err)
	}
	return written
}

// textMessage is a Message of one text Part.
func textMessage(id models.MessageID, run models.RunID, role models.Role, text string) models.Message {
	return models.Message{ID: id, RunID: run, Role: role, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: text}}}
}
