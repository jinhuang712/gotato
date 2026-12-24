package harness

import (
	"context"
	"net/http"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
)

// A person's message that was to start a Run, and finds that one began while
// its files were kept, joins that Run.
func TestAMessageJoinsARunThatBeganMeanwhile(t *testing.T) {
	t.Parallel()
	model, release := blocked(testkit.Text("one"), testkit.Text("two"))
	defer release()
	var r *rig
	var id string
	var once sync.Once
	r = newRig(t, model, func(c *testConfig) {
		c.Attachments = funcAttachmentStore{put: func(_ context.Context, _ string, _ []byte) (string, error) {
			once.Do(func() {
				if status, code := r.prompt(id, contract.Prompt{Text: "first"}); status != http.StatusAccepted {
					t.Errorf("the other prompt = %d %s", status, code)
				}
			})
			return "blob", nil
		}}
	})
	id = r.create(t.TempDir()).ID
	var sent contract.Sent
	status := r.do(http.MethodPost, path(contract.RouteMessages, id), contract.Message{
		Kind: contract.MessageFollowUp, Text: "second", Attachments: []contract.Attachment{{Label: "File #1", Data: []byte("x")}},
	}, &sent)
	if status != http.StatusAccepted || !sent.Queued || sent.MessageID == "" {
		t.Fatalf("the message = %d %+v, want it queued", status, sent)
	}
	release()
	testkit.Eventually(t, "the answer to both", func() bool { return len(model.Requests()) == 2 && !r.h.isAdmitted(id) })
}

// A message that finds no Run starts one with the model, the effort and the
// name of the request it carries, as a prompt does.
func TestAMessageStartsARunAsAPromptDoes(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("done")), nil)
	id := r.create(t.TempDir()).ID
	message := contract.Message{RequestID: "request-1", Text: "hi", Model: "anthropic/claude-haiku-5-5", Effort: "low"}
	if status := r.do(http.MethodPost, path(contract.RouteMessages, id), message, nil); status != http.StatusAccepted {
		t.Fatalf("the message = %d", status)
	}
	testkit.Eventually(t, "the run", func() bool { return r.runsEnded(id, core.RunStatusCompleted) == 1 })
	if got := r.session(id); got.Model != message.Model || got.Effort != message.Effort {
		t.Errorf("the Session is on %s@%s, want %s@%s", got.Model, got.Effort, message.Model, message.Effort)
	}
	for _, event := range r.storedOf(id) {
		if started, ok := event.(core.RunStarted); ok && started.RequestID != message.RequestID {
			t.Errorf("the Run was started by %q, want %q", started.RequestID, message.RequestID)
		}
	}
}
