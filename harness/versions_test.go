package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

func TestPlanConfigLettersBatchesMCPAndPrioritizesRequiredNotices(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), nil)
	before := Versions{
		Workspace:        "vA",
		MCP:              map[string]string{},
		RememberDisabled: false,
	}
	now := Versions{
		Workspace:        "vB",
		WorkspaceText:    "<workspace>\n/wsB\n</workspace>",
		ContextText:      "<workspace>\n/wsB\n</workspace>",
		MCP:              map[string]string{},
		RememberDisabled: true,
	}
	for i := range 20 {
		now.MCP[fmt.Sprintf("srv-%02d", i)] = "v1"
	}
	given, _ := json.Marshal(before)
	encoded, _ := json.Marshal(now)
	tail := []models.Message{{
		Role:   models.RoleNotice,
		Notice: &models.NoticeInfo{Kind: postoffice.NoticeWorkspaceContext},
		Parts:  []models.ContentPart{{Kind: models.ContentKindText, Text: "<workspace>\n/wsA\n</workspace>"}},
	}}
	plan := r.h.planConfigLetters("s1", string(given), string(encoded), tail, now)
	// H8: 20 MCP server changes batch into 1 optional notice while workspace_context and tool_disabled stay required.
	if len(plan.mcp) != 1 || plan.mcp[0].Kind != postoffice.NoticeMCPChanged {
		t.Fatalf("mcp letters = %d, want 1 batched mcp_changed", len(plan.mcp))
	}
	if len(plan.required) != 2 || plan.required[0].Kind != postoffice.NoticeWorkspaceContext || plan.required[1].Kind != postoffice.NoticeToolDisabled {
		t.Fatalf("required letters = %+v, want [workspace_context, tool_disabled]", plan.required)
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
	r := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), nil)
	before := Versions{
		Workspace: "vA",
		MCP:       map[string]string{"srv": "v1"},
		Skills:    map[string]string{"sk": "v1"},
	}
	now := Versions{
		Workspace:     "vB",
		WorkspaceText: "<workspace>\n/wsB\n</workspace>",
		ContextText:   "<workspace>\n/wsB\n</workspace>",
		MCP:           map[string]string{"srv": "v2"},
		Skills:        map[string]string{"sk": "v2"},
		SkillDescs:    map[string]string{"sk": "updated"},
	}
	givenBytes, _ := json.Marshal(before)
	r.h.cfg.Versions = func(models.SessionID) Versions { return now }

	var sent []string
	r.h.office = postoffice.New(func(_ context.Context, req host.NoticeRequest) (host.NoticeResult, error) {
		if req.Kind == postoffice.NoticeMCPChanged {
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
	// Run noteConfigChange where required notices succeed and optional mcp_changed fails.
	updated, err := r.h.noteConfigChange(context.Background(), "s1", string(givenBytes), now.MCP)
	if err != nil {
		t.Fatalf("noteConfigChange failed when only optional mcp_changed failed: %v", err)
	}
	if updated == "" {
		t.Fatal("expected required Workspace version to advance even though optional mcp_changed failed")
	}
	var committed Versions
	if err := json.Unmarshal([]byte(updated), &committed); err != nil {
		t.Fatalf("unmarshal committed versions: %v", err)
	}
	if committed.Workspace != "vB" {
		t.Fatalf("committed.Workspace = %q, want vB", committed.Workspace)
	}
	if committed.MCP["srv"] != "v1" {
		t.Fatalf("failed optional MCP version should stay at v1 for retry, got %v", committed.MCP)
	}
	if len(sent) == 0 || sent[0] != postoffice.NoticeWorkspaceContext {
		t.Fatalf("required notice not sent first: %v", sent)
	}
}

func TestToolAvailabilityDeltaLettersHandlesReEnable(t *testing.T) {
	t.Parallel()
	dis := Versions{RememberDisabled: true}
	ena := Versions{RememberDisabled: false}
	if got := toolAvailabilityDeltaLetters("s1", ena, dis, rememberStateOn); len(got) != 1 || got[0].Kind != postoffice.NoticeToolDisabled {
		t.Fatalf("disable transition = %+v, want tool_disabled", got)
	}
	if got := toolAvailabilityDeltaLetters("s1", dis, ena, rememberStateOn); len(got) != 1 || got[0].Kind != postoffice.NoticeToolEnabled {
		t.Fatalf("re-enable transition = %+v, want tool_enabled", got)
	}
	// If remember was rebased off at compaction, re-enable must not emit tool_enabled.
	if got := toolAvailabilityDeltaLetters("s1", dis, ena, rememberStateOff); len(got) != 0 {
		t.Fatalf("re-enable while frozen off = %+v, want none", got)
	}
	_ = contract.ToolRemember
}
