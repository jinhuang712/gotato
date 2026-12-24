package harness

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// The two models of these tests.
const (
	haiku  = "anthropic/claude-haiku-5-5"
	sonnet = "anthropic/claude-sonnet-5-5"
)

// offered is what sent makes of the notice that tells of Gotato's own tools. A
// conversation holds it once, after its first message.
const offered = "notice " + contract.LetterToolsOffered

// messageID is the ID of the last message the person sent with a text.
func (r *rig) messageID(id, text string) string {
	r.t.Helper()
	for _, event := range slices.Backward(r.storedOf(id)) {
		if e, ok := event.(core.MessageCommitted); ok && models.TextOf(e.Message) == text {
			return string(e.Message.ID)
		}
	}
	r.t.Fatalf("no message %q", text)
	return ""
}

// sent returns what the last request of the model held: each user message,
// and each notice by its kind.
func sent(t *testing.T, model *testkit.FakeModel) []string {
	t.Helper()
	request, ok := model.LastRequest()
	if !ok {
		t.Fatal("the model was sent no request")
	}
	var out []string
	for _, message := range request.Messages {
		switch message.Role {
		case models.RoleUser:
			out = append(out, models.TextOf(message))
		case models.RoleNotice:
			kind, _, _ := strings.Cut(strings.TrimPrefix(models.TextOf(message), "<system:"), ">")
			out = append(out, "notice "+kind)
		}
	}
	return out
}

// holds fails unless the model's last request held exactly want.
func holds(t *testing.T, model *testkit.FakeModel, want ...string) {
	t.Helper()
	if got := sent(t, model); !slices.Equal(got, want) {
		t.Errorf("the model was sent %q, want %q", got, want)
	}
}

// A message sent in place of an earlier one goes on from before that one, in
// the same Session. The model is told that what the tools changed since stays
// changed, once, however often the person goes back.
func TestAPromptGoesBackToAnEarlierMessage(t *testing.T) {
	call := models.ToolCall{ID: "c1", ToolID: "touch", Arguments: []byte(`{}`)}
	model := testkit.NewFakeModel(testkit.Text("one"), testkit.ToolCalls(call), testkit.Text("two"))
	r := newRig(t, model, func(cfg *testConfig) { cfg.Tools = []models.Tool{testkit.NewFakeTool("touch", "touched")} })
	s := r.create(t.TempDir())
	r.completes(s.ID, contract.Prompt{Text: "first"}, 1)
	r.completes(s.ID, contract.Prompt{Text: "second"}, 2)

	r.completes(s.ID, contract.Prompt{Text: "another", Before: r.messageID(s.ID, "second")}, 3)
	holds(t, model, "first", offered, "another", "notice session_rewound")
	r.completes(s.ID, contract.Prompt{Text: "a third", Before: r.messageID(s.ID, "another")}, 4)
	holds(t, model, "first", offered, "a third", "notice session_rewound")
	if sessions := r.list().Sessions; len(sessions) != 1 {
		t.Errorf("going back left %d Sessions, want the one", len(sessions))
	}
}

// A prompt goes on from the end of a part that was left behind. The model
// reads that part, and is told when a tool changed something since.
func TestAPromptGoesOnFromAPartLeftBehind(t *testing.T) {
	call := models.ToolCall{ID: "c1", ToolID: "touch", Arguments: []byte(`{}`)}
	model := testkit.NewFakeModel(testkit.Text("one"), testkit.Text("two"), testkit.ToolCalls(call), testkit.Text("three"))
	r := newRig(t, model, func(cfg *testConfig) { cfg.Tools = []models.Tool{testkit.NewFakeTool("touch", "touched")} })
	s := r.create(t.TempDir())
	r.completes(s.ID, contract.Prompt{Text: "first"}, 1)
	r.completes(s.ID, contract.Prompt{Text: "second"}, 2)
	r.completes(s.ID, contract.Prompt{Text: "another", Before: r.messageID(s.ID, "second")}, 3)
	holds(t, model, "first", offered, "another")

	r.completes(s.ID, contract.Prompt{Text: "go on", After: r.messageID(s.ID, "second")}, 4)
	holds(t, model, "first", offered, "second", "go on", "notice session_rewound")
	r.completes(s.ID, contract.Prompt{Text: "and here", After: r.messageID(s.ID, "another")}, 5)
	holds(t, model, "first", offered, "another", "and here")
}

// A message the person stopped at once, changed and sent again leaves nothing
// of the first try: no message, and no notice of its stopped Run.
func TestAMessageStoppedAndSentAgainLeavesNoTrace(t *testing.T) {
	t.Parallel()
	for i := range 20 {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Parallel()
			model, release := blocked(testkit.Text("done"))
			r := newRig(t, model, nil)
			s := r.create(t.TempDir())
			if status, code := r.prompt(s.ID, contract.Prompt{Text: "frist"}); status != http.StatusAccepted {
				t.Fatalf("prompt = %d %s", status, code)
			}
			testkit.Eventually(t, "the model call", func() bool { return model.Calls() == 1 })
			r.stop(s.ID)
			testkit.Eventually(t, "the stopped run", func() bool { return r.runsEnded(s.ID, core.RunStatusCanceled) == 1 })
			release()
			r.completes(s.ID, contract.Prompt{Text: "first", Before: r.messageID(s.ID, "frist")}, 1)
			holds(t, model, "first", offered)
			r.completes(s.ID, contract.Prompt{Text: "second"}, 2)
			holds(t, model, "first", offered, "second")
		})
	}
}

// After going back, the model is told of another model only when another one
// wrote the replies above, whatever ran in the part left behind.
func TestGoingBackTellsTheModelWhoWroteTheRepliesAbove(t *testing.T) {
	model := testkit.NewFakeModel(testkit.Text("ok"))
	r := newRig(t, model, nil)
	s := r.create(t.TempDir())
	r.completes(s.ID, contract.Prompt{Text: "first", Model: haiku}, 1)
	r.completes(s.ID, contract.Prompt{Text: "second", Model: sonnet}, 2)
	holds(t, model, "first", offered, "second", "notice model_changed")

	second := r.messageID(s.ID, "second")
	r.completes(s.ID, contract.Prompt{Text: "on haiku", Model: haiku, Before: second}, 3)
	holds(t, model, "first", offered, "on haiku")
	r.completes(s.ID, contract.Prompt{Text: "on sonnet", Model: sonnet, Before: second}, 4)
	holds(t, model, "first", offered, "on sonnet", "notice model_changed")
	r.completes(s.ID, contract.Prompt{Text: "anew", Model: haiku, Before: r.messageID(s.ID, "first")}, 5)
	holds(t, model, "anew", offered)
}

// A message that cannot be gone back to refuses the prompt and changes
// nothing, and so does a Run in flight.
func TestAPromptThatCannotGoBackIsRefused(t *testing.T) {
	model, release := blocked(testkit.Text("ok"))
	defer release()
	r := newRig(t, model, nil)
	s := r.create(t.TempDir())
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "first"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	testkit.Eventually(t, "the model call", func() bool { return model.Calls() == 1 })
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "again", Before: r.messageID(s.ID, "first")}); status != http.StatusConflict {
		t.Errorf("going back while a Run goes = %d %s, want 409", status, code)
	}
	release()
	testkit.Eventually(t, "the run", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "again", Before: "no-such-message"}); status != http.StatusBadRequest {
		t.Errorf("going back to no message = %d %s, want 400", status, code)
	}
	r.completes(s.ID, contract.Prompt{Text: "second"}, 2)
	holds(t, model, "first", offered, "second")
}

// A title that is the first line of the first message follows that message
// when another is sent in its place, and a title the person gave stays.
func TestTheFirstTitleFollowsTheFirstMessage(t *testing.T) {
	r := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), nil)
	s := r.create(t.TempDir())
	title := func() string { return r.list().Sessions[0].Title }
	r.completes(s.ID, contract.Prompt{Text: "by name"}, 1)
	r.completes(s.ID, contract.Prompt{Text: "and then"}, 2)
	r.completes(s.ID, contract.Prompt{Text: "or else", Before: r.messageID(s.ID, "and then")}, 3)
	if got := title(); got != "by name" {
		t.Errorf("the title is %q after a later message was replaced", got)
	}
	r.completes(s.ID, contract.Prompt{Text: "by date", Before: r.messageID(s.ID, "by name")}, 4)
	if got := title(); got != "by date" {
		t.Errorf("the title is %q after the first message was replaced", got)
	}
	// What else waits to be stored says nothing of the title.
	r.h.sessions.note(s.ID, map[string]string{contract.SessionSpawnDepth: "1"})
	r.completes(s.ID, contract.Prompt{Text: "by length", Before: r.messageID(s.ID, "by date")}, 5)
	if got := title(); got != "by length" {
		t.Errorf("the title is %q after the first message was replaced again", got)
	}
	r.rename(s.ID, "by date")
	r.completes(s.ID, contract.Prompt{Text: "by size", Before: r.messageID(s.ID, "by length")}, 6)
	if got := title(); got != "by date" {
		t.Errorf("the title is %q, want the one the person gave", got)
	}
}
