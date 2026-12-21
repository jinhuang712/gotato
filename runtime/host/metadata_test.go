package host_test

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wire"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// SetMetadata stores its keys at once, as this Runner's Instance, and
// releases the Session: a new Runner on the same store reads them and can run
// the Session. An empty value deletes a key, and an empty map writes nothing.
func TestSetMetadataIsStoredAndReleased(t *testing.T) {
	t.Parallel()
	for _, kind := range storeKinds {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			open := sharedStores(t, kind)
			st := open()
			a := newRunnerOn(t, st, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}})
			created, err := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo", Metadata: map[string]string{"gone": "soon"}})
			if err != nil {
				t.Fatal(err)
			}
			if err := a.SetMetadata(ctx, created.ID, map[string]string{"title": "Plans", "gone": ""}); err != nil {
				t.Fatal(err)
			}
			if claim := claimOf(t, st, created.ID); claim.Instance != a.Instance() {
				t.Fatalf("Claim = %+v, want one by %s", claim, a.Instance())
			}
			if loaded, err := st.Records.Load(ctx, created.ID); err != nil || heldOf(loaded) {
				t.Fatalf("Session after SetMetadata = %+v, %v; want released", loaded.Header.Info, err)
			}
			before := len(storedKinds(t, st, created.ID))
			if err := a.SetMetadata(ctx, created.ID, map[string]string{}); err != nil {
				t.Fatalf("an empty map = %v, want nil", err)
			}
			if after := len(storedKinds(t, st, created.ID)); after != before {
				t.Fatalf("an empty map wrote %d Events", after-before)
			}

			b := newRunnerOn(t, open(), profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}})
			doc, err := b.Record(ctx, created.ID)
			if err != nil {
				t.Fatal(err)
			}
			if doc.Metadata["title"] != "Plans" {
				t.Fatalf("title = %q, want Plans", doc.Metadata["title"])
			}
			if _, ok := doc.Metadata["gone"]; ok {
				t.Fatal("an empty value did not delete the key")
			}
			runOn(t, b, created.ID, "hello")
		})
	}
}

// A subscriber of the Session's stream gets each change as metadata_changed.
func TestSetMetadataIsSentToTheSessionsStream(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	runner, _ := newRunner(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}})
	created, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	stream, err := runner.StreamSession(ctx, created.ID, host.StreamFrom{})
	if err != nil {
		t.Fatal(err)
	}
	recorder := testkit.RecordSubscription(stream)
	defer recorder.Close()
	if err := runner.SetMetadata(ctx, created.ID, map[string]string{"title": "Plans"}); err != nil {
		t.Fatal(err)
	}
	if !recorder.Wait(5*time.Second, func(event core.Event) bool {
		changed, ok := event.(core.MetadataChanged)
		return ok && changed.Key == "title" && changed.Value == "Plans"
	}) {
		t.Fatalf("no metadata_changed for the title: %v", recorder.Kinds())
	}
}

func TestSetMetadataDuringARun(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	model := newStagedModel(false, "done")
	runner, st := newRunner(t, profile.AgentProfile{Name: "echo", Model: model})
	id := createMetadataSession(t, runner)
	instance := instanceRecorder(t, runner)
	sub, err := runner.StreamSession(ctx, id, host.StreamFrom{})
	if err != nil {
		t.Fatal(err)
	}
	session := testkit.RecordSubscription(sub)
	t.Cleanup(session.Close)

	done := startRun(t, runner, id, "first")
	release := sync.OnceFunc(func() { close(model.release[0]) })
	defer release()
	waitCall(t, model, 0)
	writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	update := map[string]string{"title": "Plans", "owner": "Ada"}
	if err := runner.SetMetadata(writeCtx, id, update); err != nil {
		t.Fatal(err)
	}
	loaded, err := st.Records.Load(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := runner.Record(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range update {
		if doc.Metadata[key] != value || loaded.Header.Info.Metadata[key] != value {
			t.Fatalf("%s: Record = %q, stored Info = %q, want %q", key, doc.Metadata[key], loaded.Header.Info.Metadata[key], value)
		}
	}
	if err := runner.SetMetadata(writeCtx, id, update); err != nil {
		t.Fatal(err)
	}
	repeated, err := st.Records.Load(ctx, id)
	if err != nil || repeated.Seq != loaded.Seq {
		t.Fatalf("repeated update: head = %d, want %d; err = %v", repeated.Seq, loaded.Seq, err)
	}

	release()
	result := settled(t, done)
	for label, stream := range map[string]*testkit.EventRecorder{"Session": session, "Instance": instance} {
		if !stream.Wait(5*time.Second, func(event core.Event) bool { return event.Kind() == core.EventKindRunEnded }) {
			t.Fatalf("%s stream did not reach run_ended: %v", label, stream.Kinds())
		}
		checkMetadataStream(t, label, stream.Events(), result.Result.RunID)
	}
}

// checkMetadataStream verifies numbering and the placement of the change inside the Run.
func checkMetadataStream(t *testing.T, label string, events []core.Event, runID models.RunID) {
	t.Helper()
	var previous uint64
	var turn, end uint64
	var changes []core.MetadataChanged
	for _, event := range events {
		if event.Class() != core.EventClassStored {
			continue
		}
		number := event.Head().Number
		if number <= previous {
			t.Fatalf("%s stream: %s at %d followed %d", label, event.Kind(), number, previous)
		}
		previous = number
		switch e := event.(type) {
		case core.TurnStarted:
			turn = e.Number
		case core.RunEnded:
			end = e.Number
		case core.MetadataChanged:
			changes = append(changes, e)
		}
	}
	if len(changes) != 2 || changes[0].Key != "owner" || changes[1].Key != "title" {
		t.Fatalf("%s stream: metadata changes = %v, want owner then title", label, changes)
	}
	for _, change := range changes {
		if turn == 0 || change.Number <= turn || change.Number >= end || change.RunID != runID || change.Turn != 1 {
			t.Fatalf("%s stream: metadata header = %+v, want Run %s Turn 1 between %d and %d", label, change.Header, runID, turn, end)
		}
	}
}

func TestSetMetadataDuringARunSurvivesCompactionAndCrash(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	requests := make(chan chan error)
	model := testkit.NewFuncModel(func(ctx context.Context, _ models.ModelRequest) (testkit.Script, error) {
		result := make(chan error, 1)
		select {
		case requests <- result:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		select {
		case err := <-result:
			return testkit.Text("done"), err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	runner, st := newRunnerWith(t, func(cfg *host.Config) {
		cfg.Warm.NoIdleCompaction = true
	}, profile.AgentProfile{Name: "echo", Model: model, Compact: compaction.Compactor{CeilingTokens: -1}})
	id := createMetadataSession(t, runner)
	nextCall := func() chan error {
		t.Helper()
		select {
		case call := <-requests:
			return call
		case <-time.After(5 * time.Second):
			t.Fatal("the model was not called")
			return nil
		}
	}
	for _, word := range []string{"alpha", "bravo"} {
		done := startRun(t, runner, id, prompt(word))
		nextCall() <- nil
		settled(t, done)
	}

	done := startRun(t, runner, id, "compact now")
	first := nextCall()
	writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := runner.SetMetadata(writeCtx, id, map[string]string{"title": "Plans", "scratch": "temporary"}); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"title": "Plans", "scratch": "temporary"}
	checkMetadataReplay(t, st, id, want)

	first <- &wire.Error{Overflow: true}
	retry := nextCall()
	rebuilt := checkMetadataReplay(t, st, id, want)
	var checkpoint *core.CompactionEnded
	for _, event := range rebuilt.Events() {
		if e, ok := event.(core.CompactionEnded); ok && e.Why == core.CompactionWhyOverflow {
			checkpoint = &e
		}
	}
	if checkpoint == nil || checkpoint.Running == "" || checkpoint.Metadata["title"] != "Plans" || checkpoint.Metadata["scratch"] != "temporary" {
		t.Fatalf("mid-Run Checkpoint = %+v, want both metadata keys and a running Run", checkpoint)
	}

	if err := runner.SetMetadata(writeCtx, id, map[string]string{"scratch": ""}); err != nil {
		t.Fatal(err)
	}
	delete(want, "scratch")
	checkMetadataReplay(t, st, id, want)
	retry <- nil
	settled(t, done)
	checkMetadataReplay(t, st, id, want)
}

// checkMetadataReplay reads the durable prefix as it would stand after a crash,
// both from the latest Checkpoint and by replaying the whole log.
func checkMetadataReplay(t *testing.T, st store.Store, id string, want map[string]string) *record.Record {
	t.Helper()
	opened, err := store.Open(t.Context(), st.Records, id)
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := store.View(t.Context(), st.Records, id)
	if err != nil {
		t.Fatal(err)
	}
	full, tail := replayed.Metadata(), opened.Metadata()
	if !maps.Equal(full, tail) {
		t.Fatalf("full replay metadata = %v, Checkpoint replay = %v", full, tail)
	}
	for _, key := range []string{"title", "scratch"} {
		got, ok := full[key]
		value, present := want[key]
		if got != value || ok != present {
			t.Fatalf("replayed %s = %q (present %v), want %q (present %v)", key, got, ok, value, present)
		}
	}
	if !reflect.DeepEqual(opened.Messages(), replayed.Messages()) {
		t.Fatal("Checkpoint replay and full replay rebuilt different Messages")
	}
	return replayed
}

func TestSetMetadataOnAnotherInstanceReturnsNotWriter(t *testing.T) {
	t.Parallel()
	st := memStore()
	model := newStagedModel(false, "done")
	const address = "http://instance-a.example:8080"
	a := messageRunner(t, st, "instance-a", address, model)
	b := messageRunner(t, st, "instance-b", "", testkit.EchoModel{})
	id := createMetadataSession(t, a)
	done := startRun(t, a, id, "first")
	release := sync.OnceFunc(func() { close(model.release[0]) })
	defer release()
	waitCall(t, model, 0)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	err := b.SetMetadata(ctx, id, map[string]string{"title": "Plans"})
	if !models.IsCode(err, host.CodeNotWriter) || !models.NotRun(err) || !models.Retryable(err) {
		t.Fatalf("SetMetadata = %v; want not_writer, not run, retryable", err)
	}
	if got, ok := host.WriterOf(err); !ok || got != address {
		t.Fatalf("WriterOf = %q, %v; want %q", got, ok, address)
	}
	release()
	settled(t, done)
}

func TestSetMetadataRacingRunEnd(t *testing.T) {
	t.Parallel()
	for phase, install := range map[string]func(*host.Runner, func()){
		"before detach":  (*host.Runner).SetBeforeDetach,
		"before release": (*host.Runner).SetBeforeRelease,
	} {
		t.Run(phase, func(t *testing.T) {
			runner, st := newRunner(t)
			id := createMetadataSession(t, runner)
			hold := newHold()
			proceed := sync.OnceFunc(func() { close(hold.proceed) })
			defer proceed()
			install(runner, hold.hook)
			done := startRun(t, runner, id, "first")
			select {
			case <-hold.reached:
			case <-time.After(5 * time.Second):
				t.Fatal("the Run did not reach its end hook")
			}

			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			update := map[string]string{"title": "Plans"}
			if phase == "before release" {
				waiting := instanceRecorder(t, runner)
				written := make(chan error, 1)
				go func() { written <- runner.SetMetadata(ctx, id, update) }()
				if !waiting.Wait(5*time.Second, func(event core.Event) bool { _, ok := event.(host.RunWaiting); return ok }) {
					t.Fatal("SetMetadata did not wait for the releasing Run")
				}
				proceed()
				if err := <-written; err != nil {
					t.Fatal(err)
				}
			} else if err := runner.SetMetadata(ctx, id, update); err != nil {
				t.Fatal(err)
			}
			proceed()
			settled(t, done)
			if got := storedMetadata(t, st, id)["title"]; got != "Plans" {
				t.Fatalf("stored title = %q, want Plans", got)
			}
		})
	}
}

func TestSetMetadataWaitsForAnUnsavedRun(t *testing.T) {
	t.Parallel()
	model := newStagedModel(false, "done")
	runner, st := newRunner(t, profile.AgentProfile{Name: "echo", Model: model})
	id := createMetadataSession(t, runner)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: "first", SkipSave: true})
		done <- err
	}()
	waitCall(t, model, 0)
	waiting := instanceRecorder(t, runner)
	written := make(chan error, 1)
	go func() { written <- runner.SetMetadata(ctx, id, map[string]string{"title": "Plans"}) }()
	if !waiting.Wait(5*time.Second, func(event core.Event) bool { _, ok := event.(host.RunWaiting); return ok }) {
		t.Fatal("SetMetadata did not wait for the unsaved Run")
	}
	close(model.release[0])
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := <-written; err != nil {
		t.Fatal(err)
	}
	if got := storedMetadata(t, st, id)["title"]; got != "Plans" {
		t.Fatalf("stored title = %q, want Plans", got)
	}
}

// createMetadataSession creates the empty Session used by a blocked Run.
func createMetadataSession(t *testing.T, runner *host.Runner) string {
	t.Helper()
	created, err := runner.CreateSession(t.Context(), host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	return created.ID
}

// A reserved key is refused as a Run's Update refuses it, before anything is
// written; a missing Session and a draining Runner are refused too.
func TestSetMetadataRefusals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	runner, st := newRunner(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}})
	created, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	before := len(storedKinds(t, st, created.ID))
	for _, key := range reservedKeys {
		err := runner.SetMetadata(ctx, created.ID, map[string]string{"title": "Plans", key: "x"})
		requireRefused(t, "SetMetadata", key, err)
	}
	if after := len(storedKinds(t, st, created.ID)); after != before {
		t.Fatalf("a refused key wrote %d Events", after-before)
	}
	if err := runner.SetMetadata(ctx, "missing", map[string]string{"title": "Plans"}); !errors.Is(err, record.ErrNotFound) && !models.IsCode(err, models.CodeNotFound) {
		t.Fatalf("SetMetadata of a missing Session = %v, want not found", err)
	}
	if err := runner.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if err := runner.SetMetadata(ctx, created.ID, map[string]string{"title": "Plans"}); !errors.Is(err, host.ErrDraining) {
		t.Fatalf("SetMetadata on a draining Runner = %v, want ErrDraining", err)
	}
}

// SetMetadata writes through the warm copy and leaves it warm, so the next
// Run holds the new value without a load. A value another Instance writes
// makes the copy stale, and the next Run loads the Session again.
func TestRunAfterSetMetadataSeesTheNewValue(t *testing.T) {
	t.Parallel()
	for _, kind := range storeKinds {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			open := sharedStores(t, kind)
			aStore := &tallyStore{parts: partsOf(open())}
			a := warmInstance(t, asStore(aStore), "a", newFakeClock(), warmAgent{testkit.EchoModel{}, host.WarmPolicy{}})
			b := warmInstance(t, open(), "b", newFakeClock(), warmAgent{testkit.EchoModel{}, host.WarmPolicy{}})

			first := runOn(t, a, "", "one")
			if err := a.SetMetadata(ctx, first.SessionID, map[string]string{"title": "From A"}); err != nil {
				t.Fatal(err)
			}
			if a.WarmSessions() != 1 {
				t.Fatalf("A keeps %d warm Sessions after SetMetadata, want 1", a.WarmSessions())
			}
			runOn(t, a, first.SessionID, "two")
			if aStore.Loads() != 0 {
				t.Fatalf("A loaded the Session %d times: SetMetadata did not write through the warm copy", aStore.Loads())
			}
			if got := storedMetadata(t, asStore(aStore), first.SessionID)["title"]; got != "From A" {
				t.Fatalf("title after the Run = %q, want From A", got)
			}

			if err := b.SetMetadata(ctx, first.SessionID, map[string]string{"title": "From B"}); err != nil {
				t.Fatal(err)
			}
			if _, err := a.Run(ctx, host.RunRequest{SessionID: first.SessionID, Prompt: "three", Update: map[string]string{"note": "a"}}); err != nil {
				t.Fatal(err)
			}
			if aStore.Loads() != 1 || aStore.Conflicts() != 0 {
				t.Fatalf("A loaded %d times with %d conflicts, want 1 and 0: the stale copy was not dropped", aStore.Loads(), aStore.Conflicts())
			}
			stored := storedMetadata(t, asStore(aStore), first.SessionID)
			if stored["title"] != "From B" || stored["note"] != "a" {
				t.Fatalf("metadata after A's Run = %v, want B's title and A's note", stored)
			}
		})
	}
}
