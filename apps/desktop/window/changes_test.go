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

// The files are counted by what happened to them, with their lines: a file
// that only a command changed has none, and those of a deleted file are gone. A
// file that was read and changed counts once, as changed.
func TestChangesOf(t *testing.T) {
	now := changesOf(timeline.Ledger{ChangedMore: 4, Read: []string{"b", "r", "a", "q"}, Changed: []timeline.FileChange{
		{Path: "a", Added: 24, Removed: 3}, {Path: "b"}, {Path: "c", Added: 86, Created: true}, {Path: "d", Added: 9, Created: true, Deleted: true},
	}})
	want := changeSum{kinds: [kindCount]changeCount{{1, 86, 0}, {2, 24, 3}, {1, 0, 0}, {2, 0, 0}}, more: 4}
	if now.sum != want {
		t.Errorf("the changes sum up to %+v, want %+v", now.sum, want)
	}
	if got, want := now.sum.total(), (changeCount{10, 110, 3}); got != want {
		t.Errorf("the total is %+v, want %+v", got, want)
	}
	if got := now.sum.changed(); got != 8 {
		t.Errorf("%d files changed, want 8", got)
	}
	if got, want := now.sum.words(), "1 new, 2 changed, 1 deleted, 2 read"; got != want {
		t.Errorf("the changes read %q, want %q", got, want)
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
	a.convs.byID["s1"] = cv
	a.convs.selected.Set("s1")
	a.room.overviewShown.Set(true)
	return a
}

// The line of a command that changed files says how many, and the card counts
// those the command only counted too, and shows 6 of them at once. No line was
// counted, so it totals none.
func TestTheWindowShowsWhatACommandChanged(t *testing.T) {
	a := changedApp(t)
	tt := ui.NewTester(a.View, snapWidth+overviewWidth, snapHeight)
	settle(tt)
	if err := tt.Click("Worked"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	for _, want := range []string{"gofmt -w core", "137 changed", filesTitle, "137", "file001.go", "gotato/core"} {
		if !tt.HasExactText(want) {
			t.Errorf("the window does not show %q: %q", want, tt.Texts())
		}
	}
	if tt.HasExactText("+0") || tt.HasExactText("\u22120") {
		t.Errorf("the card counts lines of a command: %q", tt.Texts())
	}
	if got, want := edgeOf(t, tt, "Files card").H, float32(2+2*cardPadY+cardHead+filesOver+filesShown*fileRow-filesTrim); got != want {
		t.Errorf("the card is %v high, want %v", got, want)
	}
}

// The page counts and mentions the files the command only counted, at the end of
// those that changed.
func TestThePageCountsWhatACommandDidNotName(t *testing.T) {
	r := rigOf(t, changedApp(t))
	r.app.panes.openInspection(inspectionTarget{card: cardFiles})
	r.saysAll("137 files", "Changed", "137", "file001.go")
	r.tt.Scroll(r.mustFind("file001.go, changed").Center(), 0, sampleNamed*reviewRow)
	r.saysAll("file100.go", "37 more")
}

func TestSnapshotChangedFiles(t *testing.T) {
	snap(t, "changed-files", snapWidth+overviewWidth, snapHeight, changedApp(t).View)
}
