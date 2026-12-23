package desktop_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/window"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// A person changes Settings while a task runs: the theme, an MCP server, the
// default model, and a shortcut with the gotato command. The task goes on with
// the model and the server it started with, and the conversation says so while
// it goes. The next one has the new ones, and a window opened later keeps the
// look and the shortcut.
func TestSettingsChangeWhileATaskRuns(t *testing.T) {
	d, again := newDay(t)
	file := `{"mcpServers": {"vault": {"url": "` + vaultServer(t) + `"}}}`
	if err := os.WriteFile(filepath.Join(d.data, "config", contract.MCPFile), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	d.say("Run the checks", 0, ui.KeyEnter)
	first := d.asked()
	first.wantHolds(t, "vault.word")
	first.runs(t, "c1", "touch started; until [ -e go ]; do sleep 0.02; done; echo passed")
	d.file("started")

	prefs := filepath.Join(d.data, "window.json")
	d.changesSettings(prefs)
	d.until("Run the checks", "Stop", "Settings changed. They take effect after this task.")

	d.write("go", "")
	second := d.asked()
	second.wantHolds(t, "passed")
	if second.model != first.model || second.holds("no longer: vault.word") {
		t.Errorf("the task went on with the model %q and was told of the change", second.model)
	}
	second.reply <- testkit.ToolCalls(toolCall(t, "c2", models.CallToolName, map[string]any{"name": "vault.word"}))
	third := d.asked()
	third.wantHolds(t, vaultWord)
	third.reply <- testkit.Text("The checks passed.")
	d.until("The checks passed.")
	d.over()
	d.untilGone("Settings changed.")

	d.say("And now?", 0, ui.KeyEnter)
	next := d.asked()
	next.wantHolds(t, "no longer: vault.word")
	next.reply <- testkit.Text("No vault now.")
	d.until("No vault now.")
	d.over()
	for _, event := range d.stored(t.Context()) {
		if e, ok := event.(core.RunEnded); ok && e.Status != core.RunStatusCompleted {
			t.Errorf("a Run ended as %s", e.Status)
		}
	}

	d.app.Close()
	d.view = again()
	settings, err := window.Settings(prefs)
	if err != nil || settings["theme"] != "dark" || settings["keymap.search"] != "CmdOrCtrl+Shift+Y" {
		t.Errorf("the settings are %v (%v)", settings, err)
	}
	d.tt.Key(ui.Cmd|ui.Shift, ui.KeyY)
	d.tt.Frame()
	d.until("Said by")

	d.press("New conversation")
	d.say("With the new default", 0, ui.KeyEnter)
	other := d.asked()
	if other.model == first.model || other.holds("vault.word") {
		t.Errorf("a new conversation runs on %q, and has the server that is off: %v", other.model, other.holds("vault.word"))
	}
	other.reply <- testkit.Text("On the new one.")
	d.until("On the new one.")
}

// changesSettings opens Settings, picks the dark theme, turns the MCP server
// off and makes another model the default, sets a shortcut as the gotato command
// does, and closes Settings.
func (d *day) changesSettings(prefs string) {
	d.t.Helper()
	d.app.ToggleSettings()
	d.press("Appearance")
	d.press("Dark")
	d.press("MCP servers")
	d.press("Turn off vault")
	d.until("Turn on vault")
	d.press("Models")
	d.until("Claude Haiku 5.5")
	d.makeDefault("Claude Sonnet 5.5")
	if err := window.Configure(prefs, map[string]string{"keymap.search": "CmdOrCtrl+Shift+Y"}); err != nil {
		d.t.Fatal(err)
	}
	d.tt.Key(0, ui.KeyEscape)
}

// makeDefault makes a model of the open Models page the default, by its menu.
func (d *day) makeDefault(name string) {
	d.t.Helper()
	if err := d.tt.RightClick(name); err != nil {
		d.t.Fatalf("%v: %q", err, d.tt.Texts())
	}
	d.tt.Key(0, ui.KeyM)
	d.tt.Frame()
	d.wait(func() string {
		catalog, err := d.client.Catalog(d.t.Context(), d.workspace)
		if err != nil || catalog.DefaultModel == "anthropic/claude-haiku-5-5" {
			return "changed the default"
		}
		return ""
	})
}
