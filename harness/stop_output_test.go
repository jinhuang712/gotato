//go:build unix

package harness

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/sandbox"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// What a command printed before its Run was stopped is in the call's result
// in the next request to the model, with the sentence that the call was stopped,
// also when the command ignores SIGTERM.
func TestAStoppedCommandKeepsWhatItPrinted(t *testing.T) {
	t.Parallel()
	for name, command := range map[string]string{
		"ends on SIGTERM": "echo printed; touch ready; sleep 30",
		"ignores SIGTERM": "trap '' TERM; echo printed; touch ready; while :; do sleep 0.1; done",
	} {
		t.Run(name, func(t *testing.T) {
			ws := t.TempDir()
			box, err := sandbox.New(sandbox.Config{
				Workspace:  func(models.SessionID) (string, error) { return ws, nil },
				ScratchDir: t.TempDir(),
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = box.Close() })
			args, _ := json.Marshal(contract.BashArgs{Command: command})
			call := models.ToolCall{ID: "c1", ToolID: contract.ToolBash, Arguments: args}
			model := testkit.NewFakeModel(testkit.ToolCalls(call), testkit.Text("done"))
			r := newRig(t, model, func(cfg *testConfig) { cfg.Tools = box.Tools() })
			s := r.create(ws)
			if status, code := r.prompt(s.ID, contract.Prompt{Text: "first"}); status != http.StatusAccepted {
				t.Fatalf("prompt = %d %s", status, code)
			}
			testkit.Eventually(t, "the command to print", func() bool {
				_, err := os.Stat(filepath.Join(ws, "ready"))
				return err == nil
			})
			r.stop(s.ID)
			testkit.Eventually(t, "the stopped run", func() bool { return r.runsEnded(s.ID, core.RunStatusCanceled) == 1 })
			testkit.Eventually(t, "not running", func() bool { return !r.session(s.ID).Running })
			if status, code := r.prompt(s.ID, contract.Prompt{Text: "second"}); status != http.StatusAccepted {
				t.Fatalf("second prompt = %d %s", status, code)
			}
			testkit.Eventually(t, "the next run", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
			request, _ := model.LastRequest()
			for _, message := range request.Messages {
				if message.ToolResult == nil {
					continue
				}
				if text := models.TextOf(message); !strings.Contains(text, "This tool call was stopped on request before it finished. It may have taken effect in part.\nprinted\n") {
					t.Errorf("the model read %q of the stopped call, want the notice and what it printed", text)
				}
				return
			}
			t.Fatal("the next request holds no result of the call")
		})
	}
}
