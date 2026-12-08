package desktop_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/internal/testkit"
)

// ruled waits until the one Workspace of the Daemon has the rules want.
func (d *day) ruled(want string) {
	d.t.Helper()
	for deadline := time.Now().Add(e2eWait); time.Now().Before(deadline); time.Sleep(e2eIdle) {
		list, err := d.client.Workspaces(d.t.Context())
		if err != nil {
			d.t.Fatal(err)
		}
		if len(list.Workspaces) == 1 && list.Workspaces[0].Rules == want {
			return
		}
	}
	d.t.Fatalf("the Workspace never had the rules %q", want)
}

// showsRules waits until the field of the rules holds want.
func (d *day) showsRules(want string) {
	d.t.Helper()
	timeout := time.After(e2eWait)
	for !slices.ContainsFunc(d.tt.AccessAll(), func(i ui.AccessInfo) bool { return i.Name == "Rules" && i.Value == want }) {
		select {
		case fn := <-d.posts:
			fn()
			d.tt.Frame()
		case <-timeout:
			d.t.Fatalf("the field of the rules never held %q", want)
		}
	}
}

// A person makes a Workspace under the composer, writes a rule in its view and
// starts a conversation from there. The model is sent the folder and the rule.
// The Agent then changes the rule in the file, and the view shows it.
func TestAPersonMakesAWorkspaceAndWorksInIt(t *testing.T) {
	d, _ := newDay(t)
	texts := d.tt.Texts()
	place := slices.IndexFunc(texts, func(s string) bool { return strings.HasSuffix(s, filepath.Base(d.workspace)) })
	if place < 0 {
		t.Fatalf("no button names the folder: %q", texts)
	}
	d.click(texts[place])
	d.click("New Workspace…")
	d.tt.Type("Taxes")
	d.tt.Key(0, ui.KeyEnter)
	d.until("Rules", "Delete Workspace")
	d.under("Rules", "Rules")
	d.tt.Type("Answer in Danish.")
	d.click("New conversation")
	d.ruled("Answer in Danish.")

	d.say("Hello", 0, ui.KeyEnter)
	first := d.asked()
	first.wantHolds(t, "Workspace: Taxes", "- "+d.workspace, "Answer in Danish.")
	first.runs(t, "c1", "printf 'Answer in Thai.' > AGENTS.md")
	d.asked().reply <- testkit.Text("The rule is changed.")
	d.until("The rule is changed.")
	d.over()
	d.ruled("Answer in Thai.")
	d.click("Taxes")
	d.until("Delete Workspace")
	d.showsRules("Answer in Thai.")
}
