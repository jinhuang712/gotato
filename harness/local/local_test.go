package local_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/local"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// waitFor is how long a test polls for a state before it fails.
const waitFor = 5 * time.Second

// pollEvery is how often a test looks at a state it waits for.
const pollEvery = 5 * time.Millisecond

// A Session that left memory sends what it would have sent from memory. The
// harness ends, another starts on the same directories, and the next request
// begins with every Message of the request before it, under the same
// instruction and the same tools: the provider's cache follows the request,
// which is built from the Record, so a Session held in memory keeps no cache
// warm.
func TestARequestAfterARestartExtendsTheOneBeforeIt(t *testing.T) {
	model := testkit.NewFakeModel(
		testkit.ToolCalls(call(t, "call-1", contract.ToolRead, contract.ReadArgs{Path: "note.txt"})),
		testkit.Text("one"),
		testkit.Text("two"),
		testkit.Text("three"),
	)
	cfg, workspace := desk(t, model)
	write(t, filepath.Join(workspace, "note.txt"), "a note\n")

	first := start(t, cfg)
	session, err := first.client.NewSession(context.Background(), contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	first.run(session.ID, "read the note", model, 2)
	first.run(session.ID, "again", model, 3)
	first.close()

	second := start(t, cfg)
	second.run(session.ID, "once more", model, 4)
	second.close()

	requests := model.Requests()
	if len(requests[0].Tools) == 0 || requests[0].SystemInstructions == "" {
		t.Fatalf("the first request carries %d tools and an instruction of %d bytes, want both", len(requests[0].Tools), len(requests[0].SystemInstructions))
	}
	for i, step := range []string{"a tool result, in memory", "the next Run, in memory", "the next Run, after a restart"} {
		before, after := requests[i], requests[i+1]
		if after.SystemInstructions != before.SystemInstructions {
			t.Errorf("%s: the instruction changed:\n%s\nwas\n%s", step, after.SystemInstructions, before.SystemInstructions)
		}
		if got, want := asJSON(t, after.Tools), asJSON(t, before.Tools); got != want {
			t.Errorf("%s: the tools changed:\n%s\nwas\n%s", step, got, want)
		}
		if len(after.Messages) <= len(before.Messages) {
			t.Fatalf("%s: %d Messages after %d, want more", step, len(after.Messages), len(before.Messages))
		}
		if got, want := asJSON(t, after.Messages[:len(before.Messages)]), asJSON(t, before.Messages); got != want {
			t.Errorf("%s: the request does not begin with the one before it:\n%s\nwas\n%s", step, got, want)
		}
	}
}

// A rule and a skill changed while a Run is under way count at the next Run
// and not in this one: the Agent itself rewrites the Workspace's rule file and
// adds a skill in its first Turn, its second Turn still carries the
// instruction the Run started with, and the Run after it carries the new
// rule and lists the new skill, with no reload asked for.
func TestARuleChangedDuringARunCountsAtTheNextRun(t *testing.T) {
	const newRule, newSkill = "Write every note in French.", "translate"
	skill := "---\nname: " + newSkill + "\ndescription: Translate a note.\n---\nTranslate it.\n"
	model := testkit.NewFakeModel(
		testkit.ToolCalls(
			call(t, "call-1", contract.ToolWrite, contract.WriteArgs{Path: "AGENTS.md", Content: newRule + "\n"}),
			call(t, "call-2", contract.ToolWrite, contract.WriteArgs{Path: filepath.Join(".gotato", "skills", newSkill, "SKILL.md"), Content: skill}),
		),
		testkit.Text("changed"),
		testkit.Text("seen"),
	)
	cfg, workspace := desk(t, model)

	s := start(t, cfg)
	session, err := s.client.NewSession(context.Background(), contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	s.run(session.ID, "change the rule", model, 2)
	s.run(session.ID, "what now", model, 3)
	s.close()

	for _, name := range []string{"AGENTS.md", filepath.Join(".gotato", "skills", newSkill, "SKILL.md")} {
		if _, err := os.Stat(filepath.Join(workspace, name)); err != nil {
			t.Fatalf("the Agent did not write %s: %v", name, err)
		}
	}
	requests := model.Requests()
	began, sameRun, nextRun := requests[0].SystemInstructions, requests[1].SystemInstructions, requests[2].SystemInstructions
	if !strings.Contains(began, workspaceRule) {
		t.Fatalf("the Run began without the Workspace's rule:\n%s", began)
	}
	if sameRun != began {
		t.Errorf("the instruction changed inside the Run:\n%s\nwas\n%s", sameRun, began)
	}
	if !strings.Contains(nextRun, newRule) || strings.Contains(nextRun, workspaceRule) {
		t.Errorf("the next Run does not carry the new rule in place of the old one:\n%s", nextRun)
	}
	if !strings.Contains(nextRun, "- "+newSkill+": Translate a note.") {
		t.Errorf("the next Run does not list the new skill:\n%s", nextRun)
	}
}

// The files a Session's commands left go with the Session. A background task
// logs into the Session's Scratchpad; once the Session is deleted the task is
// stopped and the folder is gone.
func TestADeletedSessionTakesItsScratchpadWithIt(t *testing.T) {
	model := testkit.NewFakeModel(
		testkit.ToolCalls(call(t, "call-1", contract.ToolBash, contract.BashArgs{Command: "sleep 60", Background: true})),
		testkit.Text("started"),
	)
	cfg, workspace := desk(t, model)
	s := start(t, cfg)
	defer s.close()
	ctx := context.Background()
	session, err := s.client.NewSession(ctx, contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	s.run(session.ID, "start a server", model, 2)
	scratch := filepath.Join(cfg.DataDir, "scratch", session.ID)
	if entries, err := os.ReadDir(scratch); err != nil || len(entries) != 1 {
		t.Fatalf("the Scratchpad holds %d files (%v), want the log of 1 task", len(entries), err)
	}
	if n := s.local.Leases().Tasks; n != 1 {
		t.Fatalf("%d tasks run, want 1", n)
	}
	if err := s.client.Delete(ctx, session.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	eventually(t, "the Scratchpad to go and its task to stop", func() bool {
		_, err := os.Stat(scratch)
		return os.IsNotExist(err) && s.local.Leases().Tasks == 0
	})
}

// With no data directory the Scratchpads live in a temporary directory, and
// Close removes it.
func TestCloseRemovesATemporaryScratchDirectory(t *testing.T) {
	cfg, _ := desk(t, testkit.NewFakeModel(testkit.Text("unused")))
	cfg.DataDir = ""
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	scratch := func() []string {
		found, err := filepath.Glob(filepath.Join(temp, "gotato-scratch-*"))
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	l, err := local.New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if n := len(scratch()); n != 1 {
		t.Fatalf("%d temporary scratch directories, want 1", n)
	}
	if err := l.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if left := scratch(); len(left) != 0 {
		t.Fatalf("Close left %v", left)
	}
}

// A long output of a command reaches the model with its start and its end.
// The shell tool keeps both within what the runtime leaves in a Context, so
// nothing cuts the result a second time, and the file the result names, in
// the Session's Scratchpad, holds the whole output.
func TestALongOutputReachesTheModelWithItsStartAndItsEnd(t *testing.T) {
	model := testkit.NewFakeModel(
		testkit.ToolCalls(call(t, "call-1", contract.ToolBash, contract.BashArgs{Command: "for i in $(seq 1 1000); do printf '%099d\\n' $i; done"})),
		testkit.Text("counted"),
	)
	cfg, workspace := desk(t, model)
	s := start(t, cfg)
	defer s.close()
	session, err := s.client.NewSession(context.Background(), contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	s.run(session.ID, "print 1,000 lines of 100 bytes", model, 2)

	results := testkit.ToolResults(model.Requests()[1])
	if len(results) != 1 {
		t.Fatalf("the model was sent %d tool results, want 1", len(results))
	}
	text := results[0]
	if !strings.HasPrefix(text, strings.Repeat("0", 98)+"1\n") || !strings.HasSuffix(text, "\n"+strings.Repeat("0", 95)+"1000\n") {
		t.Fatalf("the model was sent %d bytes without the start or the end of the output:\n%.80s\n...\n%s", len(text), text, text[max(0, len(text)-80):])
	}
	_, rest, _ := strings.Cut(text, "All of it: ")
	saved, _, _ := strings.Cut(rest, "]")
	if got, want := filepath.Dir(saved), filepath.Join(cfg.DataDir, "scratch", session.ID); got != want {
		t.Fatalf("the result names a file in %q, want one in the Scratchpad %q", got, want)
	}
	whole, err := os.ReadFile(saved)
	if err != nil || strings.Count(string(whole), "\n") != 1000 {
		t.Fatalf("the saved file holds %d lines (%v), want 1000", strings.Count(string(whole), "\n"), err)
	}
}

// A read of a long file reaches the model whole, from the file's first line to
// the closing line that gives the offset to read on from: its result stays
// within a page, so the runtime does not move it out of the Context.
func TestALongReadReachesTheModelWithItsContinuation(t *testing.T) {
	model := testkit.NewFakeModel(
		testkit.ToolCalls(call(t, "call-1", contract.ToolRead, contract.ReadArgs{Path: "long.txt"})),
		testkit.Text("read"),
	)
	cfg, workspace := desk(t, model)
	var file strings.Builder
	for i := 1; i <= 3000; i++ {
		fmt.Fprintf(&file, "line %04d %s\n", i, strings.Repeat("x", 27))
	}
	write(t, filepath.Join(workspace, "long.txt"), file.String())
	s := start(t, cfg)
	defer s.close()
	session, err := s.client.NewSession(context.Background(), contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	s.run(session.ID, "read the long file", model, 2)

	results := testkit.ToolResults(model.Requests()[1])
	if len(results) != 1 {
		t.Fatalf("the model was sent %d tool results, want 1", len(results))
	}
	text := results[0]
	if strings.Contains(text, "read_result") || !strings.HasPrefix(text, "line 0001 ") {
		t.Fatalf("the model was sent %d bytes, moved out of the Context or without the start:\n%.80s\n...\n%s", len(text), text, text[max(0, len(text)-120):])
	}
	body, note, _ := strings.Cut(text, "\n[Lines 1-")
	var last int
	if _, err := fmt.Sscanf(note, "%d of 3000. Read on with offset=%d.]", &last, new(int)); err != nil {
		t.Fatalf("the result does not end with a continuation line (%v):\n%s", err, text[max(0, len(text)-120):])
	}
	if want := fmt.Sprintf("[Lines 1-%d of 3000. Read on with offset=%d.]", last, last+1); !strings.HasSuffix(text, want) {
		t.Fatalf("the result ends %q, want a line %q", text[max(0, len(text)-60):], want)
	}
	if !strings.HasSuffix(body, fmt.Sprintf("line %04d %s", last, strings.Repeat("x", 27))) || last >= 3000 {
		t.Fatalf("the last line of the text is not line %d of the file", last)
	}
}

// Two Sessions of one Workspace each write a file to the Scratchpad their
// command names by the variable, and each file lands in its own Session's
// folder, while the two first requests carry the same instruction and the same
// tools: the instruction names the variable and never a Session.
func TestTwoSessionsOfOneWorkspaceKeepTheirFilesApartUnderOneInstruction(t *testing.T) {
	model := testkit.NewFakeModel(
		testkit.ToolCalls(call(t, "call-1", contract.ToolBash, contract.BashArgs{Command: `echo first > "$` + contract.ScratchpadEnv + `/note.txt"`})),
		testkit.Text("kept"),
		testkit.ToolCalls(call(t, "call-2", contract.ToolBash, contract.BashArgs{Command: `echo second > "$` + contract.ScratchpadEnv + `/note.txt"`})),
		testkit.Text("kept"),
	)
	cfg, workspace := desk(t, model)
	s := start(t, cfg)
	defer s.close()
	var ids []string
	for i, word := range []string{"first", "second"} {
		session, err := s.client.NewSession(context.Background(), contract.NewSession{Workspace: workspace})
		if err != nil {
			t.Fatalf("NewSession: %v", err)
		}
		ids = append(ids, session.ID)
		s.run(session.ID, "keep a note, "+word, model, 2*(i+1))
	}
	for i, word := range []string{"first", "second"} {
		file := filepath.Join(cfg.DataDir, "scratch", ids[i], "note.txt")
		if got, err := os.ReadFile(file); err != nil || string(got) != word+"\n" {
			t.Errorf("%s reads %q (%v), want %q", file, got, err, word+"\n")
		}
	}
	requests := model.Requests()
	one, two := requests[0], requests[2]
	if one.SystemInstructions != two.SystemInstructions {
		t.Errorf("the instructions differ:\n%s\nand\n%s", one.SystemInstructions, two.SystemInstructions)
	}
	if got, want := asJSON(t, one.Tools), asJSON(t, two.Tools); got != want {
		t.Errorf("the tools differ:\n%s\nand\n%s", got, want)
	}
	if !strings.Contains(one.SystemInstructions, "$"+contract.ScratchpadEnv) {
		t.Errorf("the instruction does not name $%s:\n%s", contract.ScratchpadEnv, one.SystemInstructions)
	}
	for _, id := range ids {
		if strings.Contains(one.SystemInstructions, id) {
			t.Errorf("the instruction names the Session %s", id)
		}
	}
}

// workspaceRule is the rule a desk's Workspace starts with.
const workspaceRule = "This folder holds notes."

// desk makes the directories of a local harness with a test key, a rule of
// the Global layer and a rule of the Workspace, and returns the Config of a
// harness on them whose every model is model, and the Workspace.
func desk(t *testing.T, model models.Model) (cfg local.Config, workspace string) {
	t.Helper()
	data, global, workspace := t.TempDir(), t.TempDir(), t.TempDir()
	write(t, filepath.Join(global, contract.KeyFile), "ANTHROPIC_API_KEY=test-key\n")
	write(t, filepath.Join(global, contract.ModelsFile), `{"default": {"model": "anthropic/claude-haiku-5-5", "effort": "xhigh"}}`)
	write(t, filepath.Join(global, "AGENTS.md"), "Answer in one line.\n")
	write(t, filepath.Join(workspace, "AGENTS.md"), workspaceRule+"\n")
	return local.Config{
		DataDir: data, GlobalDir: global, Version: "test",
		NewModel: func(string, string) (models.Model, error) { return model, nil },
	}, workspace
}

// call is a Tool Call of the tool with arguments.
func call(t *testing.T, id models.ToolCallID, tool string, arguments any) models.ToolCall {
	t.Helper()
	raw, err := json.Marshal(arguments)
	if err != nil {
		t.Fatal(err)
	}
	return models.ToolCall{ID: id, ToolID: tool, Arguments: raw}
}

// served is one local harness behind an HTTP server, and a Client of it.
type served struct {
	t      *testing.T
	local  *local.Local
	server *httptest.Server
	client *client.Client
}

// start assembles a local harness and serves it.
func start(t *testing.T, cfg local.Config) *served {
	t.Helper()
	l, err := local.New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	server := httptest.NewServer(l.Handler())
	return &served{t: t, local: l, server: server, client: client.New(client.Config{BaseURL: server.URL})}
}

// run sends a Prompt and waits until the model was called calls times in all
// and no Run is left.
func (s *served) run(session, text string, model *testkit.FakeModel, calls int) {
	s.t.Helper()
	s.prompt(session, contract.Prompt{Text: text}, model, calls)
}

// prompt is run for a Prompt that says more than its text.
func (s *served) prompt(session string, p contract.Prompt, model *testkit.FakeModel, calls int) {
	s.t.Helper()
	if err := s.client.Prompt(context.Background(), session, p); err != nil {
		s.t.Fatalf("Prompt %q: %v", p.Text, err)
	}
	deadline := time.Now().Add(waitFor)
	for model.Calls() < calls || s.local.Leases().Runs > 0 {
		if time.Now().After(deadline) {
			s.t.Fatalf("after %q: %d model calls and %d Runs, want %d and 0", p.Text, model.Calls(), s.local.Leases().Runs, calls)
		}
		time.Sleep(pollEvery)
	}
}

// eventually fails the test when ok does not hold within waitFor.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(waitFor)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(pollEvery)
	}
}

// close ends the server and the harness.
func (s *served) close() {
	s.t.Helper()
	s.server.CloseClientConnections()
	s.server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), waitFor)
	defer cancel()
	if err := s.local.Close(ctx); err != nil {
		s.t.Fatalf("Close: %v", err)
	}
}

// write writes a file of a test.
func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// asJSON is v as JSON, to compare two values and to show them.
func asJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// Starting a local harness removes orphan Scratchpads left behind for deleted
// Sessions and stale Scratchpads untouched for more than 30 days, while
// keeping active Sessions' fresh Scratchpads.
func TestStartupSweepsOrphanAndStaleScratchpads(t *testing.T) {
	cfg, workspace := desk(t, testkit.NewFakeModel(testkit.Text("ok")))
	first := start(t, cfg)
	kept, err := first.client.NewSession(context.Background(), contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession kept: %v", err)
	}
	stale, err := first.client.NewSession(context.Background(), contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession stale: %v", err)
	}
	first.close()

	scratchRoot := filepath.Join(cfg.DataDir, "scratch")
	makePad := func(id string, at time.Time) string {
		dir := filepath.Join(scratchRoot, id)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "note.txt")
		write(t, file, "x")
		if !at.IsZero() {
			if err := os.Chtimes(file, at, at); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(dir, at, at); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}

	orphanDir := makePad("deleted-session", time.Time{})
	staleDir := makePad(stale.ID, time.Now().Add(-31*24*time.Hour))
	keptDir := makePad(kept.ID, time.Time{})

	second := start(t, cfg)
	defer second.close()
	eventually(t, "orphan and stale Scratchpads to be swept", func() bool {
		_, err1 := os.Stat(orphanDir)
		_, err2 := os.Stat(staleDir)
		return os.IsNotExist(err1) && os.IsNotExist(err2)
	})
	if _, err := os.Stat(keptDir); err != nil {
		t.Errorf("fresh Scratchpad %s was removed: %v", keptDir, err)
	}
}
