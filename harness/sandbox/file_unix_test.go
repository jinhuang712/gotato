//go:build unix

package sandbox

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// Every file tool refuses a named pipe at once, since opening one waits for
// someone at its other end.
func TestAPipeIsRefused(t *testing.T) {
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
		select {
		case r := <-answered:
			wantStatus(t, r, models.ToolResultStatusFailed)
			wantContains(t, r, "it is a pipe or a device")
		case <-time.After(testkit.HangLimit):
			t.Fatalf("%s waits on the pipe", id)
		}
	}
}
