package host_test

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// readUntilEnd reads a stream on its own goroutine, as an HTTP handler does,
// and reports the numbers of the stored Events it delivered and the error it
// ended with.
func readUntilEnd(stream core.Subscription) <-chan streamEnd {
	ended := make(chan streamEnd, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var end streamEnd
		for {
			event, err := stream.Next(ctx)
			if err != nil {
				end.err = err
				ended <- end
				return
			}
			if event.Class() == core.EventClassStored {
				end.numbers = append(end.numbers, event.Head().Number)
			}
		}
	}()
	return ended
}

type streamEnd struct {
	numbers []uint64
	err     error
}

// Opening a Record created again for a tool toggle or a compaction writes a
// claim numbered one past an old stream's cursor when the two Records have
// the same length. The claim never reaches the old stream, which ends.
func TestOpeningARecordCreatedAgainSendsNoClaimToAnOldStream(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	changes := []struct {
		name   string
		change func(runner *host.Runner, id string)
	}{
		{"a tool toggle", func(runner *host.Runner, id string) {
			_, _ = runner.SetToolActive(ctx, id, "probe", false)
		}},
		{"a compaction", func(runner *host.Runner, id string) {
			_, _ = runner.Compact(ctx, id, compaction.CompactConfig{KeepMessages: 2})
		}},
	}
	for _, c := range changes {
		t.Run(c.name, func(t *testing.T) {
			// Each try leaked the claim about half the time before the fix.
			for try := range 20 {
				store := &watchedStore{parts: partsOf(memStore())}
				a, b := recreatedRunner(t, "a", asStore(store), -1), recreatedRunner(t, "b", asStore(store), -1)
				id := fmt.Sprintf("session-%d", try)
				shape := func(runner *host.Runner) {
					if _, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo", ID: id}); err != nil {
						t.Fatal(err)
					}
					if _, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: "one"}); err != nil {
						t.Fatal(err)
					}
				}
				shape(a)
				emptyBefore := store.emptyReads.Load()
				stream, err := a.StreamSession(ctx, id, host.StreamFrom{})
				if err != nil {
					t.Fatal(err)
				}
				readNumbers(t, stream, int(stream.Head))
				// The catch-up's last, empty read, before the delete.
				store.waitLive(t, emptyBefore)
				ended := readUntilEnd(stream)
				if err := b.DeleteSession(ctx, id); err != nil {
					t.Fatal(err)
				}
				shape(b)
				if again, err := store.Load(ctx, id); err != nil || again.Seq != stream.Head {
					t.Fatalf("the new Record ends at %d (%v), want the old one's %d", again.Seq, err, stream.Head)
				}
				c.change(a, id)
				select {
				case end := <-ended:
					if len(end.numbers) > 0 {
						t.Fatalf("try %d: the old stream delivered Events %v of the Record created again", try, end.numbers)
					}
					if !errors.Is(end.err, host.ErrCannotResume) {
						t.Fatalf("try %d: the old stream ended with %v, want cannot_resume", try, end.err)
					}
				case <-time.After(5 * time.Second):
					t.Fatalf("try %d: the old stream never ended", try)
				}
				_ = stream.Close()
			}
		})
	}
}

// waitEnd waits for a stream read by readUntilEnd to end, and fails the test
// if it delivered a stored Event or ended with anything but cannot_resume or
// not found.
func waitEnd(t *testing.T, ended <-chan streamEnd) {
	t.Helper()
	select {
	case end := <-ended:
		if len(end.numbers) > 0 {
			t.Fatalf("the old stream delivered Events %v of the Record created again", end.numbers)
		}
		if !errors.Is(end.err, host.ErrCannotResume) && !errors.Is(end.err, record.ErrNotFound) {
			t.Fatalf("the old stream ended with %v, want cannot_resume or not found", end.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the old stream never ended")
	}
}

// A stream of a Record created again is not held back by a stream of the old
// Record on the same instance: each Record has a Feed of its own, so the new
// stream's catch-up rejoins the live Events at the new Record's last number,
// not at the old one's. Opening it also ends the old stream, which this
// instance now knows to be of a Record that was created again.
func TestNewStreamIsNotHeldBackByAStreamOfTheOldRecord(t *testing.T) {
	t.Parallel()
	store := &watchedStore{parts: partsOf(memStore())}
	// No looks: one that fell between the delete and the create would end the
	// old stream with not found, by chance.
	a, b := recreatedRunner(t, "a", asStore(store), -1), recreatedRunner(t, "b", asStore(store), -1)
	ctx := context.Background()
	first, err := a.Run(ctx, host.RunRequest{Prompt: "one"})
	if err != nil {
		t.Fatal(err)
	}
	id := first.SessionID
	emptyBefore := store.emptyReads.Load()
	old, err := a.StreamSession(ctx, id, host.StreamFrom{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = old.Close() }()
	// The old stream follows a Run live, so this instance's Feed has seen the
	// old Record's last number.
	if _, err := a.Run(ctx, host.RunRequest{SessionID: id, Prompt: "two"}); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	oldHead := loaded.Seq
	readNumbers(t, old, int(oldHead))
	// Wait for the old stream's catch-up to read its last, empty page, so it is live
	// before the delete: a read during the delete would end it with not found.
	store.waitLive(t, emptyBefore)
	oldEnded := readUntilEnd(old)

	if err := b.DeleteSession(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := b.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo", ID: id}); err != nil {
		t.Fatal(err)
	}
	fresh, err := a.StreamSession(ctx, id, host.StreamFrom{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fresh.Close() }()
	if fresh.Head >= oldHead {
		t.Fatalf("the new Record ends at %d, want before the old one's %d", fresh.Head, oldHead)
	}
	readNumbers(t, fresh, int(fresh.Head))
	wait, cancel := context.WithTimeout(ctx, time.Second)
	event, err := fresh.Next(wait)
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("the stream of the new Record, idle at its last Event, gave %v, %v; want it to wait", event, err)
	}

	// A Run of the new Record on this instance reaches the new stream live.
	if _, err := a.Run(ctx, host.RunRequest{SessionID: id, Prompt: "new"}); err != nil {
		t.Fatal(err)
	}
	rec, err := a.Record(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	got := readNumbers(t, fresh, int(rec.Seq-fresh.Head))
	if want := consecutive(fresh.Head+1, int(rec.Seq-fresh.Head)); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("the new stream delivered %v, want %v", got, want)
	}
	waitEnd(t, oldEnded)
}

// loadGate holds the next Load, once armed, after the store has answered it,
// so a caller works with what it read while the store changes.
type loadGate struct {
	parts

	armed   atomic.Bool
	loaded  chan struct{}
	release chan struct{}
}

func (g *loadGate) Load(ctx context.Context, id string) (record.Loaded, error) {
	loaded, err := g.parts.Load(ctx, id)
	if g.armed.CompareAndSwap(true, false) {
		g.loaded <- struct{}{}
		select {
		case <-g.release:
		case <-ctx.Done():
			return record.Loaded{}, ctx.Err()
		}
	}
	return loaded, err
}

// holdOnce holds its next reply, once armed, until its gate opens.
type holdOnce struct {
	inner   models.Model
	armed   atomic.Bool
	started chan struct{}
	gate    chan struct{}
}

func (m *holdOnce) Stream(ctx context.Context, request models.ModelRequest) (models.ModelStream, error) {
	if m.armed.CompareAndSwap(true, false) {
		close(m.started)
		select {
		case <-m.gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return m.inner.Stream(ctx, request)
}

// Config states nothing: no window, no retention, no sampling.
func (m *holdOnce) Config() models.ModelConfig { return models.ModelConfig{} }

// A stream that read the old Record's epoch, and opens while the Session is
// deleted and created again and a Run on this instance opens the new Record,
// does not follow the new Record: it is refused, or it ends, and it delivers
// none of the Run's Events as if they continued the old Record.
func TestStreamThatReadTheOldRecordDoesNotFollowTheNewOne(t *testing.T) {
	t.Parallel()
	store := memStore()
	gate := &loadGate{parts: partsOf(store), loaded: make(chan struct{}, 1), release: make(chan struct{})}
	model := &holdOnce{inner: testkit.DemoModel{}, started: make(chan struct{}), gate: make(chan struct{})}
	a, err := host.New(host.Config{
		Store: asStore(gate), Instance: "a", StreamPoll: -1,
		Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: model, Tools: []models.Tool{testkit.DemoEchoTool()}}), DefaultAgent: "echo",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close(context.Background()) })
	b := recreatedRunner(t, "b", store, -1)
	ctx := context.Background()
	first, err := b.Run(ctx, host.RunRequest{Prompt: "one"})
	if err != nil {
		t.Fatal(err)
	}
	id := first.SessionID
	before, err := store.Records.Load(ctx, id)
	if err != nil {
		t.Fatal(err)
	}

	// The stream reads the old Record, and is held before it starts.
	type opened struct {
		stream *host.SessionStream
		err    error
	}
	result := make(chan opened, 1)
	gate.armed.Store(true)
	go func() {
		stream, err := a.StreamSession(ctx, id, host.StreamFrom{After: before.Seq})
		result <- opened{stream, err}
	}()
	select {
	case <-gate.loaded:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream never read the Record")
	}

	// Meanwhile the Session is deleted and created again, and a Run on this
	// instance opens the new Record and is held at its model call.
	if err := b.DeleteSession(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := b.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo", ID: id}); err != nil {
		t.Fatal(err)
	}
	model.armed.Store(true)
	ran := make(chan error, 1)
	go func() {
		_, err := a.Run(ctx, host.RunRequest{SessionID: id, Prompt: "use-tool"})
		ran <- err
	}()
	select {
	case <-model.started:
	case <-time.After(5 * time.Second):
		t.Fatal("the Run never called its model")
	}
	held, err := store.Records.Load(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if held.Seq > before.Seq {
		t.Fatalf("the new Record is at %d while the Run is held, want at most %d", held.Seq, before.Seq)
	}
	close(gate.release)
	got := <-result
	close(model.gate)
	if err := <-ran; err != nil {
		t.Fatal(err)
	}
	after, err := store.Records.Load(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if after.Seq <= before.Seq {
		t.Fatalf("the new Record ends at %d, want past %d", after.Seq, before.Seq)
	}
	if got.err != nil {
		if !errors.Is(got.err, host.ErrCannotResume) {
			t.Fatalf("the stream was refused with %v, want cannot_resume", got.err)
		}
		return
	}
	defer func() { _ = got.stream.Close() }()
	endsWithoutNewEvents(t, got.stream)
}

// A stream that is cut ends at once: the Events queued for it, which the
// client has not read, are not delivered after the cut.
func TestACutStreamEndsAtOnce(t *testing.T) {
	t.Parallel()
	store := &watchedStore{parts: partsOf(memStore())}
	a := recreatedRunner(t, "a", asStore(store), -1)
	ctx := context.Background()
	first, err := a.Run(ctx, host.RunRequest{Prompt: "one"})
	if err != nil {
		t.Fatal(err)
	}
	batchesBefore := store.batches.Load()
	stream, err := a.StreamSession(ctx, first.SessionID, host.StreamFrom{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Close() }()
	// Let the catch-up read the Record, so its Events wait for the client.
	store.waitBatchRead(t, batchesBefore)
	if err := a.DeleteSession(ctx, first.SessionID); err != nil {
		t.Fatal(err)
	}
	read, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	event, err := stream.Next(read)
	if !errors.Is(err, record.ErrNotFound) {
		t.Fatalf("the cut stream gave %v, %v; want not found at once", event, err)
	}
}

// A stream that opens on a Record created again ends the streams of the old
// Record on its instance at once, with cannot_resume, and before any later
// write of this instance does.
func TestOpeningAStreamOfARecordCreatedAgainEndsTheOldStreams(t *testing.T) {
	t.Parallel()
	store := &watchedStore{parts: partsOf(memStore())}
	// No looks: one that fell between the delete and the create would end the
	// old stream with not found, by chance.
	a, b := recreatedRunner(t, "a", asStore(store), -1), recreatedRunner(t, "b", asStore(store), -1)
	ctx := context.Background()
	first, err := a.Run(ctx, host.RunRequest{Prompt: "one"})
	if err != nil {
		t.Fatal(err)
	}
	id := first.SessionID
	emptyBefore := store.emptyReads.Load()
	old, err := a.StreamSession(ctx, id, host.StreamFrom{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = old.Close() }()
	readNumbers(t, old, int(old.Head))
	// Wait for the old stream's catch-up to read its last, empty page, so it is live
	// before the delete.
	store.waitLive(t, emptyBefore)
	oldEnded := readUntilEnd(old)

	if err := b.DeleteSession(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := b.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo", ID: id}); err != nil {
		t.Fatal(err)
	}
	fresh, err := a.StreamSession(ctx, id, host.StreamFrom{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fresh.Close() }()
	select {
	case end := <-oldEnded:
		if len(end.numbers) > 0 || !errors.Is(end.err, host.ErrCannotResume) {
			t.Fatalf("the old stream delivered %v and ended with %v, want nothing and cannot_resume", end.numbers, end.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the old stream stayed open after a stream of the new Record opened on its instance")
	}
}

// holdStore holds one call of a store, once armed, and says when it is held.
// A held Append has written already: it is held on its way back to the caller.
// A held Load has read already, too. Each kind of call has its own release, so
// that a call is let go by the test that means it, whichever of the two reaches
// its wait first: a goroutine that has said it is held may be slow to wait.
type holdStore struct {
	parts

	armAppend, armLoad         atomic.Bool
	held                       chan struct{}
	releaseAppend, releaseLoad chan struct{}
}

func newHoldStore(st store.Store) *holdStore {
	return &holdStore{parts: partsOf(st), held: make(chan struct{}, 4), releaseAppend: make(chan struct{}), releaseLoad: make(chan struct{})}
}

func (h *holdStore) hold(release <-chan struct{}) {
	h.held <- struct{}{}
	<-release
}

func (h *holdStore) Append(ctx context.Context, id string, after uint64, entries []record.Entry, summary record.Header) error {
	err := h.parts.Append(ctx, id, after, entries, summary)
	if err == nil && h.armAppend.CompareAndSwap(true, false) {
		h.hold(h.releaseAppend)
	}
	return err
}

func (h *holdStore) Load(ctx context.Context, id string) (record.Loaded, error) {
	loaded, err := h.parts.Load(ctx, id)
	if err == nil && h.armLoad.CompareAndSwap(true, false) {
		h.hold(h.releaseLoad)
	}
	return loaded, err
}

// cutRaceRunners builds the instance "a", whose store calls the test can hold,
// and the instance "b" on the same store, and runs a Session once on a.
func cutRaceRunners(t *testing.T) (a, b *host.Runner, held *holdStore, id string) {
	t.Helper()
	held = newHoldStore(memStore())
	a = recreatedRunner(t, "a", asStore(held), 10*time.Millisecond)
	b = recreatedRunner(t, "b", asStore(held), 10*time.Millisecond)
	first, err := a.Run(context.Background(), host.RunRequest{Prompt: "one"})
	if err != nil {
		t.Fatal(err)
	}
	return a, b, held, first.SessionID
}

// notCut fails the test when the stream was cut. Next returns the cut error
// first if there is one; with a canceled context it returns an Event or the
// context's error otherwise.
func notCut(t *testing.T, stream *host.SessionStream) {
	t.Helper()
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := stream.Next(gone); errors.Is(err, host.ErrCannotResume) || errors.Is(err, record.ErrNotFound) {
		t.Fatalf("the stream of the Record created again was cut with %v", err)
	}
}

// cut fails the test unless the stream was cut with cannot_resume.
func cut(t *testing.T, stream *host.SessionStream) {
	t.Helper()
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := stream.Next(gone); !errors.Is(err, host.ErrCannotResume) {
		t.Fatalf("the stream of the Record replaced was not cut, Next returned %v", err)
	}
}

// An open writes its claim, and only then cuts the streams of other Records. If
// the Record is deleted and created again on another instance in between, and a
// client streams the new Record on this instance, that stream is of the newest
// Record, and the open must not cut it.
func TestOpenDoesNotCutAStreamOfANewerRecord(t *testing.T) {
	t.Parallel()
	a, b, held, id := cutRaceRunners(t)
	ctx := context.Background()

	held.armAppend.Store(true)
	opened := make(chan error, 1)
	go func() {
		_, err := a.Run(ctx, host.RunRequest{SessionID: id, Prompt: "two"})
		opened <- err
	}()
	<-held.held // a's claim is written, and a has not cut any stream yet

	if err := held.Delete(ctx, id); err != nil { // as an Instance that did not check would
		t.Fatal(err)
	}
	if _, err := b.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo", ID: id}); err != nil {
		t.Fatal(err)
	}
	stream, err := a.StreamSession(ctx, id, host.StreamFrom{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Close() }()

	close(held.releaseAppend)
	// a's Run ended; its Session was deleted under it.
	if err := <-opened; !models.IsCode(err, models.CodeNotFound) {
		t.Fatalf("the Run of a deleted Session ended with %v, want not_found", err)
	}
	notCut(t, stream)
}

// A stream that read the Record before the open did, but only started after it,
// may be of an older Record: the open reads the Record again to tell, and cuts
// it when the Record has another epoch.
func TestOpenCutsAStreamOfAnOlderRecordThatStartsLate(t *testing.T) {
	t.Parallel()
	a, b, held, id := cutRaceRunners(t)
	ctx := context.Background()

	// The stream reads the Record, and is held before it starts.
	held.armLoad.Store(true)
	type result struct {
		stream *host.SessionStream
		err    error
	}
	started := make(chan result, 1)
	go func() {
		stream, err := a.StreamSession(ctx, id, host.StreamFrom{})
		started <- result{stream, err}
	}()
	<-held.held

	if err := held.Delete(ctx, id); err != nil { // as an Instance that did not check would
		t.Fatal(err)
	}
	if _, err := b.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo", ID: id}); err != nil {
		t.Fatal(err)
	}

	// An open of the new Record on a writes its claim, and is held.
	held.armAppend.Store(true)
	opened := make(chan error, 1)
	go func() {
		_, err := a.Run(ctx, host.RunRequest{SessionID: id, Prompt: "two"})
		opened <- err
	}()
	<-held.held

	// The stream goes on and starts, with the epoch it read, before the open cuts.
	held.releaseLoad <- struct{}{}
	got := <-started
	if got.err != nil {
		t.Fatal(got.err)
	}
	defer func() { _ = got.stream.Close() }()

	held.releaseAppend <- struct{}{}
	if err := <-opened; err != nil {
		t.Fatalf("the Run ended with %v", err)
	}
	cut(t, got.stream)
}
