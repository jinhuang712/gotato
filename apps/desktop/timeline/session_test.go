package timeline_test

import (
	"context"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/apps/desktop/timeline"
	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/testkit"
)

// waitFor bounds how long the test waits for the recorder to see run_ended.
const waitFor = 5 * time.Second

func TestRealSession(t *testing.T) {
	ctx := context.Background()
	tool := testkit.NewFakeTool("probe", "probe says hi")
	m := testkit.NewFakeModel(
		testkit.ToolCalls(models.ToolCall{ID: "c1", ToolID: "probe", Arguments: []byte(`{}`)}),
		testkit.Text("all done"))
	s, err := gotato.NewSession(ctx, gotato.WithModel(m), gotato.WithTools(tool))
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	defer func() { _ = s.Close(ctx) }()
	rec := testkit.RecordEvents(s)
	defer rec.Close()
	if _, err := s.Prompt(ctx, models.UserMessage("go")); err != nil {
		t.Fatalf("prompt: %v", err)
	}
	if !rec.Wait(waitFor, func(e gotato.Event) bool { return e.Kind() == gotato.EventKindRunEnded }) {
		t.Fatalf("no run_ended: %v", rec.Kinds())
	}
	state := fold(rec.Events())
	wantKinds(t, state, timeline.ItemUser, timeline.ItemTool, timeline.ItemReply)
	items := state.Items()
	if items[0].Text != "go" || items[1].Tool.State != timeline.ToolOK || items[1].Text != "probe says hi" || items[2].Text != "all done" {
		t.Fatalf("items = %+v / %+v / %+v", items[0], items[1].Tool, items[2])
	}
	if run := state.Run(); run.Running || run.Status != gotato.RunStatusCompleted || run.Turns != 2 || run.ToolCalls != 1 {
		t.Fatalf("run = %+v", run)
	}
}
