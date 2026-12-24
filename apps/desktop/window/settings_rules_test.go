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
	return contract.AtomicRuleList{Rules: append([]contract.AtomicRuleInfo{}, d.rules.kept...), Problems: d.rules.broken}, nil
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
	if f.gate != nil {
		<-f.gate
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.turned = append(f.turned, what)
	if f.refuse != "" {
		return &client.Error{Message: f.refuse}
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
		r := contract.AtomicRuleInfo{
			Slug: slug, Layer: contract.RuleScopeWorkspace, Source: source, Body: body, Paths: paths, Enabled: true,
			Path: filepath.Join(source, ".gotato", "rules", slug+".md"),
		}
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
		rule(taxesDir, "receipts", "Keep the first name of each receipt when you move it, and write the new one beside it in the list of the month.\n\n"+
			"The list is a table with the date, both names and the amount.", "**/*.pdf"),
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
	r.app.panes.showPage(pageRules)
	r.tt.Frame()
	r.until("the rules are listed", func() bool { return r.app.rules.heard() })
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
		r.app.spaces.list.hear(contract.WorkspaceList{Workspaces: c.spaces})
		r.tt.Frame()
		if !r.shows(c.want) {
			t.Errorf("the page does not show %q: %q", c.want, r.tt.Texts())
		}
	}
}

// Two folders of one name say which folder holds each.
func TestTwoPlacesOfOneNameAreToldApart(t *testing.T) {
	kept := keptSample()
	kept = append(kept, contract.AtomicRuleInfo{
		Slug: "x", Layer: contract.RuleScopeWorkspace, Body: "Change nothing.", Enabled: true,
		Source: "/Users/sam/old/alpha", Path: "/Users/sam/old/alpha/.gotato/rules/x.md",
	})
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
			return slices.Contains(r.daemon.rules.switched(), c.sent) && len(r.app.rules.waiting) == 0
		})
	}
	for _, rule := range r.app.rules.Peek().Rules {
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
	r.until("the switch follows the Daemon", func() bool { return r.app.rules.suggests() })
	if !r.shows("No rules yet") {
		t.Errorf("a page with no rule shows %q", r.tt.Texts())
	}
	r.turn("Suggest rules")
	r.until("the change is sent", func() bool { return slices.Equal(r.daemon.rules.switched(), []string{"remember false"}) })
	r.until("the switch stays off", func() bool { return len(r.app.rules.waiting) == 0 && !r.app.rules.suggests() })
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
	r.app.opener.open = func(path string) { opened = append(opened, path) }
	r.daemon.rules.kept = kept
	r.app.panes.showPage(pageRules)
	r.until("the rule shows", func() bool { return r.shows("Ask before every git push.") })
	r.click("Ask before every git push.", func() bool { return slices.Equal(opened, []string{kept[0].Path}) })
	r.click(rulesAsk, func() bool {
		return r.app.panes.shown() != paneSettings && strings.Contains(r.app.draft.Peek(), "gotato rules")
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

// brokenSample is a broken rule file of every project, one of a folder and the
// folder of another that is a link, as the Daemon lists them.
func brokenSample() []contract.Problem {
	return []contract.Problem{
		{Path: "/Users/sam/.config/gotato/rules/tone.md", Why: "unclosed frontmatter"},
		{Path: workAlpha + "/.gotato/rules/deploy.md", Why: "is longer than 65536 bytes"},
		{Path: "/Users/sam/old/.gotato", Why: "must not be a symlink"},
	}
}

var flawedFeature = contract.Problem{Path: "/Users/sam/.config/gotato/experimental.json", Why: "invalid JSON object"}

// The page names each broken file once with what is wrong with it, that of the
// feature too, and says of no place that it has no rules while one is broken.
func TestTheRulesPageNamesBrokenFiles(t *testing.T) {
	r := rulesRig(t, nil)
	r.until("a page with no rule says so", func() bool { return r.shows("No rules yet") })
	r.daemon.rules.mu.Lock()
	r.daemon.rules.flawed = []contract.Problem{flawedFeature}
	r.daemon.rules.mu.Unlock()
	r.app.rules.reload()
	r.until("the broken feature shows", func() bool { return r.shows("~/.config/gotato/experimental.json: invalid JSON object.") })
	if !r.shows("No rules yet") {
		t.Errorf("a page with no rule shows %q", r.tt.Texts())
	}
	r.daemon.rules.mu.Lock()
	r.daemon.rules.broken = append(brokenSample(), flawedFeature)
	r.daemon.rules.mu.Unlock()
	r.app.rules.reload()
	r.until("the broken rules show", func() bool { return r.shows("~/.config/gotato/rules/tone.md: unclosed frontmatter.") })
	for _, want := range []string{"~/work/alpha/.gotato/rules/deploy.md: is longer than 65536 bytes.", "~/old/.gotato: must not be a symlink."} {
		if !slices.Contains(r.tt.Texts(), want) {
			t.Errorf("the page does not show %q: %q", want, r.tt.Texts())
		}
	}
	if all := strings.Join(r.tt.Texts(), "\n"); strings.Count(all, "experimental.json") != 1 || strings.Contains(all, "No rules yet") {
		t.Errorf("the page shows %q", all)
	}
}

// A path is short on the page also when it holds a space or what parts a path
// from its reason, and the reason stays as the Daemon gave it.
func TestAPathOfAProblemIsShortWhateverItHolds(t *testing.T) {
	r := rulesRig(t, nil)
	r.daemon.rules.mu.Lock()
	r.daemon.rules.broken = []contract.Problem{
		{Path: "/Users/sam/My Notes/.gotato/rules/x.md", Why: "unclosed frontmatter"},
		{Path: "/Users/sam/a: b/.gotato/rules/x.md", Why: "permission denied"},
		{Path: "/Users/sam/a/.gotato", Why: "must not be a symlink"},
		{Path: "/Users/samuel/.gotato", Why: "must not be a symlink"},
		{Why: "the store is away"},
	}
	r.daemon.rules.mu.Unlock()
	r.app.rules.reload()
	r.until("the last problem shows", func() bool { return r.shows("the store is away.") })
	for _, want := range []string{
		"~/My Notes/.gotato/rules/x.md: unclosed frontmatter.", "~/a: b/.gotato/rules/x.md: permission denied.",
		"~/a/.gotato: must not be a symlink.", "/Users/samuel/.gotato: must not be a symlink.", "the store is away.",
	} {
		if !slices.Contains(r.tt.Texts(), want) {
			t.Errorf("the page does not show %q: %q", want, r.tt.Texts())
		}
	}
}

func TestSnapshotRules(t *testing.T) {
	page := func(kept []contract.AtomicRuleInfo, broken ...contract.Problem) *App {
		a := settingsApp(pageRules, new([]string), new([]string))
		a.spaces.list.hear(contract.WorkspaceList{Workspaces: []contract.WorkspaceInfo{taxesSpace()}})
		suggesting := contract.ExperimentalState{}
		suggesting.Flags.Remember = true
		a.rules.hear(rulesSaid{Rules: append([]contract.AtomicRuleInfo{}, kept...), Problems: broken, features: suggesting})
		return a
	}
	snap(t, "settings-rules-listed", snapWidth, 860, page(keptSample()).View)
	snap(t, "settings-rules-narrow", 640, 480, page(keptSample()).View)
	snap(t, "settings-rules-empty", snapWidth, snapHeight, page(nil).View)
	snap(t, "settings-rules-broken", snapWidth, 860, page(keptSample(), brokenSample()...).View)
	snap(t, "settings-rules-broken-narrow", 640, 480, page(keptSample(), brokenSample()...).View)
	flawed := page(nil, brokenSample()...)
	flawed.rules.learn(func(said rulesSaid) rulesSaid {
		said.features.Problems = []contract.Problem{flawedFeature}
		return said
	})
	snap(t, "settings-rules-broken-only", snapWidth, snapHeight, flawed.View)
}
