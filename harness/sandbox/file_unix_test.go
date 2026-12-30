//go:build unix

package sandbox

import (
	"fmt"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// Every file tool refuses a named pipe at once, since opening one waits for
// someone at its other end.
func TestAPipeIsRefused(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	if err := syscall.Mkfifo(filepath.Join(ws, "pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	for id, args := range map[string]any{
		contract.ToolRead:  contract.ReadArgs{Path: "pipe"},
		contract.ToolWrite: contract.WriteArgs{Path: "pipe", Content: "x"},
		contract.ToolEdit:  contract.EditArgs{Path: "pipe", OldText: "a", NewText: "b"},
	} {
		answered := make(chan models.ToolResult, 1)
		go func() {
			r, _ := callWith(t, s, toolCall{id: id, args: args})
			answered <- r
		}()
		r := testkit.Receive(t, fmt.Sprintf("%s to answer without waiting on the pipe", id), answered)
		wantStatus(t, r, models.ToolResultStatusFailed)
		wantContains(t, r, "it is a pipe or a device")
	}
}
