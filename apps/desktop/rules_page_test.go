package desktop_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/internal/testkit"

	"github.com/jinhuang712/gotato/harness/contract"
)

// turns presses the switch named name on a page of Settings.
func (d *day) turns(name string) {
	d.t.Helper()
	for _, n := range d.tt.AccessAll() {
		if n.Role == ui.RoleSwitch && n.Name == name {
			d.tt.ClickAt(ui.Point{X: n.Bounds.X + n.Bounds.W/2, Y: n.Bounds.Y + n.Bounds.H/2})
			d.tt.Frame()
			return
		}
	}
	d.t.Fatalf("no switch is named %q: %q", name, d.tt.Texts())
}

// clickLast presses the last button named name: that of the view, after the one
// of the sidebar.
func (d *day) clickLast(name string) {
	d.t.Helper()
	for _, info := range slices.Backward(d.tt.AccessAll()) {
		if info.Name == name {
			d.tt.ClickAt(info.Bounds.Center())
			d.tt.Frame()
			return
		}
	}
	d.t.Fatalf("no button is named %q: %q", name, d.tt.Texts())
}

// A Workspace binds a folder that has a rule, and the person turns the rule off
// in the view of the Workspace. The file says so, and the next message of the
// open conversation goes without the rule.
func TestAPersonTurnsARuleOffInAWorkspace(t *testing.T) {
	d, _ := newDay(t)
	path := filepath.Join(d.workspace, ".gotato", "rules", "owner.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("Sign as data-team.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w, err := d.client.NewWorkspace(t.Context(), contract.NewWorkspace{Name: "Taxes", Folders: []string{d.workspace}})
	if err != nil {
		t.Fatal(err)
	}
	d.until("Taxes")
	d.click("Taxes")
	d.until("Delete Workspace", "Sign as data-team.")
	d.clickLast("New conversation")
	d.say("Start here", 0, ui.KeyEnter)
	first := d.asked()
	first.wantHolds(t, "Workspace: "+w.Name, "Sign as data-team.")
	first.reply <- testkit.Text("Started.")
	d.until("Started.")
	d.over()

	d.click("Taxes")
	d.until("Delete Workspace", "Sign as data-team.")
	d.turns("Sign as data-team.")
	d.wait(func() string {
		if text, err := os.ReadFile(path); err != nil || !strings.Contains(string(text), "enabled: false") {
			return "turned the rule off in its file: " + string(text)
		}
		return ""
	})
	d.click("Close")
	d.say("Go on", 0, ui.KeyEnter)
	next := d.asked()
	next.wantHolds(t, "The rule owner", "no longer applies.")
	next.reply <- testkit.Text("Unsigned.")
	d.until("Unsigned.", "Rules changed")
	d.over()
}

// A person turns a rule of the project off on the Rules page, beside one for
// every project, and lets the Agent suggest rules. The file of the rule says so,
// the next message of the open conversation goes without the rule, and that
// conversation and a new one are offered the tool that suggests one.
func TestAPersonTurnsARuleOffInSettings(t *testing.T) {
	d, _ := newDay(t)
	kept := func(dir, slug, text string) string {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, slug+".md")
		if err := os.WriteFile(path, []byte(text+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	kept(filepath.Join(d.data, "config", "rules"), "push", "Ask before every push.")
	owner := kept(filepath.Join(d.workspace, ".gotato", "rules"), "owner", "Sign as data-team.")
	answer := func(say, reply string, holds ...string) modelCall {
		t.Helper()
		d.say(say, 0, ui.KeyEnter)
		call := d.asked()
		call.wantHolds(t, holds...)
		call.reply <- testkit.Text(reply)
		d.until(reply)
		d.over()
		return call
	}
	offered := `"name":"` + contract.ToolRemember + `"`
	if call := answer("Start here", "Started.", "Ask before every push.", "Sign as data-team."); call.holds("no longer applies.") || call.holds(offered) {
		t.Error("a rule was taken back, or could be suggested, before a switch was turned")
	}

	d.click("Settings")
	d.click("Rules")
	d.until("Every project", "Ask before every push.", filepath.Base(d.workspace), "Sign as data-team.")
	d.turns("Sign as data-team.")
	d.turns("Suggest rules")
	d.wait(func() string {
		text, err := os.ReadFile(owner)
		state, asked := d.client.Experimental(t.Context())
		if err != nil || !strings.Contains(string(text), "enabled: false") || asked != nil || !state.Flags.Remember {
			return "saved both switches: " + string(text)
		}
		return ""
	})
	d.tt.Key(0, ui.KeyEscape)
	d.tt.Frame()

	answer("Go on", "Unsigned.", "The rule owner", "no longer applies.", offered)
	d.until("Rules changed")
	d.click("New conversation")
	fresh := answer("Start again", "Fresh.", "Ask before every push.", offered)
	if fresh.holds("Sign as data-team.") {
		t.Error("a new conversation is given the rule that is off")
	}
}
