package harness

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

func TestAWorkspaceDeltaIsNoBaseline(t *testing.T) {
	t.Parallel()
	before := Versions{Workspace: "vA"}
	now := Versions{
		Workspace:     "vB",
		WorkspaceText: "<workspace>\n/wsB\n</workspace>",
		ContextText:   "<workspace>\n/wsB\n</workspace>",
	}
	given, _ := json.Marshal(before)
	encoded, _ := json.Marshal(now)
	tail := []models.Message{{
		Role:   models.RoleNotice,
		Notice: &models.NoticeInfo{Kind: postoffice.NoticeWorkspaceContext},
		Parts:  []models.ContentPart{{Kind: models.ContentKindText, Text: "<workspace>\n/wsA\n</workspace>"}},
	}}
	plan := planConfigLetters("s1", string(given), string(encoded), tail, now)
	if len(plan.required) != 1 || plan.required[0].Kind != postoffice.NoticeWorkspaceContext {
		t.Fatalf("required letters = %+v, want [workspace_context]", plan.required)
	}
	// H2: delta notice is explicitly tagged so compaction never mistakes it for a full baseline.
	if !strings.HasPrefix(plan.required[0].Text, workspaceDeltaOpen) {
		t.Fatalf("delta notice missing %s tag:\n%s", workspaceDeltaOpen, plan.required[0].Text)
	}
	deltaMsg := models.Message{
		Role:   models.RoleNotice,
		Notice: &models.NoticeInfo{Kind: postoffice.NoticeWorkspaceContext},
		Parts:  []models.ContentPart{{Kind: models.ContentKindText, Text: plan.required[0].Text}},
	}
	if hasFullWorkspaceBaseline([]models.Message{deltaMsg}) {
		t.Fatal("hasFullWorkspaceBaseline mistook a workspace delta for a complete baseline")
	}
}

func TestNoteConfigChangeDeduplicatesPendingAndAdvancesRequiredWhenOptionalFails(t *testing.T) {
	t.Parallel()
	dir, head := t.TempDir(), core.NewHeader("s1", "run-1", 1)
	loaded := models.ToolResult{CallID: "c1", Status: models.ToolResultStatusOK, Metadata: map[string]string{contract.MetaSkill: "sk"}}
	seed(t, dir, "s1",
		core.RunStarted{Header: head},
		core.MessageCommitted{Header: head, Message: models.Message{ID: "m1", Role: models.RoleAssistant, ToolCalls: []models.ToolCall{{ID: "c1", ToolID: "skill.sk", Arguments: []byte(`{}`)}}}},
		core.MessageCommitted{Header: head, Message: models.Message{ID: "m2", Role: models.RoleToolResult, ToolResult: &loaded}},
		core.RunEnded{Header: head, Status: core.RunStatusCompleted})
	r := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), func(c *testConfig) { c.DataDir = dir })
	before := Versions{
		Workspace: "vA",
		Skills:    map[string]string{"sk": "v1"},
	}
	now := Versions{
		Workspace:     "vB",
		WorkspaceText: "<workspace>\n/wsB\n</workspace>",
		ContextText:   "<workspace>\n/wsB\n</workspace>",
		Skills:        map[string]string{"sk": "v2"},
	}
	givenBytes, _ := json.Marshal(before)
	r.h.cfg.Versions = func(models.SessionID) Versions { return now }

	var sent []string
	r.h.office = postoffice.New(func(_ context.Context, req host.NoticeRequest) (host.NoticeResult, error) {
		if req.Kind == postoffice.NoticeSkillChanged {
			return host.NoticeResult{}, errors.New("queue full")
		}
		sent = append(sent, req.Kind)
		return host.NoticeResult{SessionID: req.SessionID}, nil
	})
	// Pre-populate a pending identical delta to verify deduplication on retry.
	deltaText := workspaceDelta(before, now)
	pending := []core.PendingNotice{{Kind: postoffice.NoticeWorkspaceContext, Text: deltaText}}
	if !hasPendingLetter(pending, postoffice.WorkspaceContext("s1", deltaText)) {
		t.Fatal("hasPendingLetter failed to recognize identical pending notice")
	}
	// Required notices succeed and the optional skill_changed fails.
	updated, err := r.h.noteConfigChange(context.Background(), "s1", string(givenBytes))
	if err != nil {
		t.Fatalf("noteConfigChange failed when only optional skill_changed failed: %v", err)
	}
	if updated == "" {
		t.Fatal("expected required Workspace version to advance even though optional skill_changed failed")
	}
	var committed Versions
	if err := json.Unmarshal([]byte(updated), &committed); err != nil {
		t.Fatalf("unmarshal committed versions: %v", err)
	}
	if committed.Workspace != "vB" {
		t.Fatalf("committed.Workspace = %q, want vB", committed.Workspace)
	}
	if committed.Skills["sk"] != "v1" {
		t.Fatalf("a skill whose notice failed should stay at v1 for a retry, got %v", committed.Skills)
	}
	if len(sent) == 0 || sent[0] != postoffice.NoticeWorkspaceContext {
		t.Fatalf("required notice not sent first: %v", sent)
	}
}
