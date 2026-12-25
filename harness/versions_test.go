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
	"github.com/jinhuang712/gotato/harness/registry"
	"github.com/jinhuang712/gotato/harness/rules"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

func TestAWorkspaceUpdateIsNoBaseline(t *testing.T) {
	t.Parallel()
	now := runConfig{Snapshot: &registry.Snapshot{WorkspaceSection: placeText("/wsB")}, versions: versions{Workspace: "vB"}, context: placeText("/wsB")}
	given, _ := json.Marshal(versions{Workspace: "vA"})
	encoded, _ := json.Marshal(now.versions)
	whole := noticeOf(postoffice.WorkspaceContext("s1", placeText("/wsA")))
	plan := planConfigLetters("s1", string(given), string(encoded), []models.Message{whole}, now)
	if len(plan.required) != 1 || plan.required[0].Kind != postoffice.LetterWorkspaceContext {
		t.Fatalf("required letters = %+v, want [workspace_context]", plan.required)
	}
	update := noticeOf(plan.required[0])
	if got := lastFullWorkspaceContext([]models.Message{whole, update}); got != placeText("/wsA").String() {
		t.Errorf("the whole context is read as %q, want that before the update", got)
	}
	if got := lastFullWorkspaceContext([]models.Message{update}); got != "" {
		t.Errorf("an update is taken for a whole context: %q", got)
	}
}

// A rule for some files that holds for every file now is told as changed once,
// although the letter that activated it stays in the Context.
func TestAPromotedRuleIsToldOnce(t *testing.T) {
	t.Parallel()
	rule := rules.Rule{Key: contract.RuleKey("workspace", "/w", "go"), Slug: "go", Layer: rules.LayerWorkspace, Enabled: true, Body: "Use gofmt."}
	scoped := rule
	scoped.Paths = []string{"*.go"}
	tail := []models.Message{noticeOf(postoffice.RulesActivated("s1", []string{"/w/a.go"}, []rules.Rule{scoped}))}
	atomic := map[string]string{rule.Key: "v2"}
	now := runConfig{Snapshot: &registry.Snapshot{Rules: []rules.Rule{rule}}, versions: versions{AtomicRules: atomic}}

	change := configChange{id: "s1", tail: tail, before: versions{PathRules: map[string]string{rule.Key: "v1"}}, now: now}
	letter, ok := change.ruleLetter()
	if !ok || !strings.Contains(letter.Text.String(), "The rule go (workspace) was changed") {
		t.Fatalf("the promoted rule is told as %q", letter.Text)
	}
	change.tail = append(change.tail, noticeOf(letter))
	change.before = now.versions
	if again, ok := change.ruleLetter(); ok {
		t.Errorf("the rule is told again:\n%s", again.Text)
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
	before := versions{
		Workspace: "vA",
		Skills:    map[string]string{"sk": "v1"},
	}
	now := &registry.Snapshot{
		WorkspaceVersion: "vB",
		WorkspaceSection: placeText("/wsB"),
		WorkspaceContext: placeText("/wsB"),
		SkillVersions:    map[string]string{"sk": "v2"},
	}
	givenBytes, _ := json.Marshal(before)
	r.h.cfg.Registry = holding(func(models.SessionID) *registry.Snapshot { return now })

	var sent []string
	r.h.office = postoffice.New(func(_ context.Context, req host.NoticeRequest) (host.NoticeResult, error) {
		if req.Kind == postoffice.LetterSkillChanged {
			return host.NoticeResult{}, errors.New("queue full")
		}
		sent = append(sent, req.Kind)
		return host.NoticeResult{SessionID: req.SessionID}, nil
	})
	// Pre-populate a pending identical update to verify deduplication on retry.
	given, err := r.h.configOf("s1")
	if err != nil {
		t.Fatal(err)
	}
	update := postoffice.WorkspaceUpdate("s1", configChange{before: before, now: given}.workspaceUpdate()...)
	if !hasPendingLetter([]core.PendingNotice{{Message: noticeOf(update)}}, update) {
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
	var committed versions
	if err := json.Unmarshal([]byte(updated), &committed); err != nil {
		t.Fatalf("unmarshal committed versions: %v", err)
	}
	if committed.Workspace != "vB" {
		t.Fatalf("committed.Workspace = %q, want vB", committed.Workspace)
	}
	if committed.Skills["sk"] != "v1" {
		t.Fatalf("a skill whose notice failed should stay at v1 for a retry, got %v", committed.Skills)
	}
	if len(sent) == 0 || sent[0] != postoffice.LetterWorkspaceContext {
		t.Fatalf("required notice not sent first: %v", sent)
	}
}
