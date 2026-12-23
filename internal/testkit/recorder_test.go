package testkit_test

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

func TestFakeToolAndEventRecorder(t *testing.T) {
	tool := testkit.NewFakeTool("fake", "result")
	model := testkit.NewFakeModel(
		testkit.ToolCalls(models.ToolCall{ID: "c1", ToolID: "fake", Arguments: []byte(`{"x":1}`)}),
		testkit.Text("done"),
	)
	agent, err := core.NewSession(context.Background(), core.WithModel(model), core.WithTools(tool))
	if err != nil {
		t.Fatal(err)
	}
	recorder := testkit.RecordEvents(agent)
	defer recorder.Close()
	defer func() { _ = agent.Close(context.Background()) }()
	if _, err := agent.Prompt(context.Background(), models.UserMessage("go")); err != nil {
		t.Fatal(err)
	}
	if tool.Calls() != 1 || string(tool.Uses()[0].Arguments) != `{"x":1}` {
		t.Fatalf("uses = %+v", tool.Uses())
	}
	kinds := recorder.Kinds()
	if len(kinds) == 0 || kinds[0] != core.EventKindRunStarted || kinds[len(kinds)-1] != core.EventKindRunEnded {
		t.Fatalf("kinds = %v", kinds)
	}
	if len(recorder.OfKind(core.EventKindToolEnded)) != 1 {
		t.Fatalf("tool end events = %d", len(recorder.OfKind(core.EventKindToolEnded)))
	}
	// Stored Events are numbered by their position in the Record, in order.
	var last uint64
	for _, event := range recorder.Events() {
		if event.Class() != core.EventClassStored {
			continue
		}
		if number := event.Head().Number; number <= last {
			t.Fatalf("%s numbered %d after %d", event.Kind(), number, last)
		} else {
			last = number
		}
	}
	recorder.Reset()
	if len(recorder.Events()) != 0 {
		t.Fatal("reset did not clear")
	}
}

func TestEventRecorderWaitsForAMatchingEvent(t *testing.T) {
	model := testkit.NewFakeModel(testkit.Text("done"))
	agent, err := core.NewSession(context.Background(), core.WithModel(model))
	if err != nil {
		t.Fatal(err)
	}
	recorder := testkit.RecordEvents(agent)
	defer recorder.Close()
	defer func() { _ = agent.Close(context.Background()) }()
	if recorder.Wait(10*time.Millisecond, func(e core.Event) bool { return e.Kind() == core.EventKindRunEnded }) {
		t.Fatal("Wait matched an Event before any Run")
	}
	if _, err := agent.Prompt(context.Background(), models.UserMessage("go")); err != nil {
		t.Fatal(err)
	}
	if !recorder.Wait(time.Second, func(e core.Event) bool { return e.Kind() == core.EventKindRunEnded }) {
		t.Fatalf("Wait did not see run_ended in %v", recorder.Kinds())
	}
}

// A waiter must learn that the Subscription ended when it ends, and not when
// its own time is up. The end and the wait race, so the test takes many turns.
func TestEventRecorderWaitEndsWithTheSubscription(t *testing.T) {
	const turns, limit = 300, 2 * time.Second
	for range turns {
		sub := &endingSubscription{end: make(chan struct{})}
		recorder := testkit.RecordSubscription(sub)
		time.AfterFunc(100*time.Microsecond, func() { close(sub.end) })
		start := time.Now()
		if recorder.Wait(limit, func(core.Event) bool { return false }) {
			t.Fatal("Wait matched an Event of an empty Subscription")
		}
		if elapsed := time.Since(start); elapsed >= limit {
			t.Fatalf("Wait took %s after the Subscription ended", elapsed)
		}
	}
}

// endingSubscription has no Event and ends when end is closed.
type endingSubscription struct{ end chan struct{} }

func (s *endingSubscription) Next(context.Context) (core.Event, error) {
	<-s.end
	return nil, io.EOF
}

func (s *endingSubscription) Close() error { return nil }

func (s *endingSubscription) End() {}

// Reset drops the Events published before it, those the recorder has not read
// yet among them.
func TestEventRecorderResetDropsWhatWasPublishedBeforeIt(t *testing.T) {
	agent, err := core.NewSession(context.Background(), core.WithModel(testkit.EchoModel{}))
	if err != nil {
		t.Fatal(err)
	}
	recorder := testkit.RecordEvents(agent)
	defer recorder.Close()
	defer func() { _ = agent.Close(context.Background()) }()
	for range 200 {
		if _, err := agent.Prompt(context.Background(), models.UserMessage("go")); err != nil {
			t.Fatal(err)
		}
		recorder.Reset()
		if kinds := recorder.Kinds(); len(kinds) != 0 {
			t.Fatalf("%v came after the reset", kinds)
		}
	}
}
