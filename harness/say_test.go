package harness

import (
	"context"
	"net/http"
	"sync"
	"testing"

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
