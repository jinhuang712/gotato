package core

import (
	"context"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// awaitArrivals blocks until the named number of Tools are inside their
// executors at the same time. It is the deterministic proof that a batch ran
// in parallel: with one worker it never completes.
func awaitArrivals(t *testing.T, arrive chan string, count int) {
	t.Helper()
	for i := range count {
		select {
		case <-arrive:
		case <-time.After(3 * time.Second):
			t.Fatalf("only %d of %d Tools were running at once", i, count)
		}
	}
}

func parallelCallScript(ids ...string) []models.ModelEvent {
	events := make([]models.ModelEvent, 0, len(ids)+1)
	for _, id := range ids {
		events = append(events, models.ModelEvent{Kind: models.ModelEventKindToolCall, ToolCall: &models.ToolCall{
			ID:        models.ToolCallID("call-" + id),
			ToolID:    id,
			Arguments: []byte(`{}`),
		}})
	}
	return append(events, models.ModelEvent{Kind: models.ModelEventKindDone, StopReason: models.StopReasonToolCalls})
}

func TestParallelToolsCommitInSourceOrder(t *testing.T) {
	t.Parallel()
	tracker := &concurrencyTracker{}
	arrive := make(chan string, 2)
	fastRelease := make(chan struct{})
	slowRelease := make(chan struct{})
	first := &namedTool{id: "slow", arrive: arrive, hold: slowRelease, tracker: tracker}
	second := &namedTool{id: "fast", arrive: arrive, hold: fastRelease, tracker: tracker}
	limits := DefaultLimits()
	limits.MaxParallelTools = 2
	model := &recordingModel{scripts: [][]models.ModelEvent{parallelCallScript("slow", "fast"), finalScript("done")}}
	agent, err := NewSession(context.Background(), WithModel(model), WithTools(first, second), WithLimits(limits))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	events, err := agent.Subscribe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = events.Close() }()

	observed := observeToolOrder(events)
	done := goPrompt(context.Background(), agent, "run both")
	awaitArrivals(t, arrive, 2)
	close(fastRelease)
	deadline := time.Now().Add(10 * time.Second)
	for tracker.activeValue() != 1 {
		if time.Now().After(deadline) {
			t.Fatal("the released Tool did not finish while the other was held")
		}
		time.Sleep(time.Millisecond)
	}
	// No Event shows the fast Tool's outcome before the whole group settles,
	// so there is nothing to wait on: the Session goroutine stages it from a
	// channel the worker has already sent on, and this margin covers that hop.
	time.Sleep(50 * time.Millisecond)
	close(slowRelease)
	requireSettled(t, done, "parallel batch did not settle")
	var order toolOrder
	select {
	case order = <-observed:
		if order.err != nil {
			t.Fatal(order.err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Event stream did not reach run_ended")
	}
	if tracker.peakValue() != 2 {
		t.Fatalf("parallel peak = %d", tracker.peakValue())
	}
	if len(order.ends) != 2 || order.ends[0] != "call-fast" {
		t.Fatalf("completion Events did not follow completion order: %v", order.ends)
	}
	if len(order.commits) != 2 || order.commits[0] != "call-slow" || order.commits[1] != "call-fast" {
		t.Fatalf("commitment did not follow source order: %v", order.commits)
	}
}

// toolOrder is the order in which the Tool calls of one Run ended and their
// Results were committed.
type toolOrder struct {
	ends, commits []models.ToolCallID
	err           error
}

// observeToolOrder reads a stream to the end of its Run and then sends the
// order it saw.
//
// The Events of a step are written together, so a ToolEnded is sent only after
// the whole group has settled. A test that fixes the completion order releases
// one Tool only after the other has left its executor and had time to report;
// the stored ToolEnded Events must follow that completion order, while the Tool
// Results commit in source order.
func observeToolOrder(events Subscription) <-chan toolOrder {
	observed := make(chan toolOrder, 1)
	go func() {
		var order toolOrder
		for {
			event, err := events.Next(context.Background())
			if err != nil {
				order.err = err
				break
			}
			switch e := event.(type) {
			case ToolEnded:
				order.ends = append(order.ends, e.CallID)
			case ToolResultCommitted:
				order.commits = append(order.commits, e.CallID)
			}
			if event.Kind() == EventKindRunEnded {
				break
			}
		}
		observed <- order
	}()
	return observed
}

// requireSettled fails the test when the Run of a batch has not ended well
// within three seconds.
func requireSettled(t *testing.T, done <-chan promptResponse, failure string) {
	t.Helper()
	select {
	case response := <-done:
		if response.err != nil {
			t.Fatal(response.err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal(failure)
	}
}

func TestSequentialToolRunsAlone(t *testing.T) {
	t.Parallel()
	tracker := &concurrencyTracker{}
	arrive := make(chan string, 3)
	aRelease := make(chan struct{})
	guardRelease := make(chan struct{})
	bRelease := make(chan struct{})
	limits := DefaultLimits()
	limits.MaxParallelTools = 4
	tools := []models.Tool{
		&namedTool{id: "a", arrive: arrive, hold: aRelease, tracker: tracker},
		&namedTool{id: "guard", arrive: arrive, hold: guardRelease, tracker: tracker, seq: true},
		&namedTool{id: "b", arrive: arrive, hold: bRelease, tracker: tracker},
	}
	model := &recordingModel{scripts: [][]models.ModelEvent{parallelCallScript("a", "guard", "b"), finalScript("done")}}
	agent, err := NewSession(context.Background(), WithModel(model), WithTools(tools...), WithLimits(limits))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()

	done := goPrompt(context.Background(), agent, "run")

	// The Sequential guard splits the batch into single-Tool groups. Each Tool
	// must therefore be observed in its executor alone: a second arrival while
	// one is held would mean the guard ran alongside another Tool.
	expectArrival := func(want string) {
		t.Helper()
		select {
		case got := <-arrive:
			if got != want {
				t.Fatalf("Tool arrival = %q, want %q", got, want)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("Tool %q did not start", want)
		}
	}
	assertAlone := func() {
		t.Helper()
		select {
		case got := <-arrive:
			t.Fatalf("Tool %q started while another was still running", got)
		case <-time.After(100 * time.Millisecond):
		}
	}

	expectArrival("a")
	assertAlone()
	close(aRelease)
	expectArrival("guard")
	assertAlone()
	close(guardRelease)
	expectArrival("b")
	close(bRelease)

	requireSettled(t, done, "sequential batch did not settle")
	if tracker.peakValue() != 1 {
		t.Fatalf("a Sequential Tool ran alongside others: peak = %d", tracker.peakValue())
	}
}

func TestParallelWorkerBoundIsRespected(t *testing.T) {
	t.Parallel()
	tracker := &concurrencyTracker{}
	arrive := make(chan string, 4)
	release := make(chan struct{})
	limits := DefaultLimits()
	limits.MaxParallelTools = 2
	tools := []models.Tool{
		&namedTool{id: "one", arrive: arrive, hold: release, tracker: tracker},
		&namedTool{id: "two", arrive: arrive, hold: release, tracker: tracker},
		&namedTool{id: "three", arrive: arrive, hold: release, tracker: tracker},
		&namedTool{id: "four", arrive: arrive, hold: release, tracker: tracker},
	}
	model := &recordingModel{scripts: [][]models.ModelEvent{parallelCallScript("one", "two", "three", "four"), finalScript("done")}}
	agent, err := NewSession(context.Background(), WithModel(model), WithTools(tools...), WithLimits(limits))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	done := goPrompt(context.Background(), agent, "run")

	// Exactly two Tools may be inside their executors; a third must wait for
	// the first group to settle.
	awaitArrivals(t, arrive, 2)
	select {
	case id := <-arrive:
		t.Fatalf("Tool %q started while the worker bound was already full", id)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	awaitArrivals(t, arrive, 2)
	requireSettled(t, done, "bounded batch did not settle")
	if tracker.peakValue() != 2 {
		t.Fatalf("worker bound not exercised: peak = %d", tracker.peakValue())
	}
}
