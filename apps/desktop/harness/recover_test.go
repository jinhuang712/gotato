package harness

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/record"
	"github.com/jinhuang712/gotato/store"
	"github.com/jinhuang712/gotato/testkit"
)

// seed writes a Session into the store of dataDir as an Instance that
// stops without a word: the Events end as it left them, and it never
// releases the Session.
func seed(t *testing.T, dataDir, id string, events ...gotato.Event) {
	t.Helper()
	ctx := context.Background()
	files, err := store.NewFileStore(filepath.Join(dataDir, "sessions"))
	if err != nil {
		t.Fatal(err)
	}
	rec := record.New(record.WithID(id), record.WithMetadata(map[string]string{contract.SessionWorkspace: t.TempDir()}))
	writer, err := store.CreateWriter(ctx, files, rec, "stopped")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		rec.Emit(e)
	}
	if err := writer.Flush(ctx); err != nil {
		t.Fatal(err)
	}
}

// storedOf reads every stored Event of a Session.
func (r *rig) storedOf(id string) []gotato.Event {
	r.t.Helper()
	events, err := r.h.Runner().Events(context.Background(), id)
	if err != nil {
		r.t.Fatal(err)
	}
	return events
}

// resultsOf returns the stored results of the Session's tool calls, by call.
func resultsOf(events []gotato.Event) map[models.ToolCallID][]models.ToolResult {
	out := map[models.ToolCallID][]models.ToolResult{}
	for _, e := range events {
		if c, ok := e.(gotato.ToolResultCommitted); ok && c.Message.ToolResult != nil {
			out[c.CallID] = append(out[c.CallID], *c.Message.ToolResult)
		}
	}
	return out
}

// A Session a stopped Daemon left in a tool call is settled when a Daemon
// first reads it: the call that ran gets the interrupted result, the one
// that never started a not-run result, and the Run ends. A second read, and
// a new Daemon, write nothing more; a Session that ended cleanly is left as
// it is.
func TestAStoppedDaemonsSessionIsSettledOnce(t *testing.T) {
	dir := t.TempDir()
	head := gotato.NewHeader("crashed", "run-1", 1)
	calls := []models.ToolCall{{ID: "c1", ToolID: contract.ToolBash, Arguments: []byte(`{"command":"sleep 60"}`)}, {ID: "c2", ToolID: contract.ToolRead, Arguments: []byte(`{"path":"a"}`)}}
	seed(t, dir, "crashed",
		gotato.RunStarted{Header: head},
		gotato.MessageCommitted{Header: head, Message: models.UserMessage("wait"), Source: "prompt"},
		gotato.ReplyEnded{Header: head, Message: models.Message{ID: "m1", RunID: "run-1", Role: models.RoleAssistant, ToolCalls: calls}},
		gotato.ToolStarted{Header: head, MessageID: "m1", CallID: "c1", ToolID: contract.ToolBash})
	cleanHead := gotato.NewHeader("clean", "run-2", 1)
	seed(t, dir, "clean", gotato.RunStarted{Header: cleanHead}, gotato.RunEnded{Header: cleanHead, Status: gotato.RunStatusCompleted})

	r := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), func(c *testConfig) { c.DataDir = dir })
	cleanBefore := len(r.storedOf("clean"))
	for range 2 {
		r.do(http.MethodGet, path(contract.RuntimeRouteContext, "crashed"), nil, nil)
		r.do(http.MethodGet, path(contract.RuntimeRouteContext, "clean"), nil, nil)
	}
	settled := r.storedOf("crashed")
	results := resultsOf(settled)
	if got := results["c1"]; len(got) != 1 || !got[0].Executed || got[0].Status != models.ToolResultStatusFailed ||
		got[0].SafeError != InterruptedToolResult || got[0].Metadata[contract.MetaInterrupted] != "true" {
		t.Errorf("the call that ran has the results %+v", got)
	}
	if got := results["c2"]; len(got) != 1 || got[0].Executed || got[0].SafeError != NotRunToolResult {
		t.Errorf("the call that never started has the results %+v", got)
	}
	if n := r.runsEnded("crashed", gotato.RunStatusFailed); n != 1 {
		t.Errorf("the interrupted Run ended %d times", n)
	}
	if n := len(r.storedOf("clean")); n != cleanBefore {
		t.Errorf("the clean Session went from %d to %d Events", cleanBefore, n)
	}

	again := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), func(c *testConfig) { c.DataDir = dir })
	again.do(http.MethodGet, path(contract.RuntimeRouteContext, "crashed"), nil, nil)
	if n := len(again.storedOf("crashed")); n != len(settled) {
		t.Errorf("a new Daemon wrote %d more Events into the settled Session", n-len(settled))
	}
}
