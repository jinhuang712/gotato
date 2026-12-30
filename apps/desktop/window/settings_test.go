package window

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// settingsApp is the sample App with Settings open on a page, its folders
// and catalog filled in, and the paths it was asked to open or reveal
// written to opened and revealed.
func settingsApp(page settingsPage, opened, revealed *[]string) *App {
	a := sampleApp()
	a.mcp.available.Set(true)
	a.opener.open = func(p string) { *opened = append(*opened, p) }
	a.opener.reveal = func(p string) { *revealed = append(*revealed, p) }
	a.panes.showPage(page)
	c := a.catalog.Peek()
	c.Workspace = "/Users/sam/dev/gotato"
	a.catalog.hear(c)
	a.status.hear(contract.Status{PID: 4127, Version: "0.1.0", Socket: "/Users/sam/.gotato/run/daemon-4127.sock",
		DataDir: "/Users/sam/.gotato", GlobalDir: "/Users/sam/.config/gotato", Leases: contract.Leases{Clients: 1, Runs: 2}})
	return a
}

func TestSnapshotSettingsPages(t *testing.T) {
	var none []string
	for page, row := range settingsPages {
		a := settingsApp(settingsPage(page), &none, &none)
		snap(t, "settings-"+strings.ReplaceAll(strings.ToLower(row.name), " ", "-"), snapWidth, snapHeight, a.View)
	}
}

// Escape in Settings goes back to the conversation.
func TestEscapeLeavesSettings(t *testing.T) {
	r := newRig(t)
	r.app.ToggleSettings()
	r.tt.Frame()
	if !r.shows("Keymap") {
		t.Fatalf("Settings do not show: %q", r.tt.Texts())
	}
	r.tt.Key(0, ui.KeyEscape)
	r.tt.Frame()
	if r.app.panes.shown() == paneSettings || r.shows("Keymap") {
		t.Error("Escape left Settings open")
	}
}
