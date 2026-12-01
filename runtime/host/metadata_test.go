package host_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
)

// SetMetadata stores its keys at once, as this Runner's Instance, and
// releases the Session: a new Runner on the same store reads them and can run
// the Session. An empty value deletes a key, and an empty map writes nothing.
func TestSetMetadataIsStoredAndReleased(t *testing.T) {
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

// While a Run of this Runner holds the Session, SetMetadata is refused as
// busy, even under the wait policy, and writes nothing.
func TestSetMetadataIsBusyWhileARunHoldsTheSession(t *testing.T) {
	ctx := context.Background()
	block := make(chan struct{})
	model := testkit.NewFakeModel(testkit.Text("slow"))
	model.Block = block
	runner := warmInstance(t, memStore(), "a", newFakeClock(), warmAgent{model, host.WarmPolicy{}})
	created, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Go(func() { _, _ = runner.Run(ctx, host.RunRequest{SessionID: created.ID, Prompt: "first"}) })
	waitFor(t, func() bool { return model.Calls() == 1 })
	err = runner.SetMetadata(ctx, created.ID, map[string]string{"title": "Plans"})
	close(block)
	wg.Wait()
	if !errors.Is(err, host.ErrBusy) {
		t.Fatalf("SetMetadata during a Run = %v, want ErrBusy", err)
	}
	doc, err := runner.Record(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := doc.Metadata["title"]; ok {
		t.Fatal("a refused SetMetadata wrote its key")
	}
}

// A reserved key is refused as a Run's Update refuses it, before anything is
// written; a missing Session and a draining Runner are refused too.
func TestSetMetadataRefusals(t *testing.T) {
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
