package window

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
)

// settingsApp is the sample App with Settings open on a page, its folders
// and catalog filled in, and the paths it was asked to open or reveal
// written to opened and revealed.
func settingsApp(page int, opened, revealed *[]string) *App {
	a := sampleApp()
	a.cfg.OpenPath = func(p string) { *opened = append(*opened, p) }
	a.cfg.Reveal = func(p string) { *revealed = append(*revealed, p) }
	a.settingsShown, a.settingsPage = true, page
	a.catalog.Endpoint = "https://api.anthropic.com/v1/messages"
	a.catalog.Workspace = "/Users/sam/dev/gotato"
	a.catalog.Rules = []contract.RuleInfo{
		{Layer: "global", Path: "/Users/sam/.config/gotato/AGENTS.md", Bytes: 812},
		{Layer: "project", Path: "/Users/sam/dev/gotato/AGENTS.md", Bytes: 24_310},
	}
	a.catalog.Problems = []string{"/Users/sam/dev/gotato/apps/AGENTS.md is larger than 64 KiB and was cut"}
	a.catalog.Skills = []contract.SkillInfo{
		{Name: "release", Description: "Tag a version, write its notes and check the proxy before pushing the tag.",
			Layer: "project", Path: "/Users/sam/dev/gotato/.gotato/skills/release/SKILL.md"},
		{Name: "review", Description: "Read a diff for bugs and broken rules.",
			Layer: "global", Path: "/Users/sam/.config/gotato/skills/review/SKILL.md"},
	}
	a.status = contract.Status{PID: 4127, Version: "0.1.0", Socket: "/Users/sam/.gotato/run/daemon-4127.sock",
		DataDir: "/Users/sam/.gotato", GlobalDir: "/Users/sam/.config/gotato", Leases: contract.Leases{Clients: 1, Runs: 2}}
	return a
}

func TestSnapshotSettingsPages(t *testing.T) {
	var none []string
	for page, name := range settingsPages {
		a := settingsApp(page, &none, &none)
		snap(t, "settings-"+strings.ToLower(name), snapWidth, snapHeight, a.View)
	}
}

// Escape in Settings goes back to the conversation.
func TestEscapeLeavesSettings(t *testing.T) {
	r := newRig(t)
	r.app.ToggleSettings()
	r.tt.Frame()
	if !r.shows("Appearance") {
		t.Fatalf("Settings do not show: %q", r.tt.Texts())
	}
	r.tt.Key(0, ui.KeyEscape)
	r.tt.Frame()
	if r.app.settingsShown || r.shows("Appearance") {
		t.Errorf("Escape left Settings open")
	}
}
