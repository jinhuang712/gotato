package rules

import (
	"strings"
	"testing"
)

func TestRenderAlwaysOnGroupsAndOrdersDeterministically(t *testing.T) {
	list := []Rule{
		{Slug: "soft-low", Layer: LayerWorkspace, Source: "/ws", Path: "/ws/.gotato/rules/soft-low.md", Required: false, Priority: PriorityLow, Enabled: true, Body: "Low pref"},
		{Slug: "push", Layer: LayerWorkspace, Source: "/ws", Path: "/ws/.gotato/rules/push.md", Required: true, Priority: PriorityHigh, Enabled: true, Body: "Workspace push"},
		{Slug: "push", Layer: LayerGlobal, Source: "/g", Path: "/g/rules/push.md", Required: true, Priority: PriorityHigh, Enabled: true, Body: "Ask before push"},
		{Slug: "disabled", Layer: LayerGlobal, Source: "/g", Path: "/g/rules/disabled.md", Required: true, Priority: PriorityHigh, Enabled: false, Body: "Disabled"},
		{Slug: "scoped", Layer: LayerWorkspace, Source: "/ws", Path: "/ws/.gotato/rules/scoped.md", Required: true, Priority: PriorityHigh, Enabled: true, Paths: []string{"*.go"}, Body: "Scoped"},
		{Slug: "deepseek", Layer: LayerWorkspace, Source: "/ws", Path: "/ws/.gotato/rules/deepseek.md", Required: false, Priority: PriorityNormal, Enabled: true, Body: "Prefer DeepSeek"},
	}
	got := RenderAlwaysOn(list).String()
	if strings.Contains(got, "Disabled") || strings.Contains(got, "Scoped") {
		t.Fatalf("disabled or path-scoped rule leaked into always-on:\n%s", got)
	}
	if !strings.Contains(got, "Global required rules take precedence over workspace or folder rules if they conflict.") {
		t.Fatalf("missing explicit global precedence guidance:\n%s", got)
	}
	idxGlobalPush := strings.Index(got, "Ask before push")
	idxWsPush := strings.Index(got, "Workspace push")
	idxDeepseek := strings.Index(got, "Prefer DeepSeek")
	idxLow := strings.Index(got, "Low pref")
	if idxGlobalPush <= 0 || idxGlobalPush >= idxWsPush || idxWsPush >= idxDeepseek || idxDeepseek >= idxLow {
		t.Fatalf("unexpected ordering in rendered output:\n%s", got)
	}
}

func TestRenderAlwaysOnReturnsEmptyWhenNoActiveAlwaysOnRules(t *testing.T) {
	list := []Rule{
		{Slug: "off", Layer: LayerGlobal, Enabled: false, Body: "ignored"},
		{Slug: "scoped", Layer: LayerWorkspace, Enabled: true, Paths: []string{"*.go"}, Body: "scoped"},
	}
	if got := RenderAlwaysOn(list); len(got) > 0 {
		t.Fatalf("RenderAlwaysOn = %q, want empty", got)
	}
}
