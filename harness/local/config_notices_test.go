package local_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// skillText is a SKILL.md of name whose instructions are body.
func skillText(name, body string) string {
	return "---\nname: " + name + "\ndescription: The " + name + " skill.\n---\n" + body + "\n"
}

// through is a call the model makes with call.
func through(t *testing.T, id models.ToolCallID, tool string, arguments any) models.ToolCall {
	t.Helper()
	return call(t, id, models.CallToolName, map[string]any{"name": tool, "parameters": arguments})
}

// configNotices returns the notices of a changed configuration in a request.
func configNotices(request models.ModelRequest) []string {
	var out []string
	for _, message := range request.Messages {
		text := models.TextOf(message)
		if message.Role == models.RoleNotice && (strings.HasPrefix(text, "<system:rules_changed>") || strings.HasPrefix(text, "<system:skill_changed>")) {
			out = append(out, text)
		}
	}
	return out
}

// A rule file or a loaded skill that changed between two Runs is told to the
// model of the next Run once, also when another Daemon starts that Run. A
// skill the model never loaded is not told, nor is a Run with no change.
func TestAChangedRuleOrLoadedSkillIsToldOnce(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(
		testkit.ToolCalls(through(t, "call-1", contract.SkillTool("note"), nil)),
		testkit.Text("one"), testkit.Text("two"), testkit.Text("three"), testkit.Text("four"), testkit.Text("five"),
	)
	cfg, workspace := desk(t, model)
	rules := filepath.Join(workspace, "AGENTS.md")
	skill := func(name string) string { return filepath.Join(workspace, ".gotato", "skills", name, "SKILL.md") }
	for _, name := range []string{"note", "other"} {
		if err := os.MkdirAll(filepath.Dir(skill(name)), 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, skill(name), skillText(name, "first"))
	}
	s := start(t, cfg)
	session, err := s.client.NewSession(context.Background(), contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	var told []string
	next := func(step string, calls int, want ...string) {
		t.Helper()
		s.run(session.ID, step, model, calls)
		told = append(told, want...)
		requests := model.Requests()
		if got := configNotices(requests[len(requests)-1]); !slices.Equal(got, told) {
			t.Fatalf("%s: the model read\n%q\nwant\n%q", step, got, told)
		}
	}
	next("the first Run", 2)
	write(t, skill("other"), skillText("other", "the second text"))
	next("a skill that was not loaded changed", 3)
	write(t, rules, "Write every note in French.\n")
	write(t, skill("note"), skillText("note", "the second text"))
	s.close()
	s = start(t, cfg)
	defer func() { s.close() }()
	next("a rule and a loaded skill changed, and the Daemon", 4,
		"<system:rules_changed>The rules in "+rules+" were changed during this conversation. "+
			"The replies above were given the earlier rules, which said something else.\n"+
			"<instructions layer=\"workspace\" path=\""+rules+"\">Write every note in French.</instructions></system:rules_changed>",
		"<system:skill_changed>The skill note was changed after you loaded it, so its text above is out of date.</system:skill_changed>")
	next("nothing changed", 5)
	if err := os.Remove(rules); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Dir(skill("note"))); err != nil {
		t.Fatal(err)
	}
	next("the rule and the skill were removed", 6,
		"<system:rules_changed>The rules in "+rules+" were removed during this conversation. "+
			"The replies above were given the earlier rules, which said something else. Those rules no longer apply.</system:rules_changed>",
		"<system:skill_changed>The skill note was removed after you loaded it, so its text above is out of date.</system:skill_changed>")
}

// A Session that goes back to before a change is told of it again, since the
// notice was left behind and the Context holds the skill's earlier text. Going
// back once more writes the notices anew and not a second time, and so does a
// fork from there.
func TestGoingBackTellsAChangeLeftBehind(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(
		testkit.ToolCalls(through(t, "call-1", contract.SkillTool("note"), nil)),
		testkit.Text("one"), testkit.Text("two"), testkit.Text("three"), testkit.Text("four"), testkit.Text("five"), testkit.Text("six"), testkit.Text("seven"),
	)
	cfg, workspace := desk(t, model)
	skill := filepath.Join(workspace, ".gotato", "skills", "note", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(skill), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, skill, skillText("note", "first"))
	s := start(t, cfg)
	defer s.close()
	session, err := s.client.NewSession(context.Background(), contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	// told checks how many notices of a change the last request held.
	told := func(step string, want int) {
		t.Helper()
		request, _ := model.LastRequest()
		if got := configNotices(request); len(got) != want {
			t.Fatalf("%s: the model read %d notices of a change, want %d:\n%q", step, len(got), want, got)
		}
	}
	// back sends text in place of the message before.
	back := func(text, before string, calls int) {
		t.Helper()
		request, _ := model.LastRequest()
		at := slices.IndexFunc(request.Messages, func(m models.Message) bool { return m.Role == models.RoleUser && models.TextOf(m) == before })
		if at < 0 {
			t.Fatalf("the last request held no message %q", before)
		}
		s.prompt(session.ID, contract.Prompt{Text: text, Before: string(request.Messages[at].ID)}, model, calls)
	}
	s.run(session.ID, "first", model, 2)
	s.run(session.ID, "second", model, 3)
	write(t, filepath.Join(workspace, "AGENTS.md"), "Write every note in French.\n")
	write(t, skill, skillText("note", "the second text"))
	s.run(session.ID, "third", model, 4)
	told("after the change", 2)
	back("another second", "second", 5)
	told("back to before the change", 2)
	back("a third second", "another second", 6)
	told("back once more", 2)
	request, _ := model.LastRequest()
	at := slices.IndexFunc(request.Messages, func(m models.Message) bool { return models.TextOf(m) == "a third second" })
	s.run(session.ID, "go on", model, 7)
	told("the next Run", 2)
	fork, err := s.client.Fork(context.Background(), session.ID, contract.Fork{Before: string(request.Messages[at].ID)})
	if err != nil {
		t.Fatalf("Fork: %v", err)
	}
	s.run(fork.ID, "in a fork", model, 8)
	told("a fork from before the change", 2)
}

// A fork into another workspace tells the model its new workspace and runs
// sandbox tools against the new directory while keeping prior history.
func TestAForkIntoAnotherWorkspaceTellsTheModel(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(
		testkit.Text("in A"),
		testkit.ToolCalls(call(t, "read-b", contract.ToolRead, contract.ReadArgs{Path: "note.txt"})),
		testkit.Text("read B"),
	)
	cfg, workspaceA := desk(t, model)
	workspaceB := t.TempDir()
	write(t, filepath.Join(workspaceA, "note.txt"), "from-A\n")
	write(t, filepath.Join(workspaceB, "note.txt"), "from-B\n")
	write(t, filepath.Join(workspaceB, "AGENTS.md"), "Workspace B rules.\n")
	s := start(t, cfg)
	defer s.close()

	session, err := s.client.NewSession(context.Background(), contract.NewSession{Workspace: workspaceA})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	s.run(session.ID, "start", model, 1)

	fork, err := s.client.Fork(context.Background(), session.ID, contract.Fork{Workspace: workspaceB, Title: "Test B"})
	if err != nil {
		t.Fatalf("Fork: %v", err)
	}
	if fork.Workspace != workspaceB || fork.Title != "Test B" {
		t.Fatalf("fork = %+v, want workspace %s title Test B", fork, workspaceB)
	}
	s.run(fork.ID, "read note", model, 3)

	request, _ := model.LastRequest()
	var sawWorkspaceB, sawFromB bool
	for _, m := range request.Messages {
		text := models.TextOf(m)
		if m.Role == models.RoleNotice && strings.Contains(text, "<system:workspace_context>") && strings.Contains(text, workspaceB) {
			sawWorkspaceB = true
		}
		if m.Role == models.RoleToolResult && strings.Contains(text, "from-B") {
			sawFromB = true
		}
	}
	if !sawWorkspaceB || !sawFromB {
		t.Fatalf("sawWorkspaceB=%v sawFromB=%v in %+v", sawWorkspaceB, sawFromB, request.Messages)
	}
}

// A mid-Run fork cut at Run 2's prompt before a pending rules_changed notice
// committed still regenerates that rules_changed notice on its next Run.
func TestMidRunForkBeforePendingRulesNoticeRegeneratesIt(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.Text("one"), testkit.Text("two"), testkit.Text("three"))
	cfg, workspace := desk(t, model)
	rules := filepath.Join(workspace, "AGENTS.md")
	write(t, rules, "Rule v1.\n")
	s := start(t, cfg)
	defer s.close()

	session, err := s.client.NewSession(context.Background(), contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	s.run(session.ID, "first", model, 1)
	write(t, rules, "Rule v2.\n")
	s.run(session.ID, "second", model, 2)

	events, err := s.local.Harness.Runner().Events(context.Background(), session.ID)
	if err != nil {
		t.Fatal(err)
	}
	var secondPromptSeq uint64
	for _, ev := range events {
		if mc, ok := ev.(core.MessageCommitted); ok && models.TextOf(mc.Message) == "second" {
			secondPromptSeq = mc.Number
		}
	}
	if secondPromptSeq == 0 {
		t.Fatal("missing second prompt event")
	}
	fork, err := s.client.Fork(context.Background(), session.ID, contract.Fork{At: secondPromptSeq})
	if err != nil {
		t.Fatalf("Fork at %d: %v", secondPromptSeq, err)
	}
	s.run(fork.ID, "continue", model, 3)
	request, _ := model.LastRequest()
	if got := configNotices(request); len(got) != 1 || !strings.Contains(got[0], "Rule v2.") {
		t.Fatalf("mid-run fork config notices = %q, want updated Rule v2.", got)
	}
}
