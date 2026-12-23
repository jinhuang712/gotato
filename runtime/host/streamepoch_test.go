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
				store := &watchedStore{StoreParts: testkit.PartsOf(testkit.MemStore())}
				a, b := recreatedRunner(t, "a", testkit.AsStore(store), -1), recreatedRunner(t, "b", testkit.AsStore(store), -1)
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
	store := &watchedStore{StoreParts: testkit.PartsOf(testkit.MemStore())}
	// No looks: one that fell between the delete and the create would end the
	// old stream with not found, by chance.
	a, b := recreatedRunner(t, "a", testkit.AsStore(store), -1), recreatedRunner(t, "b", testkit.AsStore(store), -1)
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

	createAgain(t, b, id)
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
	testkit.StoreParts

	armed   atomic.Bool
	loaded  chan struct{}
	release chan struct{}
}

func (g *loadGate) Load(ctx context.Context, id string) (record.Loaded, error) {
	loaded, err := g.StoreParts.Load(ctx, id)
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

// openedStream is what StreamSession returned.
type openedStream struct {
	stream *host.SessionStream
	err    error
}

// openAside opens a stream on its own goroutine, so the test can change the
// Session while the open is held.
func openAside(runner *host.Runner, id string, from host.StreamFrom) <-chan openedStream {
	opened := make(chan openedStream, 1)
	go func() {
		stream, err := runner.StreamSession(context.Background(), id, from)
		opened <- openedStream{stream, err}
	}()
	return opened
}

// runAside runs request on its own goroutine, so the test can change the
// Session while the Run is held, and reports the error the Run ended with.
func runAside(runner *host.Runner, request host.RunRequest) <-chan error {
	ran := make(chan error, 1)
	go func() {
		_, err := runner.Run(context.Background(), request)
		ran <- err
	}()
	return ran
}

// A stream that read the old Record's epoch, and opens while the Session is
// deleted and created again and a Run on this instance opens the new Record,
// does not follow the new Record: it is refused, or it ends, and it delivers
// none of the Run's Events as if they continued the old Record.
func TestStreamThatReadTheOldRecordDoesNotFollowTheNewOne(t *testing.T) {
	t.Parallel()
	store := testkit.MemStore()
	gate := &loadGate{StoreParts: testkit.PartsOf(store), loaded: make(chan struct{}, 1), release: make(chan struct{})}
	model := &holdOnce{inner: testkit.DemoModel{}, started: make(chan struct{}), gate: make(chan struct{})}
	a, err := host.New(host.Config{
		Store: testkit.AsStore(gate), Instance: "a", StreamPoll: -1,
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
	gate.armed.Store(true)
	opening := openAside(a, id, host.StreamFrom{After: before.Seq})
	select {
	case <-gate.loaded:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream never read the Record")
	}

	// Meanwhile the Session is deleted and created again, and a Run on this
	// instance opens the new Record and is held at its model call.
	createAgain(t, b, id)
	model.armed.Store(true)
	ran := runAside(a, host.RunRequest{SessionID: id, Prompt: "use-tool"})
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
	got := <-opening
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

// A stream that opens on a Record created again ends the streams of the old
// Record on its instance at once, with cannot_resume, and before any later
// write of this instance does.
func TestOpeningAStreamOfARecordCreatedAgainEndsTheOldStreams(t *testing.T) {
	t.Parallel()
	store := &watchedStore{StoreParts: testkit.PartsOf(testkit.MemStore())}
	// No looks: one that fell between the delete and the create would end the
	// old stream with not found, by chance.
	a, b := recreatedRunner(t, "a", testkit.AsStore(store), -1), recreatedRunner(t, "b", testkit.AsStore(store), -1)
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

	createAgain(t, b, id)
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
