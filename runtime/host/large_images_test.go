package host_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
)

// viewTool returns one image of size bytes a call.
type viewTool struct{ size int }

func (viewTool) Spec() models.ToolSpec {
	return models.ToolSpec{ID: "demo.view", Description: "d", InputSchema: json.RawMessage(`{"type":"object"}`), Effect: models.ToolEffectRead}
}

func (v viewTool) Execute(context.Context, models.ToolUse, models.ToolProgressFunc) (models.ToolResult, error) {
	return models.ToolResult{Content: []models.ContentPart{{Kind: models.ContentKindImage, MIMEType: "image/png", Data: bytes.Repeat([]byte("p"), v.size)}}}, nil
}

// viewing plays a Run that views n images and answers.
func viewing(n int) []testkit.Script {
	scripts := make([]testkit.Script, 0, n+1)
	for i := range n {
		scripts = append(scripts, testkit.ToolCalls(models.ToolCall{ID: models.ToolCallID(fmt.Sprintf("view-%d", i)), ToolID: "demo.view", Arguments: []byte(`{}`)}))
	}
	return append(scripts, testkit.Text("seen"))
}

// viewer is a Runner without an idle compaction whose Agent views images of
// size bytes, under limits, with a model that plays scripts and says nothing of
// tokens.
func viewer(t *testing.T, size int, limits *core.Limits, scripts ...testkit.Script) (*host.Runner, *testkit.FakeModel) {
	t.Helper()
	model := testkit.NewFakeModel(scripts...)
	agent := profile.AgentProfile{Name: "viewer", Model: model, Tools: []models.Tool{viewTool{size}}, Limits: limits}
	runner, err := host.New(host.Config{
		Store: testkit.MemStore(), Profiles: registry(t, agent), DefaultAgent: "viewer", Warm: host.WarmPolicy{NoIdleCompaction: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	return runner, model
}

// imagesIn counts the images of messages.
func imagesIn(messages []models.Message) int {
	n := 0
	for _, message := range messages {
		for _, part := range message.Parts {
			if part.Kind == models.ContentKindImage {
				n++
			}
		}
	}
	return n
}

// largeImage is nearly the largest image a harness gives its model: 4 MB in a
// transcript, and a few hundred tokens to a provider.
const largeImage = 2_900_000

// A dozen large images are more bytes than a transcript holds and few tokens. A
// Run that views them goes on: it compacts on the way, for the ceiling its
// Session has in bytes, and the newest images stay in view.
func TestARunThatViewsManyLargeImagesGoesOn(t *testing.T) {
	t.Parallel()
	runner, model := viewer(t, largeImage, nil, viewing(12)...)
	result, err := runner.Run(t.Context(), host.RunRequest{Prompt: "look at them all"})
	if err != nil || result.Result.Status != core.RunStatusCompleted || !result.Compacted {
		t.Fatalf("the Run = %+v, %v", result.Result, err)
	}
	if got := compactions(t, runner, result.SessionID); slices.ContainsFunc(got, func(why core.CompactionWhy) bool { return why != core.CompactionWhyPastCeiling }) {
		t.Errorf("compactions = %v, want only past_ceiling", got)
	}
	last, _ := model.LastRequest()
	if n := imagesIn(last.Messages); n < 2 || n > 4 {
		t.Errorf("the last request holds %d images, want the newest few", n)
	}
}

// viewed is the ID of a new Session that has viewed n images of 90,000 bytes,
// 120,000 in a transcript.
func viewed(t *testing.T, runner *host.Runner, n int) string {
	t.Helper()
	history := []models.Message{models.UserMessage("look at them all")}
	for i := range n {
		call := models.ToolCall{ID: models.ToolCallID(fmt.Sprintf("old-%d", i)), ToolID: "demo.view", Arguments: []byte(`{}`)}
		seen := models.Message{Role: models.RoleToolResult, ToolResult: &models.ToolResult{CallID: call.ID, Status: models.ToolResultStatusOK}}
		seen.Parts = []models.ContentPart{{Kind: models.ContentKindImage, MIMEType: "image/png", Data: make([]byte, 90_000)}}
		history = append(history, models.Message{Role: models.RoleAssistant, ToolCalls: []models.ToolCall{call}, StopReason: models.StopReasonToolCalls}, seen)
	}
	for i := range history {
		history[i].RunID = "old"
	}
	info, err := runner.CreateSession(t.Context(), host.CreateSessionRequest{Agent: "viewer", Messages: history})
	if err != nil {
		t.Fatal(err)
	}
	return info.ID
}

// The bound is the Session's own, which its Agent's profile sets: past half of
// it a compaction is due, which an inspection says and the next Run makes. A
// Session that is so full that its last Run was refused goes on that way too.
func TestAContextIsHeldToTheBytesItsProfileAllows(t *testing.T) {
	t.Parallel()
	for images, due := range map[int]bool{4: false, 5: true, 8: true} {
		t.Run(fmt.Sprintf("%d images", images), func(t *testing.T) {
			t.Parallel()
			runner, model := viewer(t, 90_000, &core.Limits{MaxTranscriptBytes: 1 << 20}, viewing(0)...)
			id := viewed(t, runner, images)
			report, err := runner.Inspect(t.Context(), id, host.InspectConfig{})
			if err != nil || report.CompactionPending != due {
				t.Fatalf("a compaction is pending: %v, %v, want %v", report.CompactionPending, err, due)
			}
			result, err := runner.Run(t.Context(), host.RunRequest{SessionID: id, Prompt: "thanks"})
			if err != nil || result.Compacted != due {
				t.Fatalf("the Run compacted: %v, %v, want %v", result.Compacted, err, due)
			}
			sent, _ := model.LastRequest()
			if n := imagesIn(sent.Messages); due && n != 2 || !due && n != images {
				t.Errorf("the request holds %d images", n)
			}
		})
	}
}

// A Session that is full goes on to view more: each is taken in with room.
func TestASessionFullOfImagesViewsMore(t *testing.T) {
	t.Parallel()
	runner, _ := viewer(t, 90_000, &core.Limits{MaxTranscriptBytes: 1 << 20}, viewing(6)...)
	result, err := runner.Run(t.Context(), host.RunRequest{SessionID: viewed(t, runner, 8), Prompt: "and six more"})
	if err != nil || result.Result.Status != core.RunStatusCompleted {
		t.Fatalf("the Run = %+v, %v", result.Result, err)
	}
}
