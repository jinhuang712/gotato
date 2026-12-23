package harness

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// newFuncRig is a rig whose model answers from the request, with fn.
func newFuncRig(t *testing.T, fn func(context.Context, models.ModelRequest) (testkit.Script, error), edit func(*testConfig)) (*rig, *testkit.FuncModel) {
	t.Helper()
	fm := testkit.NewFuncModel(fn)
	r := newRig(t, nil, func(c *testConfig) {
		c.NewModel = func(_, _ string) (models.Model, error) { return fm, nil }
		if edit != nil {
			edit(c)
		}
	})
	return r, fm
}

// spawnCallJSON is args as the arguments of a call of spawn.
func spawnCallJSON(t *testing.T, args contract.SpawnArgs) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatalf("marshal spawn args: %v", err)
	}
	return raw
}

// spawnOf is the model's call of spawn with args.
func spawnOf(t *testing.T, id string, args contract.SpawnArgs) models.ToolCall {
	t.Helper()
	return models.ToolCall{ID: models.ToolCallID(id), ToolID: contract.ToolSpawn, Arguments: spawnCallJSON(t, args)}
}

// toolNames lists the IDs of specs, in their order.
func toolNames(specs []models.ToolSpec) []string {
	names := make([]string, len(specs))
	for i, s := range specs {
		names[i] = s.ID
	}
	return names
}

// listAll reads the Session list with the helpers in it.
func (r *rig) listAll() contract.SessionList {
	r.t.Helper()
	var list contract.SessionList
	if status := r.do(http.MethodGet, contract.RouteSessions+"?include_helpers=true", nil, &list); status != http.StatusOK {
		r.t.Fatalf("list include_helpers = %d", status)
	}
	return list
}

// findToolResult is the stored result of the call, and its text, which is the
// safe error where there is no text.
func (r *rig) findToolResult(sessionID string, callID models.ToolCallID) (*models.ToolResult, string) {
	r.t.Helper()
	for _, ev := range r.storedOf(sessionID) {
		if tr, ok := ev.(core.ToolResultCommitted); ok && tr.CallID == callID && tr.Message.ToolResult != nil {
			text := models.TextOf(tr.Message)
			if text == "" {
				text = tr.Message.ToolResult.SafeError
			}
			return tr.Message.ToolResult, text
		}
	}
	return nil, ""
}

// wantSpawnReport fails the test unless the spawn call answered with the
// Session of its metadata on the first line, and then exactly report.
func (r *rig) wantSpawnReport(sessionID string, callID models.ToolCallID, report string) {
	r.t.Helper()
	tr, text := r.findToolResult(sessionID, callID)
	if tr == nil || tr.Status != models.ToolResultStatusOK || tr.Metadata[contract.MetaSessionID] == "" {
		r.t.Fatalf("spawn %s = %+v text=%q, want an OK result with a session_id", callID, tr, text)
	}
	if want := "[spawn session=" + tr.Metadata[contract.MetaSessionID] + "]\n" + report; text != want {
		r.t.Errorf("spawn %s = %q, want %q", callID, text, want)
	}
}
