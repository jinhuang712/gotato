package window

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// The card of changed files gives a file that only commands changed a word
// in place of line counts, and a deleted file says so.
func TestChangeFact(t *testing.T) {
	for _, c := range []struct {
		f    timeline.FileChange
		want string
	}{
		{timeline.FileChange{Added: 3, Removed: 1}, "+3 −1"},
		{timeline.FileChange{Added: 3, Created: true}, "+3 −0"},
		{timeline.FileChange{Created: true}, "new"},
		{timeline.FileChange{}, "changed"},
		{timeline.FileChange{Added: 3, Deleted: true}, "deleted"},
	} {
		if got := changeFact(c.f); got != c.want {
			t.Errorf("changeFact(%+v) = %q, want %q", c.f, got, c.want)
		}
	}
}

// A command's line counts the files it listed and those it only counted.
func TestChangedCount(t *testing.T) {
	meta := map[string]string{contract.MetaChanged: `[{"path":"/w/a"},{"path":"/w/b","created":true}]`, contract.MetaChangedMore: "5"}
	if got := changedCount(meta); got != 7 {
		t.Errorf("changedCount = %d, want 7", got)
	}
	if got := changedCount(map[string]string{contract.MetaExitCode: "0"}); got != 0 {
		t.Errorf("a command that changed nothing counts %d", got)
	}
}

// The files the sample's command changed: those its result names, and those
// it only counts.
const (
	sampleNamed   = 100
	sampleCounted = 37
)

// changedApp is the sample App with a conversation open whose command
// changed sampleNamed files it names and sampleCounted it counts.
func changedApp(t *testing.T) *App {
	t.Helper()
	a := sampleApp()
	files := make([]contract.ChangedFile, sampleNamed)
	for i := range files {
		files[i].Path = fmt.Sprintf("/Users/sam/dev/gotato/core/file%03d.go", i+1)
	}
	named, err := json.Marshal(files)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	model := testkit.NewFakeModel(
		testkit.ToolCalls(call(t, "c1", contract.ToolBash, contract.BashArgs{Command: "gofmt -w core"})),
		testkit.Text("The package is formatted."))
	session, err := core.NewSession(ctx, core.WithModel(model), core.WithTools(fact(contract.ToolBash, "", map[string]string{
		contract.MetaExitCode: "0", contract.MetaChanged: string(named), contract.MetaChangedMore: strconv.Itoa(sampleCounted)})))
	if err != nil {
		t.Fatal(err)
	}
	recorder := testkit.RecordEvents(session)
	if _, err := session.Prompt(ctx, models.UserMessage("Format the package core.")); err != nil {
		t.Fatal(err)
	}
	if err := session.Close(ctx); err != nil {
		t.Fatal(err)
	}
	cv := newConversation("s1", func() {})
	for _, e := range recorder.Events() {
		cv.live.Peek().Apply(e)
	}
	a.convs["s1"] = cv
	a.selected.Set("s1")
	a.overviewShown.Set(true)
	return a
}

// The line of a command that changed files says how many, and the Overview
// lists the first of them and says how many more there are, those the
// command only counted among them. No line was counted, so it totals none.
func TestTheWindowShowsWhatACommandChanged(t *testing.T) {
	a := changedApp(t)
	tt := ui.NewTester(a.View, snapWidth+overviewWidth, snapHeight)
	settle(tt)
	if err := tt.Click("Worked"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	for _, want := range []string{
		"Ran", "gofmt -w core", "137 changed",
		"Changed files", "core/file001.go", "core/file006.go", "131 more",
	} {
		if !tt.HasExactText(want) {
			t.Errorf("the window does not show %q: %q", want, tt.Texts())
		}
	}
	if tt.HasExactText("core/file007.go") {
		t.Errorf("the Overview lists more than %d files: %q", listMax, tt.Texts())
	}
	if tt.HasExactText("+0 \u22120") {
		t.Errorf("the Overview counts no line as +0 \u22120: %q", tt.Texts())
	}
}

func TestSnapshotChangedFiles(t *testing.T) {
	snap(t, "changed-files", snapWidth+overviewWidth, snapHeight, changedApp(t).View)
}
