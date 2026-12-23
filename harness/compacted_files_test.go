package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/record"
)

func changedMessages() []models.Message {
	changes, _ := json.Marshal([]contract.ChangedFile{
		{Path: "/work/b.go"}, {Path: "/work/a.go", Deleted: true}, {Path: "/work/c.go"},
	})
	calls := []models.ToolCall{
		{ID: "a", ToolID: contract.ToolWrite},
		{ID: "b", ToolID: contract.ToolBash},
		{ID: "c", ToolID: contract.ToolEdit},
		{ID: "d", ToolID: contract.ToolWrite},
		{ID: "f", ToolID: contract.ToolEdit},
	}
	out := []models.Message{
		models.UserMessage("make the change"),
		{Role: models.RoleAssistant, ToolCalls: calls, StopReason: models.StopReasonToolCalls},
	}
	for i, meta := range []map[string]string{
		{contract.MetaPath: "/work/a.go"},
		{contract.MetaChanged: string(changes)},
		{contract.MetaPath: "/work/b.go"},
		{contract.MetaPath: "/work/scratch.go", contract.MetaScratchpad: "true"},
		{contract.MetaPath: "/work/fail.go"},
	} {
		result := &models.ToolResult{CallID: calls[i].ID, Status: models.ToolResultStatusOK, Metadata: meta}
		if i == len(calls)-1 {
			result.Status = models.ToolResultStatusFailed
		}
		out = append(out, models.Message{Role: models.RoleToolResult, ToolResult: result, Parts: models.UserMessage("ok").Parts})
	}
	return append(out, models.AssistantMessage("done"))
}

func TestClosedSegmentKeepsCommittedFileChanges(t *testing.T) {
	t.Parallel()
	rec := record.New(record.WithID("mechanical"))
	rec.Set(contract.SessionWorkspace, "/work")
	msgs := append(changedMessages(), models.UserMessage("another request"))
	for i, m := range msgs {
		m.ID = models.MessageID(fmt.Sprintf("m%d", i))
		m.RunID = "r1"
		if i == len(msgs)-1 {
			m.RunID = "r2"
		}
		if err := rec.Append(m); err != nil {
			t.Fatal(err)
		}
	}
	c := compaction.Compactor{Builder: harnessSegments{nameWorkspace: (&Harness{}).nameWorkspace}, Cut: compaction.TailBudget{TailTokens: 1}}
	res, err := compaction.Compact(context.Background(), rec, c, compaction.CompactConfig{})
	if err != nil || !res.Replaced {
		t.Fatalf("compact = %+v, %v", res, err)
	}
	var got strings.Builder
	for _, m := range rec.Segments()[0].Messages {
		got.WriteString(models.TextOf(m))
	}
	if !strings.Contains(got.String(), "Files changed in segment 1:\n- a.go (deleted)\n- b.go\n- c.go") || strings.Contains(got.String(), "scratch.go") || strings.Contains(got.String(), "fail.go") {
		t.Fatalf("unexpected mechanical file history: %s", got.String())
	}
}

func TestFileFactsUseCompleteNamesAndSignalMissingPaths(t *testing.T) {
	t.Parallel()
	files := make([]timeline.FileChange, 42)
	for i := range files {
		files[i].Path = fmt.Sprintf("/work/%d.go", i)
	}
	files[0].Path = "/work/one\n- fake.go"
	files[1].Path = "/work/active (deleted)"
	got := changedFiles(3, "/work", files, 4)
	for _, want := range []string{`"one\n- fake.go"`, `"active (deleted)"`, "- 39.go", "and 2 more", "additional paths unlisted"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "- 40.go") || strings.Count(got, "\n- ") != 40 {
		t.Fatal(got)
	}
}

func TestFileFactsUseOnlyCommittedChanges(t *testing.T) {
	t.Parallel()
	changes, more := timeline.Changes(changedMessages())
	if len(changes) != 3 || more != 0 || !changes[0].Deleted {
		t.Fatalf("unexpected changes %v, more=%d", changes, more)
	}
	// Closing a different branch, or a range without the original call,
	// must not reuse the changes of the earlier build.
	if got, _ := timeline.Changes(changedMessages()[2:]); len(got) != 0 {
		t.Fatalf("orphan result changed %v", got)
	}
}

func TestOnlyCommandResultsCanReportBatchChanges(t *testing.T) {
	t.Parallel()
	meta := map[string]string{contract.MetaChanged: `[{"path":"a.go"},{"path":""}]`, contract.MetaChangedMore: "2"}
	for _, id := range []string{contract.ToolBash, contract.ToolRead, "other"} {
		messages := []models.Message{
			{Role: models.RoleAssistant, ToolCalls: []models.ToolCall{{ID: "cmd", ToolID: id}}},
			{Role: models.RoleToolResult, ToolResult: &models.ToolResult{Status: models.ToolResultStatusOK, CallID: "cmd", Metadata: meta}},
		}
		files, more := timeline.Changes(messages)
		if id == contract.ToolBash {
			if len(files) != 1 || files[0].Path != "a.go" || more != 2 {
				t.Errorf("command: %v + %d", files, more)
			}
		} else if len(files) != 0 || more != 0 {
			t.Errorf("%s changed files: %v + %d", id, files, more)
		}
	}
}

func TestChangedFilesQuoteControlCharacters(t *testing.T) {
	t.Parallel()
	name := "one\u2028- fake.go\x1b\u202e"
	got := changedFiles(1, "", []timeline.FileChange{{Path: name}}, 0)
	if !strings.Contains(got, `"one\u2028- fake.go\x1b\u202e"`) {
		t.Fatalf("file name was not quoted: %q", got)
	}
}
