package harness

import (
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/harness/rules"
	"github.com/jinhuang712/gotato/models"
)

func TestRecentAccessedPathsOnlyReadsLatestToolBatch(t *testing.T) {
	t.Parallel()
	tail := []models.Message{
		{Role: models.RoleUser},
		{Role: models.RoleAssistant},
		okPathResult("/ws/old.go"),
		{Role: models.RoleAssistant},
		okPathResult("/ws/a.go"),
		scratchPathResult("/ws/scratch.go"),
		failedPathResult("/ws/failed.go"),
		okPathResult("/ws/a.go"),
		okPathResult("/ws/b.go"),
		{Role: models.RoleNotice, Notice: &models.NoticeInfo{Kind: postoffice.LetterSegmentClosed}},
	}
	got := recentAccessedPaths(tail)
	if len(got) != 2 || got[0] != "/ws/a.go" || got[1] != "/ws/b.go" {
		t.Fatalf("recentAccessedPaths = %q, want [/ws/a.go /ws/b.go]", got)
	}

	// Once a new user prompt arrives, no historical tool result is retroactively matched.
	tail = append(tail, models.Message{Role: models.RoleUser})
	if got := recentAccessedPaths(tail); len(got) != 0 {
		t.Fatalf("after user message, recentAccessedPaths = %q, want empty", got)
	}
}

func TestRecentAccessedPathsFromEventsSurvivesQueuedSteer(t *testing.T) {
	t.Parallel()
	resA := okPathResult("/ws/a.go")
	resA.ID = "tr-1"
	resOld := okPathResult("/ws/old.go")
	resOld.ID = "tr-old"
	tail := []models.Message{
		{ID: "u1", Role: models.RoleUser},
		{ID: "a1", Role: models.RoleAssistant},
		resOld,
		{ID: "a2", Role: models.RoleAssistant},
		resA,
		{ID: "u-steer", Role: models.RoleUser},
	}
	events := []core.Event{
		core.RunStarted{Header: core.NewHeader("s1", "r1", 1)},
		core.MessageCommitted{Message: tail[0]},
		core.ReplyEnded{Message: tail[1]},
		core.ToolResultCommitted{Message: resOld},
		core.ReplyEnded{Message: tail[3]},
		core.ToolResultCommitted{Message: resA},
		// The queued steer is committed after tool result before next PrepareTurn.
		core.MessageCommitted{Message: tail[5]},
	}
	got := recentAccessedPathsFromEvents(events, tail)
	if len(got) != 1 || got[0] != "/ws/a.go" {
		t.Fatalf("recentAccessedPathsFromEvents with steer = %q, want [/ws/a.go]", got)
	}
	// Starting a fresh Run excludes the prior Run's tool batch.
	events = append(events, core.RunStarted{Header: core.NewHeader("s1", "r2", 1)}, core.MessageCommitted{Message: models.Message{ID: "u2", Role: models.RoleUser}})
	if got := recentAccessedPathsFromEvents(events, tail); len(got) != 0 {
		t.Fatalf("after new RunStarted = %q, want empty", got)
	}
}

func TestToolResultPathsNamesWhatACommandChanged(t *testing.T) {
	t.Parallel()
	changed := `[{"path":"/ws/a.go"},{"path":"/ws/gone.go","deleted":true},{"path":""},{"path":"/ws/b.go","created":true}]`
	for _, c := range []struct {
		name string
		res  models.ToolResult
		want []string
	}{
		{"a command", models.ToolResult{Status: models.ToolResultStatusOK, Metadata: map[string]string{contract.MetaChanged: changed}}, []string{"/ws/a.go", "/ws/b.go"}},
		{"a command that failed", models.ToolResult{Status: models.ToolResultStatusFailed, Metadata: map[string]string{contract.MetaChanged: changed}}, []string{"/ws/a.go", "/ws/b.go"}},
		{"a list that cannot be read", models.ToolResult{Status: models.ToolResultStatusOK, Metadata: map[string]string{contract.MetaChanged: "{"}}, nil},
		{"a file tool that failed", models.ToolResult{Status: models.ToolResultStatusFailed, Metadata: map[string]string{contract.MetaPath: "/ws/a.go"}}, nil},
	} {
		if got := toolResultPaths(models.Message{Role: models.RoleToolResult, ToolResult: &c.res}); !slices.Equal(got, c.want) {
			t.Errorf("%s: paths %q, want %q", c.name, got, c.want)
		}
	}
}

func TestActivePathRuleKeysReplaysActivationAndRemoval(t *testing.T) {
	t.Parallel()
	k1 := contract.RuleKey(string(rules.LayerWorkspace), "/wsA", "go-style")
	k2 := contract.RuleKey(string(rules.LayerGlobal), "/global", "sec")
	act := postoffice.RulesActivated("s1", []string{"/wsA/main.go"}, []rules.Rule{
		{Key: k1, Slug: "go-style", Layer: rules.LayerWorkspace, Required: true, Priority: rules.PriorityNormal, Enabled: true, Paths: []string{"*.go"}, Body: "Go."},
		{Key: k2, Slug: "sec", Layer: rules.LayerGlobal, Required: true, Priority: rules.PriorityHigh, Enabled: true, Paths: []string{"*.go"}, Body: "Sec."},
	})
	rem, ok := postoffice.RulesChanged("s1", nil, []postoffice.RuleChange{{Key: k1, Kind: postoffice.ChangeRemoved}})
	if !ok {
		t.Fatal("a removed rule built no letter")
	}
	tail := []models.Message{
		{Role: models.RoleNotice, Notice: &models.NoticeInfo{Kind: act.Kind}, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: act.Text}}},
		{Role: models.RoleNotice, Notice: &models.NoticeInfo{Kind: rem.Kind}, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: rem.Text}}},
	}
	got := activePathRuleKeys(tail)
	if got[k1] || !got[k2] || len(got) != 1 {
		t.Fatalf("activePathRuleKeys = %+v, want only %q", got, k2)
	}
}

func okPathResult(path string) models.Message {
	return models.Message{
		Role:       models.RoleToolResult,
		ToolResult: &models.ToolResult{Status: models.ToolResultStatusOK, Metadata: map[string]string{contract.MetaPath: path}},
	}
}

func scratchPathResult(path string) models.Message {
	return models.Message{
		Role: models.RoleToolResult,
		ToolResult: &models.ToolResult{
			Status:   models.ToolResultStatusOK,
			Metadata: map[string]string{contract.MetaPath: path, contract.MetaScratchpad: "true"},
		},
	}
}

func failedPathResult(path string) models.Message {
	return models.Message{
		Role: models.RoleToolResult,
		ToolResult: &models.ToolResult{
			Status:   models.ToolResultStatusFailed,
			Metadata: map[string]string{contract.MetaPath: path},
		},
	}
}
