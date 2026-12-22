package desktop_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/internal/testkit"

	"github.com/jinhuang712/gotato/harness/contract"
)

// A task that the Agent starts in the background shows on the page of the
// background tasks by its purpose, with what it prints as it prints it. As it
// ends it goes to Finished with its exit code.
func TestThePageOfTheBackgroundTasks(t *testing.T) {
	d := newDesk(t)
	bash := contract.BashArgs{
		ToolCallRecap: "Count the lines", Background: true,
		Command: `printf 'line 1\nline 2\n'; until [ -e go ]; do sleep 0.05; done; printf '\033[31mline 3\033[0m\n'; exit 3`,
	}
	model := testkit.NewFakeModel(
		testkit.ToolCalls(toolCall(t, "c1", contract.ToolBash, bash)),
		testkit.Text("The task runs."),
	)
	c, stop := startDaemon(t, d, model)
	defer stop()
	v := openWindow(t, c, d)
	defer v.app.Close()
	v.until("Haiku 5.5")
	v.tt.Type("Count")
	v.tt.Key(0, ui.KeyEnter)
	v.until("The task runs.")

	v.app.ToggleOverview()
	v.tt.Frame()
	v.until("Background card")
	// The rows cover the middle of the card, so the click goes to its title.
	card, _ := v.tt.Find("Background card")
	v.tt.ClickAt(ui.Point{X: card.X + 14, Y: card.Y + 14})
	v.until("Background tasks", "Running", "Count the lines, running", "line 2", "Stop")
	v.press("Count the lines, running")
	v.until("line 1", "Live", "Full log")

	if err := os.WriteFile(filepath.Join(d.workspace, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	v.until("Finished", "Count the lines, failed", "Failed", "line 3", "Exit 3")
	if v.shows("\x1b") || v.shows("Live") {
		t.Errorf("the page of an ended task shows %q", v.tt.Texts())
	}
	v.press("Full log")
	v.until("Copy command", "line 1", "line 3")
}
