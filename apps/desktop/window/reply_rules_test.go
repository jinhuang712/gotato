package window

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/models"
)

// told is a notice the harness gives the model.
func (k *talk) told(kind string, parts ...wording.Text) {
	k.feed(core.NoticeCommitted{Header: k.head(), Message: models.Message{
		ID: models.MessageID(fmt.Sprint("notice-", k.number)), Role: models.RoleNotice, Notice: &models.NoticeInfo{Kind: kind},
		Parts: wording.Join("\n", parts...),
	}})
}

// answers ends the Run of the last message with a text.
func (k *talk) answers(text string) {
	k.says(text, 0)
	k.feed(core.RunEnded{Header: k.head(), Status: core.RunStatusCompleted})
	k.rest()
}

// ruleIn writes a rule of a folder to its file, and gives it as the harness
// tells the model of it.
func ruleIn(t *testing.T, folder, slug, text string, globs ...string) (rule wording.Text, path string) {
	t.Helper()
	path = filepath.Join(folder, ".gotato", "rules", slug+".md")
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	fact := wording.Rule{Key: contract.RuleKey("workspace", folder, slug), Slug: slug, Layer: "workspace", Path: path, Paths: globs}
	return wording.Tell(wording.Fact{Rule: &fact}, text), path
}

// ruleGone says that a rule of a folder was removed.
func ruleGone(folder, slug string) wording.Text {
	return wording.Tell(wording.Fact{Rule: &wording.Rule{Key: contract.RuleKey("workspace", folder, slug), Gone: true}}, "It was removed.")
}

func worksIn(folder string) wording.Text {
	return wording.Tell(wording.Fact{Place: &wording.Place{Folder: folder}}, folder)
}

// Each reply says what rules it was given: quietly while they are the same,
// plainly when they are others, and each opens its file. No notice of them
// stands in the conversation.
func TestAReplySaysWhatRulesItWasGiven(t *testing.T) {
	var opened []string
	k := newTalk(t)
	k.app.opener.open = func(path string) { opened = append(opened, path) }
	alpha, beta := filepath.Join(t.TempDir(), "alpha"), filepath.Join(t.TempDir(), "beta")
	owner, ownerFile := ruleIn(t, alpha, "owner", "Every `*.py` file names its **owner**.", "**/*.py")
	short, _ := ruleIn(t, alpha, "short", "Keep every reply short.")

	k.arrives("Start")
	k.told(contract.LetterWorkspaceContext, worksIn(alpha), owner)
	k.works(1)
	k.answers("Started.")
	k.wants("after the first reply", []string{"1 rule"}, []string{"Now working in alpha", "Rules changed"})

	k.arrives("Shorter")
	k.told(contract.LetterRulesChanged, wording.Plain("The rule short was added during this conversation."), short)
	k.answers("Fine.")
	k.wants("after a new rule", []string{"1 new rule", "1 rule"}, []string{"The rule short was added"})
	k.click("1 new rule")
	// Each row is a button, named by what it says and where it holds.
	added, held := "Keep every reply short.\nEverything in alpha\nNew", "Every *.py file names its owner.\nPython files in alpha"
	if all := strings.Join(k.tt.Texts(), "\n"); !strings.Contains(all, added) || strings.Index(all, held) < strings.Index(all, added) {
		t.Fatalf("the list shows %q", k.tt.Texts())
	}
	k.click("Every *.py file names its owner., Python files in alpha")
	if !slices.Equal(opened, []string{ownerFile}) || k.shows("Python files in alpha") {
		t.Errorf("opened %q and shows %q", opened, k.tt.Texts())
	}

	k.arrives("Go on there")
	k.told(contract.LetterWorkspaceContext, wording.Tell(wording.Fact{Update: true}, "An update."), worksIn(beta))
	k.told(contract.LetterRulesChanged, ruleGone(alpha, "owner"), ruleGone(alpha, "short"))
	k.answers("Moved.")
	if !k.shows("Now working in beta\nGo on there") {
		t.Errorf("the message says no new folder: %q", k.tt.Texts())
	}
	k.click("Rules changed")
	if !k.shows("Left behind in alpha") {
		t.Errorf("the list shows %q", k.tt.Texts())
	}
}

// A rule whose file is gone opens nothing.
func TestARuleWithNoFileIsNoButton(t *testing.T) {
	k := newTalk(t)
	k.app.opener.open = func(path string) { t.Errorf("opened %q", path) }
	alpha := t.TempDir()
	short, path := ruleIn(t, alpha, "short", "Keep every reply short.")
	k.arrives("Start")
	k.told(contract.LetterWorkspaceContext, worksIn(alpha), short)
	k.works(1)
	k.answers("Started.")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	k.click("1 rule")
	if err := k.tt.Click("Keep every reply short."); err != nil {
		t.Fatal(err)
	}
}

func TestOnlyAFileOfMarkdownIsOpenedAsARule(t *testing.T) {
	r := newRig(t)
	r.app.opener.open = func(string) {}
	dir := t.TempDir()
	for name, want := range map[string]bool{"rule.md": true, "AGENTS.MD": true, "run.command": false, "tool.app": false} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if got := r.app.opener.opensRule(path); got != want {
			t.Errorf("opens %s = %v, want %v", name, got, want)
		}
	}
	bundle := filepath.Join(dir, "folder.md")
	if err := os.Mkdir(bundle, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{bundle, "rule.md", filepath.Join(dir, "missing.md")} {
		if r.app.opener.opensRule(path) {
			t.Errorf("opens %s", path)
		}
	}
}

func TestWhereARuleHoldsInWords(t *testing.T) {
	a := sampleApp()
	a.spaces.list.hear(contract.WorkspaceList{Workspaces: []contract.WorkspaceInfo{{ID: "w", Name: "Payments", Dir: "/cfg/workspaces/w"}}})
	in := func(folder string, layer string, paths ...string) timeline.Rule {
		return timeline.Rule{Slug: "x", Layer: layer, Path: folder + "/.gotato/rules/x.md", Paths: paths}
	}
	for want, r := range map[string]timeline.Rule{
		"Every project":                         {Slug: "x", Layer: contract.RuleScopeGlobal, Path: "/cfg/rules/x.md"},
		"Go files in every project":             {Slug: "x", Layer: contract.RuleScopeGlobal, Path: "/cfg/rules/x.md", Paths: []string{"*.go"}},
		"Everything in alpha":                   in("/work/alpha", "workspace"),
		"Everything in Payments":                in("/cfg/workspaces/w", "workspace"),
		"TypeScript files in alpha":             in("/work/alpha", "folder", "**/*.ts", "**/*.tsx"),
		"Go and Python files in alpha":          in("/work/alpha", "folder", "**/*.go", "**/*.py"),
		"Files matching docs/**, *.go in alpha": in("/work/alpha", "folder", "docs/**", "*.go"),
		"From AGENTS.md, for every project":     {Layer: contract.RuleScopeGlobal, Path: "/cfg/AGENTS.md"},
		"From AGENTS.md in alpha":               {Layer: contract.RuleScopeWorkspace, Path: "/work/alpha/AGENTS.md"},
		"Left behind in alpha":                  {Slug: "x", Path: "/work/alpha/.gotato/rules/x.md", State: timeline.RuleLeft},
		"No longer holds":                       {Slug: "x", Path: "/work/alpha/.gotato/rules/x.md", State: timeline.RuleDropped},
	} {
		if got := a.ruleHolds(r); got != want {
			t.Errorf("holds = %q, want %q", got, want)
		}
	}
}

func TestWhereAConversationWorksInWords(t *testing.T) {
	a := sampleApp()
	for want, to := range map[string]*timeline.Place{
		"": nil, "Now working without a folder": {}, "Now working in Payments": {Folder: "/cfg/workspaces/w", Name: "Payments"}, "Now working in beta": {Folder: "/work/beta"},
	} {
		if got := a.movedWords(to); got != want {
			t.Errorf("moved to %+v = %q, want %q", to, got, want)
		}
	}
}

// replyRulesSample are the rules of a reply with each thing that can become of
// one, in a folder with their files.
func replyRulesSample(t *testing.T) []timeline.Rule {
	t.Helper()
	alpha, beta := filepath.Join(t.TempDir(), "alpha"), filepath.Join(t.TempDir(), "beta")
	rule := func(folder, slug string, state timeline.RuleState, text string, paths ...string) timeline.Rule {
		_, path := ruleIn(t, folder, slug, "", text)
		return timeline.Rule{Slug: slug, Layer: contract.RuleScopeWorkspace, Path: path, Text: text, State: state, Paths: paths}
	}
	file := filepath.Join(beta, "AGENTS.md")
	const instructions = "# How we work\n\nBuild with make.\n\nRun the tests before a commit, and say which of them failed.\n\nKeep the change log."
	list := []timeline.Rule{
		rule(beta, "push", timeline.RuleHeld, "Ask before every `git push`."),
		{Layer: contract.RuleScopeWorkspace, Path: file, Text: instructions},
		rule(beta, "receipts", timeline.RuleNew,
			"Keep the first name of each receipt when you move it, and write the new one beside it in the list of the month.\n\n"+
				"- The list is a table with the date, both names and the amount.\n"+
				"- Sort it by date, with the newest on top, and add the sum of the month under it.",
			"docs/**", "receipts/2026/**/*.pdf", "receipts/archive/**/*.pdf"),
		rule(beta, "owner", timeline.RuleChanged, "Every `*.py` file names its **owner**.", "**/*.py"),
		rule(alpha, "short", timeline.RuleLeft, "Keep every reply short."),
		rule(beta, "emoji", timeline.RuleDropped, "Never use emoji in replies."),
	}
	if err := os.WriteFile(file, []byte(instructions), 0o600); err != nil {
		t.Fatal(err)
	}
	return list
}

// The rules of a reply: the button of a reply with the rules of the one before
// it and of one with others, and its list, which scrolls once it is long.
func TestSnapshotReplyRules(t *testing.T) {
	all := replyRulesSample(t)
	draw := func(name string, size image.Point, rules []timeline.Rule, press func(tt *ui.Tester)) {
		t.Helper()
		a, cv := sampleConversation(t, nil)
		a.opener.open = func(string) {}
		for _, it := range cv.live.Peek().Items() {
			it.Rules = rules
		}
		snapEach(t, "reply-rules-"+name, size, a.View, func(tt *ui.Tester) {
			settle(tt)
			press(tt)
		})
	}
	click := func(label string) func(tt *ui.Tester) {
		return func(tt *ui.Tester) {
			if err := tt.Click(label); err != nil {
				t.Fatalf("%v: %q", err, tt.Texts())
			}
			settle(tt)
		}
	}
	size := image.Pt(snapWidth, snapHeight)
	draw("held", size, all[:2], nothing)
	draw("changed", size, all, nothing)
	draw("held-open", size, all[:2], click("2 rules"))
	draw("open", size, all, click("Rules changed"))
	draw("gone-open", size, all[3:], click("Rules changed"))
	draw("open-hover", size, all, func(tt *ui.Tester) {
		click("Rules changed")(tt)
		if err := tt.Hover("Every *.py file names its owner."); err != nil {
			t.Fatal(err)
		}
	})
	draw("open-narrow", image.Pt(640, snapHeight), all, click("Rules changed"))
}
