package host_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/store"
)

// A Run whose Record is deleted, and created again at the same length, under
// it, fails and writes nothing into the new Record.
func TestRunOfADeletedSessionNeverWritesToTheSessionCreatedAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := testkit.MemStore()
	held := &gateModel{gate: make(chan struct{}), started: make(chan struct{})}
	a := instanceRunner(t, st, "instance-a", held, steadyLiveness)
	s, err := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := a.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "slow"})
		done <- err
	}()
	<-held.started
	old, err := st.Records.Load(ctx, s.ID)
	if err != nil {
		t.Fatal(err)
	}

	// Another process deletes the Record and creates it again, as long as the
	// old one is now.
	if err := st.Records.Delete(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	fresh, err := store.CreateWriter(ctx, st.Records, record.New(record.WithID(s.ID)), "other", store.WithIdle())
	if err != nil {
		t.Fatal(err)
	}
	for {
		loaded, err := st.Records.Load(ctx, s.ID)
		if err != nil {
			t.Fatal(err)
		}
		if loaded.Seq >= old.Seq {
			if loaded.Seq != old.Seq {
				t.Skipf("the new Record cannot be made exactly %d long", old.Seq)
			}
			break
		}
		commit(t, fresh, models.UserMessage("x"))
	}
	before, err := st.Records.Log(ctx, s.ID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}

	close(held.gate)
	if err := <-done; err == nil {
		t.Fatal("the Run of the deleted Session succeeded")
	}
	after, err := st.Records.Log(ctx, s.ID, 0, 0)
	if err != nil || len(after) != len(before) {
		t.Fatalf("the new Record holds %d Entries after the Run (%v), want %d", len(after), err, len(before))
	}
	loaded, err := st.Records.Load(ctx, s.ID)
	if err != nil || loaded.Header.Epoch != fresh.Record().RecordEpoch() {
		t.Fatalf("the new Record's epoch = %q (%v), want %q", loaded.Header.Epoch, err, fresh.Record().RecordEpoch())
	}
}

func commit(t *testing.T, w *store.Writer, message models.Message) {
	t.Helper()
	if err := w.Append(message); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(context.Background(), []core.Event{core.MessageCommitted{Header: core.NewHeader("", "", 0), Message: message, Source: core.MessageSourcePrompt}}); err != nil {
		t.Fatal(err)
	}
}

// The first Run of a new Session writes session_claimed (new_session) before
// the Run's own Events; a Run on an existing Session claims it again (idle),
// and the end of that Run writes session_released.
func TestRunWritesClaimAndRelease(t *testing.T) {
	t.Parallel()
	store := testkit.MemStore()
	a := instanceRunner(t, store, "instance-a", testkit.EchoModel{}, steadyLiveness)
	ctx := context.Background()
	first, err := a.Run(ctx, host.RunRequest{Prompt: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if claims := claimsOf(t, a, first.SessionID); len(claims) != 1 || claims[0].Why != core.ClaimWhyNewSession ||
		!isInstance(claims[0].Instance, "instance-a") || claims[0].Epoch != 1 || claims[0].From != "" {
		t.Fatalf("claims = %+v, want one: instance-a at epoch 1 for a new_session", claims)
	}
	// The first Run of a new Session releases it too: it is busy from its
	// creation until then.
	if firstRecord, err := a.Record(ctx, first.SessionID); err != nil {
		t.Fatal(err)
	} else if events := firstRecord.Events; events[len(events)-1].Kind() != core.EventKindSessionReleased {
		t.Fatalf("the first Run left the Record at %v, want session_released last", numbered(events))
	}
	result, err := a.Run(ctx, host.RunRequest{SessionID: first.SessionID, Prompt: "again"})
	if err != nil {
		t.Fatal(err)
	}
	rec, err := a.Record(ctx, result.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	events := rec.Events
	claimed, started, ended, released := -1, -1, -1, -1
	for i, event := range events {
		switch event.Kind() {
		case core.EventKindSessionClaimed:
			claimed = i
		case core.EventKindRunStarted:
			started = i
		case core.EventKindRunEnded:
			ended = i
		case core.EventKindSessionReleased:
			released = i
		}
	}
	if claimed < 0 || started < 0 || ended < 0 || released < 0 || claimed >= started || started >= ended || ended >= released {
		t.Fatalf("Events = %v, want session_claimed, run_started, run_ended, session_released in that order", numbered(events))
	}
	claim, ok := events[claimed].(core.SessionClaimed)
	if !ok {
		t.Fatalf("events[claimed].(core.SessionClaimed) = %T, want core.SessionClaimed", events[claimed])
	}
	if claim.Why != core.ClaimWhyIdle || !isInstance(claim.Instance, "instance-a") || claim.Epoch != 1 {
		t.Fatalf("claim = %+v, want instance-a at epoch 1, why idle", claim)
	}
	release, ok := events[released].(core.SessionReleased)
	if !ok {
		t.Fatalf("events[released].(core.SessionReleased) = %T, want core.SessionReleased", events[released])
	}
	if !isInstance(release.Instance, "instance-a") || release.Epoch != 1 {
		t.Fatalf("release = %+v, want instance-a at epoch 1", release)
	}
	if released != len(events)-1 {
		t.Fatalf("the Record goes on after session_released: %v", numbered(events))
	}
}

// Another Instance that takes over an idle Session writes session_claimed at
// the next Epoch and names the Instance it took the Session from.
func TestTakeoverWritesClaimWithNextEpochAndFrom(t *testing.T) {
	t.Parallel()
	store := testkit.MemStore()
	a := instanceRunner(t, store, "instance-a", testkit.EchoModel{}, steadyLiveness)
	b := instanceRunner(t, store, "instance-b", testkit.EchoModel{}, steadyLiveness)
	ctx := context.Background()
	first, err := a.Run(ctx, host.RunRequest{Prompt: "one"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Run(ctx, host.RunRequest{SessionID: first.SessionID, Prompt: "two"}); err != nil {
		t.Fatal(err)
	}
	claims := claimsOf(t, b, first.SessionID)
	if len(claims) != 2 {
		t.Fatalf("claims = %+v, want two", claims)
	}
	if !isInstance(claims[0].Instance, "instance-a") || claims[0].Epoch != 1 || claims[0].Why != core.ClaimWhyNewSession {
		t.Fatalf("first claim = %+v", claims[0])
	}
	if got := claims[1]; !isInstance(got.Instance, "instance-b") || got.Epoch != 2 || !isInstance(got.From, "instance-a") || got.Why != core.ClaimWhyIdle {
		t.Fatalf("takeover claim = %+v, want instance-b at epoch 2, from instance-a, why idle", got)
	}
}

// deadHolders makes an Instance see every other Instance as not alive, as if
// their Liveness rows had expired, so it takes over a Session that is busy.
type deadHolders struct {
	testkit.StoreParts

	self string
}

func (s deadHolders) Instance(ctx context.Context, id string) (store.InstanceState, error) {
	if !isInstance(id, s.self) {
		return store.InstanceState{ID: id}, nil
	}
	return s.StoreParts.Instance(ctx, id)
}

// A write the store refuses because another Instance took the Claim is
// published as a session_fenced Instance Event, and the fenced Instance writes
// nothing more.
func TestFencedWritePublishesSessionFenced(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	backing := testkit.MemStore()
	held := &gateModel{gate: make(chan struct{}), started: make(chan struct{})}
	a := instanceRunner(t, backing, "instance-a", held, steadyLiveness)
	b := instanceRunner(t, testkit.AsStore(deadHolders{StoreParts: testkit.PartsOf(backing), self: "instance-b"}), "instance-b", testkit.EchoModel{}, steadyLiveness)
	fenced := instanceRecorder(t, a, core.SubscribeFilter(func(event core.Event) bool {
		return event.Kind() == host.EventKindSessionFenced
	}))
	s, err := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := a.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "slow"})
		done <- err
	}()
	<-held.started
	if _, err := b.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "taken"}); err != nil {
		t.Fatalf("instance-b taking over the Session = %v", err)
	}
	close(held.gate)
	if err := <-done; err == nil {
		t.Fatal("the fenced Run succeeded")
	}
	if !fenced.Wait(testkit.HangLimit, func(_ core.Event) bool { return true }) {
		t.Fatal("no session_fenced was published to instance-a's Instance stream")
	}
	event, ok := fenced.Events()[0].(host.SessionFenced)
	if !ok || !isInstance(event.Instance, "instance-a") || string(event.SessionID) != s.ID {
		t.Fatalf("event = %+v, want session_fenced by instance-a for %s", fenced.Events()[0], s.ID)
	}
	// The fenced Instance wrote nothing after the takeover: its reply is not
	// in the Record.
	rec, err := b.Record(ctx, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, message := range rec.Messages {
		if models.TextOf(message) == "released" {
			t.Fatalf("the fenced Instance's reply is in the Record: %v", rec.Messages)
		}
	}
}

// A Liveness row that lapsed publishes liveness_lapsed once, however many
// writes are then refused.
func TestLapsedLivenessPublishesOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	backing := testkit.MemStore()
	paused := &pausableStore{StoreParts: testkit.PartsOf(backing)}
	a := instanceRunner(t, testkit.AsStore(paused), "instance-a", testkit.EchoModel{}, fastLiveness)
	lapsed := instanceRecorder(t, a, core.SubscribeFilter(func(event core.Event) bool {
		return event.Kind() == host.EventKindLivenessLapsed
	}))
	s, err := a.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	paused.paused.Store(true)
	time.Sleep(2 * fastLiveness.TTL)
	var refused atomic.Int32
	for range 3 {
		if _, err := a.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "late"}); err != nil && !errors.Is(err, context.Canceled) {
			refused.Add(1)
		}
	}
	if refused.Load() != 3 {
		t.Fatalf("%d of 3 late Runs were refused", refused.Load())
	}
	if !lapsed.Wait(testkit.HangLimit, func(core.Event) bool { return true }) {
		t.Fatal("no liveness_lapsed was published")
	}
	time.Sleep(100 * time.Millisecond)
	events := lapsed.Events()
	if len(events) != 1 {
		t.Fatalf("liveness_lapsed was published %d times, want once", len(events))
	}
	if event, ok := events[0].(host.LivenessLapsed); !ok || !isInstance(event.Instance, "instance-a") {
		t.Fatalf("event = %+v, want liveness_lapsed of instance-a", events[0])
	}
}
