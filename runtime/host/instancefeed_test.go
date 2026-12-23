package host_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// SubscribeInstance carries the Events of every Session of every Agent, and
// ForAgents keeps those of the named Agents. The Instance Events, the store's
// timings, are there and are not in a Run's stream.
func TestSubscribeInstanceSeesAllAgentsAndForAgentsFilters(t *testing.T) {
	t.Parallel()
	runner, _ := newRunnerWith(t, noWarm,
		profile.AgentProfile{Name: "alpha", Model: testkit.EchoModel{}},
		profile.AgentProfile{Name: "beta", Model: testkit.EchoModel{}},
	)
	ctx := context.Background()
	all := instanceRecorder(t, runner)
	onlyBeta := instanceRecorder(t, runner, host.ForAgents("beta"))

	var streamed []core.Event
	sink := func(event core.Event) error { streamed = append(streamed, event); return nil }
	sessions := map[string]string{}
	for _, agent := range []string{"alpha", "beta"} {
		result, err := runner.StreamRun(ctx, host.RunRequest{Agent: agent, Prompt: "hi " + agent}, sink)
		if err != nil {
			t.Fatal(err)
		}
		sessions[agent] = result.SessionID
		// A second Run loads the Session, which is an Instance Event.
		if _, err := runner.Run(ctx, host.RunRequest{SessionID: result.SessionID, Prompt: "again"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, event := range streamed {
		if event.Class() == core.EventClassInstance {
			t.Fatalf("a Run's stream carries the Instance Event %s", event.Kind())
		}
	}

	savedTwice := func(session string) func() bool {
		return func() bool {
			saves, ended := 0, 0
			for _, event := range all.Events() {
				if string(event.Head().SessionID) != session {
					continue
				}
				switch event.Kind() {
				case host.EventKindSessionSaved:
					saves++
				case core.EventKindRunEnded:
					ended++
				}
			}
			// A stored Event reaches the stream on the Session's way, and a
			// store timing on the Runner's, so one can arrive before the other.
			return saves >= 2 && ended >= 2
		}
	}
	testkit.Eventually(t, "two Runs of alpha on the Instance's stream", savedTwice(sessions["alpha"]))
	testkit.Eventually(t, "two Runs of beta on the Instance's stream", savedTwice(sessions["beta"]))
	testkit.Eventually(t, "two Runs on beta's own stream", func() bool {
		saves, ended := 0, 0
		for _, event := range onlyBeta.Events() {
			switch event.Kind() {
			case host.EventKindSessionSaved:
				saves++
			case core.EventKindRunEnded:
				ended++
			}
		}
		return saves >= 2 && ended >= 2
	})

	countsOf := func(rec *testkit.EventRecorder, session string) map[core.EventKind]int {
		counts := map[core.EventKind]int{}
		for _, event := range rec.Events() {
			if string(event.Head().SessionID) == session {
				counts[event.Kind()]++
			}
		}
		return counts
	}
	for agent, id := range sessions {
		counts := countsOf(all, id)
		if counts[core.EventKindRunEnded] != 2 || counts[host.EventKindSessionSaved] < 2 || counts[host.EventKindSessionLoaded] < 1 {
			t.Fatalf("the Instance stream's Events of %s's Session = %v, want its two Runs and the store's timings", agent, counts)
		}
	}
	for _, event := range onlyBeta.Events() {
		if got := string(event.Head().SessionID); got != "" && got != sessions["beta"] {
			t.Fatalf("ForAgents(beta) let through %s of Session %q (alpha is %s, beta is %s)", event.Kind(), got, sessions["alpha"], sessions["beta"])
		}
	}
	counts := countsOf(onlyBeta, sessions["beta"])
	if counts[core.EventKindRunEnded] != 2 || counts[host.EventKindSessionSaved] < 2 || counts[host.EventKindSessionLoaded] < 1 {
		t.Fatalf("ForAgents(beta) = %v, want beta's Runs and its Instance Events", counts)
	}
}

// A load and a save are Instance Events: they time the store, they go to the
// Instance's subscribers, and they are neither in a Run's stream nor in the
// Session's Record.
func TestStoreEventsAreInstanceEvents(t *testing.T) {
	t.Parallel()
	// No warm copy, so the second Run loads the Session and times the load.
	runner, st := newRunnerWith(t, noWarm, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}, ModelName: "echo"})
	instance := instanceRecorder(t, runner)
	ctx := context.Background()
	first, err := runner.Run(ctx, host.RunRequest{Prompt: "one"})
	if err != nil {
		t.Fatal(err)
	}

	var events []core.Event
	result, err := runner.StreamRun(ctx, host.RunRequest{SessionID: first.SessionID, Prompt: "two"}, func(event core.Event) error {
		events = append(events, event)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if kinds := testkit.KindsOf(events); len(kinds) == 0 || !slices.Contains(kinds, core.EventKindRunStarted) || kinds[len(kinds)-1] != core.EventKindRunEnded {
		t.Fatalf("the Run's stream = %v, want it to hold run_started and end at run_ended", kinds)
	}
	for _, event := range events {
		if event.Class() == core.EventClassInstance {
			t.Fatalf("the Run's stream carries the Instance Event %s", event.Kind())
		}
	}

	isSaved := func(event core.Event) bool {
		saved, ok := event.(host.SessionSaved)
		return ok && saved.RunID == result.Result.RunID
	}
	if !instance.Wait(testkit.HangLimit, isSaved) {
		t.Fatalf("the Instance stream never saw the save of %s: %v", result.Result.RunID, instance.Kinds())
	}
	var loaded host.SessionLoaded
	var saved host.SessionSaved
	for _, event := range instance.Events() {
		switch e := event.(type) {
		case host.SessionLoaded:
			if string(e.SessionID) == first.SessionID {
				loaded = e
			}
		case host.SessionSaved:
			if e.RunID == result.Result.RunID {
				saved = e
			}
		}
	}
	if loaded.Kind() == "" || loaded.RunID != "" || loaded.Number != 0 || loaded.Messages != first.Messages || loaded.ElapsedMS < 0 || loaded.Failed {
		t.Fatalf("session_loaded = %+v, want the %d stored messages", loaded, first.Messages)
	}
	if string(saved.SessionID) != first.SessionID || saved.Messages != result.Messages || saved.Failed {
		t.Fatalf("session_saved = %+v, want %d messages", saved, result.Messages)
	}

	// They time the store; they are not part of the Session's own Record.
	stored, err := store.StoredEvents(ctx, st.Records, first.SessionID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range stored {
		if event.Class() == core.EventClassInstance {
			t.Fatalf("the Record holds %s", event.Kind())
		}
	}
}

func TestStoreEventsFlagFailuresWithoutTheirText(t *testing.T) {
	t.Parallel()
	store := &failingSaveStore{StoreParts: testkit.PartsOf(testkit.MemStore()), failFinal: true}
	runner, err := host.New(host.Config{Store: testkit.AsStore(store), Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}}), DefaultAgent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	instance := instanceRecorder(t, runner)
	ctx := context.Background()
	sink := func(core.Event) error { return nil }
	if _, err := runner.StreamRun(ctx, host.RunRequest{Prompt: "hi"}, sink); !errors.Is(err, host.ErrNotPersisted) {
		t.Fatalf("err = %v, want ErrNotPersisted", err)
	}
	if _, err := runner.StreamRun(ctx, host.RunRequest{SessionID: "missing", Prompt: "hi"}, sink); !errors.Is(err, record.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	instance.Wait(testkit.HangLimit, func(event core.Event) bool {
		loaded, ok := event.(host.SessionLoaded)
		return ok && loaded.Failed
	})
	var flagged []core.EventKind
	for _, event := range instance.Events() {
		raw, err := core.MarshalEvent(event)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "disk full") {
			t.Fatalf("%s carries the store's error text: %s", event.Kind(), raw)
		}
		switch e := event.(type) {
		case host.SessionSaved:
			if e.Failed {
				flagged = append(flagged, e.Kind())
			}
		case host.SessionLoaded:
			if e.Failed {
				flagged = append(flagged, e.Kind())
			}
		}
	}
	if len(flagged) != 2 || flagged[0] != host.EventKindSessionSaved || flagged[1] != host.EventKindSessionLoaded {
		t.Fatalf("flagged = %v, want the failed save and the failed load", flagged)
	}
}
