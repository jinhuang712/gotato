package window

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

func (d *fakeDaemon) RulesEverywhere(context.Context) (contract.AtomicRuleList, error) {
	d.rules.mu.Lock()
	defer d.rules.mu.Unlock()
	return contract.AtomicRuleList{Rules: append([]contract.AtomicRuleInfo{}, d.rules.kept...)}, nil
}

func (d *fakeDaemon) SetRuleEnabled(_ context.Context, slug string, c contract.SetRuleEnabled) (contract.AtomicRuleInfo, error) {
	err := d.rules.turn(fmt.Sprintf("%s %s %s %v", slug, c.Scope, c.Workspace, *c.Enabled), func() {
		for i, r := range d.rules.kept {
			if r.Slug == slug && (r.Source == c.Workspace || r.Layer == contract.RuleScopeGlobal) {
				d.rules.kept[i].Enabled = *c.Enabled
			}
		}
	})
	return contract.AtomicRuleInfo{}, err
}

func (d *fakeDaemon) SetExperimental(_ context.Context, c contract.SetExperimental) (contract.ExperimentalState, error) {
	return contract.ExperimentalState{}, d.rules.turn(fmt.Sprintf("remember %v", *c.Remember), func() { d.rules.off = !*c.Remember })
}

// turn notes a switch the person turned, and does it unless the fake refuses.
func (f *fakeRules) turn(what string, do func()) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.turned = append(f.turned, what)
	if f.refuse != "" {
		return &client.Error{Message: "rules: " + f.refuse}
	}
	do()
	return nil
}

func (f *fakeRules) switched() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.turned)
}

const workAlpha = "/Users/sam/work/alpha"

// keptSample is a rule for every project, one of a named Workspace, and three
// of a folder, one of which is off.
func keptSample() []contract.AtomicRuleInfo {
	rule := func(source, slug, body string, paths ...string) contract.AtomicRuleInfo {
		r := contract.AtomicRuleInfo{Slug: slug, Layer: contract.RuleScopeWorkspace, Source: source, Path: filepath.Join(source, ".gotato", "rules", slug+".md"), Body: body, Paths: paths, Enabled: true}
		if source == "/Users/sam/.config/gotato" {
			r.Layer, r.Path = contract.RuleScopeGlobal, filepath.Join(source, "rules", slug+".md")
		}
		return r
	}
	lower := rule(workAlpha, "lower", "Write SQL in lower case.", "**/*.sql")
	lower.Enabled = false
	return []contract.AtomicRuleInfo{
		rule("/Users/sam/.config/gotato", "push", "Ask before every `git push`."),
		rule("/Users/sam/.config/gotato", "language", "Reply in the language of my message, in short sentences."),
		rule(taxesDir, "euros", "Give every amount in euros, with two decimals."),
		rule(taxesDir, "receipts", "Keep the first name of each receipt when you move it, and write the new one beside it in the list of the month.\n\nThe list is a table with the date, both names and the amount.", "**/*.pdf"),
		rule(workAlpha, "owner", "Start every file with the line `# owner: data-team`.", "**/*.py"),
		rule(workAlpha, "tests", "Run the tests of a package before you say it is done."),
		lower,
	}
}

// rulesRig opens the Rules page over the sample.
func rulesRig(t *testing.T, kept []contract.AtomicRuleInfo) *rig {
	t.Helper()
	r := newRigSpaces(t, nil, []contract.WorkspaceInfo{taxesSpace()})
	r.daemon.rules.kept = kept
	r.app.settingsPage.Set(pageRules)
	r.app.settingsShown.Set(true)
	r.tt.Frame()
	r.until("the rules are listed", func() bool { return r.app.rules.list.Peek().Rules != nil })
	return r
}

// The page starts with what the Agent may do, and then lists the rules of each
// place under its name, with the files a rule is for.
func TestTheRulesPageListsTheRulesOfEachPlace(t *testing.T) {
	r := rulesRig(t, keptSample())
	want := []string{"Rules", "Suggest rules", rulesAsk, "Every project", "Ask before every git push.", "Reply in the language of my message, in short sentences.",
		"Taxes", "Give every amount in euros, with two decimals.", "PDF files", "alpha", "Start every file with the line # owner: data-team.", "Python files",
		"Run the tests of a package before you say it is done.", "Write SQL in lower case.", "SQL files"}
	texts := r.tt.Texts()
	for _, w := range want {
		i := slices.Index(texts, w)
		if i < 0 {
			t.Fatalf("%q does not show after what is over it: %q", w, r.tt.Texts())
		}
		texts = texts[i+1:]
	}
}

// A place follows its Workspace while the page shows: its name, and that it is
// one.
func TestAPlaceFollowsTheNameOfItsWorkspace(t *testing.T) {
	r := rulesRig(t, keptSample())
	named := taxesSpace()
	named.Name = "Taxes 2026"
	for _, c := range []struct {
		spaces []contract.WorkspaceInfo
		want   string
	}{{[]contract.WorkspaceInfo{named}, "Taxes 2026"}, {nil, "taxes"}} {
		r.app.setSpaces(contract.WorkspaceList{Workspaces: c.spaces})
		r.tt.Frame()
		if !r.shows(c.want) {
			t.Errorf("the page does not show %q: %q", c.want, r.tt.Texts())
		}
	}
}

// Two folders of one name say which folder holds each.
func TestTwoPlacesOfOneNameAreToldApart(t *testing.T) {
	kept := keptSample()
	kept = append(kept, contract.AtomicRuleInfo{Slug: "x", Layer: contract.RuleScopeWorkspace, Source: "/Users/sam/old/alpha", Path: "/Users/sam/old/alpha/.gotato/rules/x.md", Body: "Change nothing.", Enabled: true})
	if r := rulesRig(t, kept); !r.shows("in work") || !r.shows("in old") {
		t.Errorf("the page shows %q", r.tt.Texts())
	}
}

// A switch writes to the rule's own file, wherever that is, and stays where the
// person put it.
func TestARuleIsTurnedOffAndOn(t *testing.T) {
	r := rulesRig(t, keptSample())
	for _, c := range []struct{ name, sent string }{
		{"Ask before every git push.", "push global  false"},
		{"Write SQL in lower case.", "lower workspace " + workAlpha + " true"},
		{"Give every amount in euros, with two decimals.", "euros workspace " + taxesDir + " false"},
	} {
		r.turn(c.name)
		r.until("the change is sent", func() bool {
			return slices.Contains(r.daemon.rules.switched(), c.sent) && len(r.app.rules.busy.Peek()) == 0
		})
	}
	for _, rule := range r.app.rules.list.Peek().Rules {
		if want := !slices.Contains([]string{"push", "euros"}, rule.Slug); rule.Enabled != want {
			t.Errorf("%s is on: %v", rule.Slug, rule.Enabled)
		}
	}
	if n := len(r.daemon.rules.switched()); n != 3 {
		t.Errorf("3 turns sent %d changes: %q", n, r.daemon.rules.switched())
	}
}

// A change the Daemon refuses turns the switch back, and the page says why.
func TestARefusedSwitchTurnsBack(t *testing.T) {
	r := rulesRig(t, keptSample())
	r.daemon.rules.refuse = "the disk is full"
	for _, name := range []string{"Ask before every git push.", "Suggest rules"} {
		r.turn(name)
		r.until("the page says why", func() bool {
			return r.shows("The change could not be saved: the disk is full")
		})
		if sw := r.switchOf(name); !sw.Checked {
			t.Errorf("%s stays off after a refusal", name)
		}
	}
	if len(r.daemon.rules.switched()) != 2 {
		t.Errorf("the window sent %q", r.daemon.rules.switched())
	}
}

func TestSuggestedRulesAreTurnedOff(t *testing.T) {
	r := rulesRig(t, nil)
	r.until("the switch follows the Daemon", func() bool { return r.app.rules.suggest.Peek() })
	if !r.shows("No rules yet") {
		t.Errorf("a page with no rule shows %q", r.tt.Texts())
	}
	r.turn("Suggest rules")
	r.until("the change is sent", func() bool { return slices.Equal(r.daemon.rules.switched(), []string{"remember false"}) })
	r.until("the switch stays off", func() bool { return len(r.app.rules.busy.Peek()) == 0 && !r.app.rules.suggest.Peek() })
}

// A click on a rule opens its file, and the last row of the settings a
// conversation with the Agent.
func TestARuleOpensItsFileAndTheAgentChangesIt(t *testing.T) {
	kept := keptSample()[:1]
	kept[0].Path = filepath.Join(t.TempDir(), "push.md")
	if err := os.WriteFile(kept[0].Path, []byte(kept[0].Body), 0o600); err != nil {
		t.Fatal(err)
	}
	r := newRig(t)
	var opened []string
	r.app.cfg.OpenPath = func(path string) { opened = append(opened, path) }
	r.daemon.rules.kept = kept
	r.app.settingsPage.Set(pageRules)
	r.app.settingsShown.Set(true)
	r.until("the rule shows", func() bool { return r.shows("Ask before every git push.") })
	r.click("Ask before every git push.", func() bool { return slices.Equal(opened, []string{kept[0].Path}) })
	r.click(rulesAsk, func() bool {
		return !r.app.settingsShown.Peek() && strings.Contains(r.app.draft.Peek(), "gotato rules")
	})
}

// switchOf is the switch named name.
func (r *rig) switchOf(name string) ui.AccessInfo {
	r.t.Helper()
	for _, n := range r.tt.AccessAll() {
		if n.Role == ui.RoleSwitch && n.Name == name {
			return n
		}
	}
	r.t.Fatalf("no switch is named %q: %q", name, r.tt.Texts())
	return ui.AccessInfo{}
}

// turn presses the switch named name.
func (r *rig) turn(name string) {
	r.t.Helper()
	b := r.switchOf(name).Bounds
	r.tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	r.tt.Frame()
}

func TestSnapshotRules(t *testing.T) {
	page := func(kept []contract.AtomicRuleInfo) *App {
		a := settingsApp(pageRules, new([]string), new([]string))
		a.spaces.list.Set(contract.WorkspaceList{Workspaces: []contract.WorkspaceInfo{taxesSpace()}})
		a.rules.suggest.Set(true)
		a.rules.list.Set(contract.AtomicRuleList{Rules: append([]contract.AtomicRuleInfo{}, kept...)})
		return a
	}
	snap(t, "settings-rules-listed", snapWidth, 860, page(keptSample()).View)
	snap(t, "settings-rules-narrow", 640, 480, page(keptSample()).View)
	snap(t, "settings-rules-empty", snapWidth, snapHeight, page(nil).View)
}
