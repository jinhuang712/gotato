package local_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
)

func TestRulesHTTPRoutesCRUDAndConflict(t *testing.T) {
	t.Parallel()
	cfg, ws := desk(t, testkit.NewFakeModel(testkit.Text("ok")))
	s := start(t, cfg)
	defer s.close()

	ctx := context.Background()
	saved, err := s.client.SaveRule(ctx, contract.SaveRule{
		Scope:       contract.RuleScopeWorkspace,
		Workspace:   ws,
		Slug:        "use-deepseek",
		Description: "Prefer DeepSeek locally",
		Priority:    "high",
		Body:        "Use deepseek for local tests.",
	})
	if err != nil || saved.Slug != "use-deepseek" || !saved.Enabled || !saved.Required {
		t.Fatalf("SaveRule = %+v, err=%v", saved, err)
	}

	listed, err := s.client.Rules(ctx, ws)
	if err != nil || len(listed.Rules) != 1 || listed.Rules[0].Slug != "use-deepseek" {
		t.Fatalf("Rules = %+v, err=%v", listed, err)
	}

	got, err := s.client.Rule(ctx, contract.RuleScopeWorkspace, ws, "use-deepseek")
	if err != nil || got.Revision != saved.Revision {
		t.Fatalf("Rule = %+v, err=%v", got, err)
	}

	// A missing or null enabled field must return 400 rather than silently
	// disabling the rule.
	for _, body := range []string{`{"scope":"workspace","workspace":` + asJSON(t, ws) + `}`, `{"scope":"workspace","workspace":` + asJSON(t, ws) + `,"enabled":null}`} {
		resp, err := http.Post(s.server.URL+"/daemon/v1/rules/use-deepseek", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatalf("POST invalid SetRuleEnabled: %v", err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("POST %s status = %d, want 400", body, resp.StatusCode)
		}
	}
	stillOn, err := s.client.Rule(ctx, contract.RuleScopeWorkspace, ws, "use-deepseek")
	if err != nil || !stillOn.Enabled {
		t.Fatalf("rule disabled by malformed request: %+v, err=%v", stillOn, err)
	}

	off := false
	toggled, err := s.client.SetRuleEnabled(ctx, "use-deepseek", contract.SetRuleEnabled{
		Scope:            contract.RuleScopeWorkspace,
		Workspace:        ws,
		Enabled:          &off,
		ExpectedRevision: &saved.Revision,
	})
	if err != nil || toggled.Enabled {
		t.Fatalf("SetRuleEnabled(false) = %+v, err=%v", toggled, err)
	}

	// Stale revision delete returns 409 conflict.
	if err := s.client.DeleteRule(ctx, contract.RuleScopeWorkspace, ws, "use-deepseek", &saved.Revision); err == nil {
		t.Fatal("expected stale DeleteRule to fail with 409")
	} else {
		var ce *client.Error
		if !errors.As(err, &ce) || ce.Status != 409 {
			t.Fatalf("stale DeleteRule err = %v, want 409", err)
		}
	}

	if err := s.client.DeleteRule(ctx, contract.RuleScopeWorkspace, ws, "use-deepseek", &toggled.Revision); err != nil {
		t.Fatalf("DeleteRule: %v", err)
	}
}
