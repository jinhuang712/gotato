package wireplay

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wire"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// failAfterOneTurn is a TurnPreparer that fails every Turn but the first, so a
// Run stops after one Turn with the Steer of that Turn already committed.
type failAfterOneTurn struct{}

func (failAfterOneTurn) PrepareTurn(_ context.Context, pending core.PendingTurn) (core.TurnPrepared, error) {
	if pending.Turn > 1 {
		return core.TurnPrepared{}, errors.New("stop after one Turn")
	}
	return core.TurnPrepared{}, nil
}

// thinks marks the reasoning in the body of an Anthropic request.
const thinks = `"type":"thinking"`

// A Steer is the user speaking, so it starts a new Round: the request after
// it no longer carries the reasoning before it. A Continue without a new
// prompt stays in the Round it resumes, so the tool loop it picks up keeps its
// reasoning. The first Run stops after one Turn, with the Steer committed at
// that Turn's end, and a Continue makes the next request.
func TestASteerStartsANewRoundAndAContinueDoesNot(t *testing.T) {
	for name, steer := range map[string]string{"a Continue alone": "", "a Steer": "also check b"} {
		t.Run(name, func(t *testing.T) {
			fake, client := newFake(t, anthropicWire)
			var session *core.Session
			echo := testkit.MustTool("echo", "Echoes, and steers its Run.", models.ToolEffectRead, func(ctx context.Context, _ struct{}) (string, error) {
				if steer == "" {
					return "echoed", nil
				}
				return "echoed", session.Steer(ctx, models.UserMessage(steer))
			})
			session, err := core.NewSession(context.Background(), core.WithModel(client), core.WithExtension(failAfterOneTurn{}), core.WithTools(echo))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = session.Close(context.Background()) }()
			if first, _ := session.Prompt(context.Background(), models.UserMessage("use-tool [quirk:reasoning]")); first.Status != core.RunStatusFailed {
				t.Fatalf("the first Run settled %q, want failed at its second Turn", first.Status)
			}
			if _, err := session.Continue(context.Background()); err != nil {
				t.Fatal(err)
			}
			requests := fake.Requests()
			if len(requests) != 2 {
				t.Fatalf("%d requests, want 2", len(requests))
			}
			next := string(requests[1].Body)
			if kept := strings.Contains(next, thinks); kept != (steer == "") {
				t.Errorf("the next request holds the reasoning of the first: %v\n%s", kept, next)
			}
			if !strings.Contains(next, steer) {
				t.Errorf("the Steer was not sent:\n%s", next)
			}
		})
	}
}

// The request depends only on the Record and the configuration, so another
// instance that loads the Session sends the same bytes. The second Run is
// refused at its first call, so the Record ends with the prompt that call
// carried.
func TestTheRequestIsTheSameAfterAReload(t *testing.T) {
	fake, client := newFake(t, anthropicWire)
	agents := profile.NewRegistry(nil)
	if err := agents.RegisterAgentProfileInline(profile.AgentProfile{Name: "a", Model: client, Instruction: "sys", Tools: []models.Tool{testkit.DemoEchoTool()}}); err != nil {
		t.Fatal(err)
	}
	mem := store.NewMemoryStore()
	runners := map[string]*host.Runner{"the writing instance": nil, "another instance": nil}
	for name := range runners {
		runner, err := host.New(host.Config{Store: store.Store{Records: mem, Liveness: mem}, Profiles: agents, DefaultAgent: "a"})
		if err != nil {
			t.Fatal(err)
		}
		runners[name] = runner
	}
	ctx := context.Background()
	run, err := runners["the writing instance"].Run(ctx, host.RunRequest{Agent: "a", Prompt: "use-tool [quirk:reasoning]"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runners["the writing instance"].Run(ctx, host.RunRequest{SessionID: run.SessionID, Prompt: "stop here [quirk:overflow]"}); err == nil {
		t.Fatal("the second Run did not stop")
	}
	requests := fake.Requests()
	if len(requests) != 3 {
		t.Fatalf("%d requests, want 3", len(requests))
	}
	sent := string(requests[2].Body)
	if strings.Contains(sent, thinks) {
		t.Fatalf("the second Round still sends the first Round's reasoning:\n%s", sent)
	}
	for name, runner := range runners {
		report, err := runner.Inspect(ctx, run.SessionID, host.InspectConfig{})
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := anthropicWire.wire.Encode(wire.Call{Model: client.Config(), Request: report.Request})
		if err != nil {
			t.Fatal(err)
		}
		if string(encoded.Body) != sent {
			t.Errorf("%s builds another request:\n got %s\nsent %s", name, encoded.Body, sent)
		}
	}
}
