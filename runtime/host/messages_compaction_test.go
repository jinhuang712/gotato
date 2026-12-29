package host_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// A FollowUp waits while its Run compacts between two Turns, and the writer dies
// before the Run takes it. The next load starts at that Checkpoint: the Instance
// that takes the Session over still drops the message, once, for the Run it
// waited for, and gives it to no model.
func TestAMessageThatWaitedAtACompactionIsDroppedOnTakeover(t *testing.T) {
	t.Parallel()
	for _, kind := range storeKinds {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			open := sharedStores(t, kind)
			dying := &killableStore{StoreParts: testkit.PartsOf(open())}
			inTool, toolGo := make(chan struct{}), make(chan struct{})
			inCall, callGo := make(chan struct{}), make(chan struct{})
			tool := testkit.NewFakeTool("probe", "")
			tool.Handler = func(context.Context, models.ToolUse) (models.ToolResult, error) {
				close(inTool)
				<-toolGo
				long := []models.ContentPart{{Kind: models.ContentKindText, Text: strings.Repeat("result ", 2000)}}
				return models.ToolResult{Status: models.ToolResultStatusOK, Content: long}, nil
			}
			runner := func(st store.Store, instance string, model models.Model) *host.Runner {
				return runnerOf(t, host.Config{Store: st, Instance: instance, Heartbeat: steadyLiveness, DefaultAgent: "echo", Profiles: registry(t, profile.AgentProfile{
					Name: "echo", Model: model, ToolSources: []core.ToolSource{toolList{tool}},
					Compact: compaction.Compactor{Recap: compaction.TruncateRecap{}, CompactPolicy: compaction.CompactPolicy{CeilingTokens: 6000, SoftCeilingTokens: -1}},
				})})
			}
			a := runner(testkit.AsStore(dying), "instance-a", testkit.NewFuncModel(func(ctx context.Context, request models.ModelRequest) (testkit.Script, error) {
				last := request.Messages[len(request.Messages)-1]
				switch {
				case last.Role == models.RoleToolResult:
					close(inCall)
					select {
					case <-callGo:
					case <-ctx.Done():
					}
				case models.TextOf(last) == "work":
					return testkit.Call(1, "probe", map[string]any{}), nil
				}
				return testkit.Text("ok"), nil
			}))
			id := runOn(t, a, "", strings.Repeat("one ", 2500)).SessionID
			runOn(t, a, id, strings.Repeat("two ", 2500))
			done := make(chan struct{})
			go func() {
				defer close(done)
				_, _ = a.Run(ctx, host.RunRequest{SessionID: id, Prompt: "work"})
			}()
			testkit.Receive(t, "the tool call", inTool)
			sent, err := a.Send(ctx, host.MessageRequest{SessionID: id, Kind: host.MessageKindFollowUp, Text: "and then"})
			if err != nil || !sent.Queued {
				t.Fatalf("Send = %+v, %v; want queued", sent, err)
			}
			close(toolGo)
			testkit.Receive(t, "the model call after the compaction", inCall)
			// The process is gone: it writes nothing more, and its row expires.
			dying.dead.Store(true)
			if err := dying.StoreParts.Beat(ctx, store.InstanceRow{ID: a.Instance()}, 0); err != nil {
				t.Fatal(err)
			}
			close(callGo)
			testkit.Receive(t, "the dead writer's Run to return", done)

			model := testkit.NewFuncModel(func(context.Context, models.ModelRequest) (testkit.Script, error) { return testkit.Text("b"), nil })
			b := runner(open(), "instance-b", model)
			runOn(t, b, id, "after")
			runOn(t, b, id, "and after that")

			events, err := store.StoredEvents(ctx, open().Records, id, 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			var queued core.MessageQueued
			var compacted uint64
			var drops []core.MessageDropped
			for _, event := range events {
				switch e := event.(type) {
				case core.MessageQueued:
					queued = e
				case core.CompactionEnded:
					compacted = e.Number
				case core.MessageDropped:
					drops = append(drops, e)
				}
			}
			if string(queued.Message.ID) != sent.MessageID || compacted < queued.Number {
				t.Fatalf("the message waits from Entry %d and the last compaction is Entry %d, want it to come later", queued.Number, compacted)
			}
			if len(drops) != 1 || drops[0].MessageID != queued.Message.ID || drops[0].Source != core.MessageSourceFollowUp || drops[0].Why != core.DropWhyWriterGone || drops[0].RunID != queued.RunID || queued.RunID == "" {
				t.Errorf("the drops are %+v, want the one of %s of the Run %q, writer_gone", drops, queued.Message.ID, queued.RunID)
			}
			if slices.ContainsFunc(model.Requests(), func(request models.ModelRequest) bool { return strings.Contains(testkit.UserText(request), "and then") }) {
				t.Error("the message was given to a model after all")
			}
		})
	}
}
