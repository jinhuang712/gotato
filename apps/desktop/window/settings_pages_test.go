package window

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Each action of a row opens or reveals the path of that row.
func TestSettingsActionsOpenTheirPaths(t *testing.T) {
	cases := []struct {
		page                 int
		label                string
		wantOpen, wantReveal string
	}{
		{pageModels, "Open the key file", "/Users/sam/.config/gotato/env", ""},
		{pageRules, "Open", "/Users/sam/.config/gotato/AGENTS.md", ""},
		{pageRules, "Reveal in Finder", "", "/Users/sam/.config/gotato/AGENTS.md"},
		{pageSkills, "Open", "/Users/sam/dev/gotato/.gotato/skills/release/SKILL.md", ""},
		{pageSkills, "Reveal in Finder", "", "/Users/sam/dev/gotato/.gotato/skills/release/SKILL.md"},
		{pageDaemon, "Open the conversations folder", "/Users/sam/.gotato/sessions", ""},
		{pageDaemon, "Open the logs folder", "/Users/sam/.gotato/logs", ""},
	}
	for _, tc := range cases {
		var opened, revealed []string
		a := settingsApp(tc.page, &opened, &revealed)
		tt := ui.NewTester(a.View, snapWidth, snapHeight)
		tt.Frame()
		if err := tt.Click(tc.label); err != nil {
			t.Fatalf("%s on %s: %v", tc.label, settingsPages[tc.page], err)
		}
		tt.Frame()
		if got := strings.Join(opened, ","); got != tc.wantOpen {
			t.Errorf("%s on %s opened %q, want %q", tc.label, settingsPages[tc.page], got, tc.wantOpen)
		}
		if got := strings.Join(revealed, ","); got != tc.wantReveal {
			t.Errorf("%s on %s revealed %q, want %q", tc.label, settingsPages[tc.page], got, tc.wantReveal)
		}
	}
}

// With no way to open a path, no row offers to.
func TestSettingsHideActionsItCannotDo(t *testing.T) {
	a := settingsApp(pageRules, new([]string), new([]string))
	a.cfg.OpenPath, a.cfg.Reveal = nil, nil
	tt := ui.NewTester(a.View, snapWidth, snapHeight)
	tt.Frame()
	if slices.Contains(tt.Texts(), "Open") || slices.Contains(tt.Texts(), "Reveal in Finder") {
		t.Errorf("the page offers actions it cannot do: %q", tt.Texts())
	}
}

// What keeps the Daemon alive is counted in words, and nothing is said of
// what is not there.
func TestKeptAlive(t *testing.T) {
	for _, tc := range []struct {
		windows, working, background int
		want                         string
	}{
		{1, 0, 0, "1 window"},
		{2, 1, 3, "2 windows, 1 conversation at work, 3 background tasks"},
		{0, 0, 0, "Nothing. It stops soon"},
	} {
		if got := keptAlive(tc.windows, tc.working, tc.background); got != tc.want {
			t.Errorf("keptAlive(%d, %d, %d) = %q, want %q", tc.windows, tc.working, tc.background, got, tc.want)
		}
	}
}
