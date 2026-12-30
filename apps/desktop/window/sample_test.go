package window

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/contract"
)

// sampleReply is the reply the sample Run ends with.
const sampleReply = "The window now only draws. Session state moved to `session.go`, and `chat.go` went from 310 lines to 192.\n\n" +
	"- Scrolling keeps its place while a reply streams.\n" +
	"- The composer no longer reads the Session directly.\n\n" +
	"```go\nfunc (c *Chat) View(x *ui.Context) {\n\tui.Column(x).Fill().Children(c.rows)\n}\n```\n"

// call builds one tool call of the sample Run from its arguments.
func call(t *testing.T, id, tool string, args any) models.ToolCall {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	return models.ToolCall{ID: models.ToolCallID(id), ToolID: tool, Arguments: raw}
}

// fact builds a fake tool that answers text and carries facts in its result.
func fact(id, text string, facts map[string]string) *testkit.FakeTool {
	tool := testkit.NewFakeTool(id, text)
	tool.Result.Metadata = facts
	return tool
}

// sampleCommand is the command the sample Run runs: short enough for its tool
// line to show it whole.
const sampleCommand = "cd apps/desktop && go test -race ./window/... && golangci-lint run ./..."

// sampleTools are fakes of the harness's tools with the facts the real ones
// write.
func sampleTools() []models.Tool {
	return []models.Tool{
		testkit.NewFakeTool(contract.ToolUpdateSession, "Noted."),
		fact(contract.ToolRead, "package window\n\n// Chat is the conversation view.\n", map[string]string{
			contract.MetaPath: "/Users/sam/dev/gotato/apps/desktop/window/chat.go", contract.MetaLines: "1-310"}),
		fact(contract.ToolEdit, "Edited apps/desktop/window/chat.go (+42 -118)", map[string]string{
			contract.MetaPath: "/Users/sam/dev/gotato/apps/desktop/window/chat.go", contract.MetaAdded: "42", contract.MetaRemoved: "118"}),
		fact(contract.ToolBash, "ok  \tgotato/apps/desktop/window\t0.412s\nok  \tgotato/apps/desktop\t0.343s\n", map[string]string{
			contract.MetaExitCode: "0"}),
	}
}

// sampleScripts are the model's turns of the sample Run: it reports its
// steps, reads, edits, runs the tests, and answers.
func sampleScripts(t *testing.T) []testkit.Script {
	t.Helper()
	steps := func(states ...contract.StepState) contract.SessionUpdate {
		labels := []string{"Read chat.go", "Move the state to session.go", "Run the window tests"}
		update := contract.SessionUpdate{Title: "Split the chat window"}
		for i, state := range states {
			update.Steps = append(update.Steps, contract.Step{Label: labels[i], State: state})
		}
		return update
	}
	thought := models.ModelEvent{Kind: models.ModelEventKindReasoningDelta,
		Text: "The view holds the Session and reads its Events itself. Moving that out leaves View with drawing only."}
	first := testkit.ToolCalls(
		call(t, "c1", contract.ToolUpdateSession, steps(contract.StepInProgress, contract.StepPending, contract.StepPending)),
		call(t, "c2", contract.ToolRead, contract.ReadArgs{Path: "apps/desktop/window/chat.go"}))
	return []testkit.Script{
		append(testkit.Script{thought}, first...),
		testkit.ToolCalls(
			call(t, "c3", contract.ToolUpdateSession, steps(contract.StepDone, contract.StepInProgress, contract.StepPending)),
			call(t, "c4", contract.ToolEdit, contract.EditArgs{Path: "apps/desktop/window/chat.go"})),
		testkit.ToolCalls(
			call(t, "c5", contract.ToolUpdateSession, steps(contract.StepDone, contract.StepDone, contract.StepInProgress)),
			call(t, "c6", contract.ToolBash, contract.BashArgs{Command: sampleCommand})),
		testkit.Text(sampleReply),
	}
}

// sampleEvents runs the sample conversation on a real Session with a fake
// model and returns its Events, so the window is drawn from what the
// runtime really sends.
func sampleEvents(t *testing.T) []core.Event {
	t.Helper()
	return sampleEventsOf(t, sampleScripts(t), sampleTools())
}

// sampleEventsOf runs the sample conversation as sampleEvents does, with the
// model's turns scripts and its tools.
func sampleEventsOf(t *testing.T, scripts []testkit.Script, tools []models.Tool) []core.Event {
	t.Helper()
	ctx := context.Background()
	model := testkit.NewFakeModel(scripts...)
	session, err := core.NewSession(ctx, core.WithModel(model), core.WithTools(tools...))
	if err != nil {
		t.Fatal(err)
	}
	recorder := testkit.RecordEvents(session)
	if _, err := session.Prompt(ctx, models.UserMessage("Split chat.go so the window only draws. Keep the tests green.")); err != nil {
		t.Fatal(err)
	}
	if err := session.Close(ctx); err != nil {
		t.Fatal(err)
	}
	return recorder.Events()
}

// sampleConversation opens the sample conversation in an App, with its
// Events folded up to the one that stop reports true for.
func sampleConversation(t *testing.T, stop func(e core.Event) bool) (*App, *conversation) {
	t.Helper()
	return conversationOf(sampleEvents(t), stop)
}

// conversationOf opens a conversation of events in the sample App, as
// sampleConversation does.
func conversationOf(events []core.Event, stop func(e core.Event) bool) (*App, *conversation) {
	a := sampleApp()
	cv := newConversation("s1", func() {})
	state := cv.live.Peek()
	if stop != nil {
		if i := slices.IndexFunc(events, stop); i >= 0 {
			events = events[:i+1]
		}
	}
	cv.foldEvents(state, events)
	a.convs.byID["s1"] = cv
	a.convs.selected.Set("s1")
	now := state.Run().StartedAt.Add(14 * time.Second)
	a.convs.sessions.learn(func(list []contract.SessionInfo) []contract.SessionInfo {
		list = slices.Clone(list)
		for i := range list {
			list[i].UpdatedAt = now.Add(list[i].UpdatedAt.Sub(fixedNow))
		}
		return list
	})
	a.cfg.Now = func() time.Time { return now }
	return a, cv
}
