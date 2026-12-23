package local_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/internal/testkit"
)

// A Client reads from the Events which rules each reply was given and where
// the Session worked, as the harness writes both: from files of instructions
// and rules, their edits, and a change of folder.
func TestAClientReadsTheRulesOfEachReply(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := testkit.NewFakeModel(
		testkit.ToolCalls(call(t, "w1", contract.ToolWrite, contract.WriteArgs{Path: "a.py", Content: "x\n"})),
		testkit.Text("one"), testkit.Text("two"), testkit.Text("three"), testkit.Text("four"), testkit.Text("five"),
	)
	cfg, alpha := desk(t, model)
	beta := t.TempDir()
	rule := func(dir, slug, text string) string {
		path := filepath.Join(dir, "rules", slug+".md")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		write(t, path, text)
		return path
	}
	write(t, filepath.Join(cfg.GlobalDir, "AGENTS.md"), "Be kind.\n")
	rule(cfg.GlobalDir, "emoji", "---\npriority: high\n---\nNo emoji.\n\nNone at all.\n")
	owner := rule(filepath.Join(alpha, ".gotato"), "owner", "---\npaths: [\"**/*.py\"]\n---\nStart with \"an owner\" <line>.\n")
	write(t, filepath.Join(beta, "AGENTS.md"), "Be quick.\n\nAnd brief.\n")

	s := start(t, cfg)
	defer s.close()
	session, err := s.client.NewSession(ctx, contract.NewSession{Workspace: alpha})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	move := func(to contract.SetSessionWorkspace) {
		if _, err := s.client.SetSessionWorkspace(ctx, session.ID, to); err != nil {
			t.Fatalf("SetSessionWorkspace(%+v): %v", to, err)
		}
	}
	s.run(session.ID, "1", model, 2)
	rule(filepath.Join(alpha, ".gotato"), "short", "Keep it short.\n")
	s.run(session.ID, "2", model, 3)
	move(contract.SetSessionWorkspace{Workspace: beta})
	s.run(session.ID, "3", model, 4)
	taxes, err := s.client.NewWorkspace(ctx, contract.NewWorkspace{Name: "Taxes <2026>", Folders: []string{alpha}})
	if err != nil {
		t.Fatalf("NewWorkspace: %v", err)
	}
	move(contract.SetSessionWorkspace{Workspace: taxes.Dir})
	s.run(session.ID, "4", model, 5)
	move(contract.SetSessionWorkspace{Detach: true})
	s.run(session.ID, "5", model, 6)

	state := s.shown(session.ID)
	want := map[string][]string{
		"one":   {"AGENTS.md", "AGENTS.md", "emoji", "owner"},
		"two":   {"AGENTS.md", "AGENTS.md", "emoji", "owner", "short new"},
		"three": {"AGENTS.md", "AGENTS.md left", "emoji", "owner left", "short left", "AGENTS.md new"},
		"four":  {"AGENTS.md", "emoji", "AGENTS.md left", "AGENTS.md new", "short new"},
		"five":  {"AGENTS.md", "emoji", "AGENTS.md left", "short left"},
	}
	moved := map[string]*timeline.Place{"1": nil, "2": nil, "3": {Folder: beta}, "4": {Folder: taxes.Dir, Name: "Taxes <2026>"}, "5": {}}
	for _, it := range state.Items() {
		switch it.Kind {
		case timeline.ItemUser:
			if got, want := it.Moved, moved[it.Text]; (got == nil) != (want == nil) || got != nil && *got != *want {
				t.Errorf("message %s moved the Session to %+v, want %+v", it.Text, got, want)
			}
		case timeline.ItemReply:
			if got := rulesOf(it); !slices.Equal(got, want[it.Text]) {
				t.Errorf("reply %s was given %q, want %q", it.Text, got, want[it.Text])
			}
		case timeline.ItemNotice:
			t.Errorf("a notice stands in the conversation: %s: %q", it.NoticeKind, it.Text)
		}
	}
	wantRuleTexts(t, state, owner)
}

// wantRuleTexts fails unless the last reply reads its global rules whole, and
// the first reply the rule for some files, which is the file owner.
func wantRuleTexts(t *testing.T, state *timeline.State, owner string) {
	t.Helper()
	first := state.Items()[len(state.Items())-1].Rules
	if first[0].Layer != contract.RuleScopeGlobal || first[0].Text != "Be kind." || first[1].Text != "No emoji.\n\nNone at all." {
		t.Errorf("the rules read as %+v", first)
	}
	i := slices.IndexFunc(state.Items(), func(it *timeline.Item) bool { return it.Text == "one" })
	got := state.Items()[i].Rules[3]
	scoped := slices.Equal(got.Paths, []string{"**/*.py"}) && got.Layer == contract.RuleScopeWorkspace
	if got.Path != owner || got.Text != "Start with \"an owner\" <line>." || !scoped {
		t.Errorf("the rule for some files reads as %+v", got)
	}
}

// rulesOf names the rules an Item was given, each with its state.
func rulesOf(it *timeline.Item) []string {
	var out []string
	for _, r := range it.Rules {
		name := r.Slug
		if name == "" {
			name = filepath.Base(r.Path)
		}
		if r.State != timeline.RuleHeld {
			name += " " + string(r.State)
		}
		out = append(out, name)
	}
	return out
}

// shown is a Session as a Client shows it.
func (s *served) shown(session string) *timeline.State {
	s.t.Helper()
	events, err := s.local.Runner().Events(context.Background(), session)
	if err != nil {
		s.t.Fatalf("Events: %v", err)
	}
	state := timeline.New()
	for _, e := range events {
		state.Apply(e)
	}
	return state
}
