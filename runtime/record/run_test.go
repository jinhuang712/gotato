package record_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/internal/journaltest"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/store"
)

func TestTakeoverEndsAnInterruptedRun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := store.NewMemoryStore()
	first, err := store.CreateWriter(ctx, st, record.New(), "instance-a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.Write(ctx, []core.Event{core.RunStarted{Header: core.NewHeader("", "run-1", 0)}}); err != nil {
		t.Fatal(err)
	}
	journaltest.Commit(t, first, models.UserMessage("hi"))
	// instance-a stops here, and never ends its Run.
	id := first.Record().ID()
	if _, err := store.OpenWriter(ctx, st, id, "instance-b"); err != nil {
		t.Fatal(err)
	}
	view, err := store.View(ctx, st, id)
	if err != nil {
		t.Fatal(err)
	}
	runs := view.Runs()
	if len(runs) != 1 || runs[0].Status != core.RunStatusFailed || runs[0].Error != "interrupted" {
		t.Fatalf("runs = %+v, want run-1 ended as interrupted", runs)
	}
	page, err := st.List(ctx, store.ListQuery{})
	if list := page.Infos; err != nil || len(list) != 1 || list[0].Runs != 1 {
		t.Fatalf("summary = %+v, %v; want one Run", list, err)
	}
	// A load reads the same from the facts: one Run, ended, none in flight.
	opened, err := store.Open(ctx, st, id)
	if err != nil {
		t.Fatal(err)
	}
	if runs := opened.Runs(); len(runs) != 1 || runs[0].Status != core.RunStatusFailed || opened.Info().Runs != 1 {
		t.Fatalf("a load holds the Runs %+v and counts %d, want run-1 ended as interrupted, counted once", runs, opened.Info().Runs)
	}
}

// toolCallReply is an assistant reply that calls the demo tool twice.
func toolCallReply() models.Message {
	return models.Message{ID: "reply-1", Role: models.RoleAssistant, StopReason: models.StopReasonToolCalls, ToolCalls: []models.ToolCall{
		{ID: "call-1", ToolID: "demo.echo", Arguments: []byte(`{}`)},
		{ID: "call-2", ToolID: "demo.echo", Arguments: []byte(`{}`)},
	}}
}

func TestOpeningAnswersToolCallsLeftWithoutResult(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := store.NewMemoryStore()
	writer, err := store.CreateWriter(ctx, st, record.New(), "instance-a")
	if err != nil {
		t.Fatal(err)
	}
	journaltest.Commit(t, writer, models.UserMessage("go"))
	journaltest.Commit(t, writer, toolCallReply())
	// call-1 started, then the instance stopped: call-2 never started.
	if _, err := writer.Write(ctx, []core.Event{core.ToolStarted{Header: journaltest.Header(), MessageID: "reply-1", CallID: "call-1", ToolID: "demo.echo"}}); err != nil {
		t.Fatal(err)
	}
	for _, open := range []func() (*record.Record, error){
		func() (*record.Record, error) { return store.Open(ctx, st, writer.ID()) },
		func() (*record.Record, error) { return store.View(ctx, st, writer.ID()) },
	} {
		r, err := open()
		if err != nil {
			t.Fatal(err)
		}
		messages := r.Messages()
		if len(messages) != 4 {
			t.Fatalf("messages = %+v, want both calls answered", messages)
		}
		stopped, notRun := messages[2].ToolResult, messages[3].ToolResult
		if stopped == nil || stopped.CallID != "call-1" || !stopped.Executed || stopped.Status != models.ToolResultStatusFailed || stopped.SafeError != record.StoppedToolResult {
			t.Fatalf("call-1 answered with %+v", stopped)
		}
		if notRun == nil || notRun.CallID != "call-2" || notRun.Executed || notRun.SafeError != record.NotRunToolResult {
			t.Fatalf("call-2 answered with %+v", notRun)
		}
		for _, m := range messages[2:] {
			if m.ToolResult.Content != nil || models.TextOf(m) != m.ToolResult.SafeError {
				t.Fatalf("repaired result did not keep output in Parts: %+v", m)
			}
		}
	}
	// Nothing was written for the answers: the store still holds the facts.
	loaded, err := st.Load(ctx, writer.ID())
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range loaded.Entries {
		if entry.Kind == core.EventKindToolResultCommitted && strings.Contains(string(entry.Data), "repair-") {
			t.Fatalf("a repair was written: %s", entry.Data)
		}
	}
}
