package core

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
)

func storedEvent(number uint64) Event {
	return TurnStarted{Time: time.Now(), SessionID: "s", Number: number}
}

// next reads one Event, failing the test when none comes.
func next(t *testing.T, sub Subscription) Event {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	event, err := sub.Next(ctx)
	if err != nil {
		t.Fatalf("Next: %v", err)
	}
	return event
}

// journalTranscript is a Transcript that is a Journal: it numbers the Events
// it is given, keeps each write, and records the number of Messages committed
// before it. It fails a write that holds an Event of kind failAt with failErr.
// If hold is not nil, a write that holds a kind in holdKinds waits on it.
type journalTranscript struct {
	recordingTranscript

	mu        sync.Mutex
	writes    [][]Event
	before    []int
	last      uint64
	failAt    EventKind
	failErr   error
	hold      chan struct{}
	holdKinds map[EventKind]bool
	writing   chan struct{}
	// durable makes the Transcript declare a durable Journal, with the Events a
	// store has (empty here).
	durable bool
}

// EventsAfter has nothing to read again: no test subscriber falls behind.
func (j *journalTranscript) EventsAfter(context.Context, uint64, int) ([]Event, error) {
	return nil, nil
}

// Capabilities declares the Journal: the one that writes, not the embedded one.
func (j *journalTranscript) Capabilities() Capabilities {
	if j.durable {
		return Capabilities{Journal: j, Durable: true, Events: j}
	}
	return Capabilities{Journal: j}
}

func (j *journalTranscript) Write(_ context.Context, events []Event) ([]Event, error) {
	committed := j.Len()
	for _, event := range events {
		if j.hold != nil && j.holdKinds[event.Kind()] {
			if j.writing != nil {
				j.writing <- struct{}{}
			}
			<-j.hold
		}
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, event := range events {
		if j.failAt != "" && event.Kind() == j.failAt {
			return nil, j.failErr
		}
	}
	out := make([]Event, len(events))
	for i, event := range events {
		j.last++
		out[i] = withNumber(event, j.last)
	}
	j.writes = append(j.writes, out)
	j.before = append(j.before, committed)
	return out, nil
}

func (j *journalTranscript) kinds() []EventKind {
	j.mu.Lock()
	defer j.mu.Unlock()
	var out []EventKind
	for _, write := range j.writes {
		out = append(out, kindsOf(write)...)
	}
	return out
}

// shape names each write by the kinds it holds, joined by "+".
func (j *journalTranscript) shape() []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	var out []string
	for _, write := range j.writes {
		names := make([]string, len(write))
		for i, event := range write {
			names[i] = string(event.Kind())
		}
		out = append(out, strings.Join(names, "+"))
	}
	return out
}

// recorder reads a Session's stream on its own goroutine.
type recorder struct {
	t   *testing.T
	s   *Session
	sub Subscription
	mu  sync.Mutex
	got []Event
}

func recordAll(t *testing.T, s *Session) *recorder {
	t.Helper()
	sub, err := s.Subscribe(context.Background(), SubscribeBuffer(1<<14))
	if err != nil {
		t.Fatal(err)
	}
	r := &recorder{t: t, s: s, sub: sub}
	go func() {
		for {
			event, err := sub.Next(context.Background())
			if err != nil {
				return
			}
			r.mu.Lock()
			r.got = append(r.got, event)
			r.mu.Unlock()
		}
	}()
	t.Cleanup(func() { _ = sub.Close() })
	return r
}

// events returns the Events once the recorder has read all that the Session
// published.
func (r *recorder) events() []Event {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		r.mu.Lock()
		count := uint64(len(r.got))
		r.mu.Unlock()
		if count >= r.s.published() {
			break
		}
		time.Sleep(time.Millisecond)
	}
	r.mu.Lock()
	got := append([]Event(nil), r.got...)
	r.mu.Unlock()
	requireRunSpans(r.t, got)
	return got
}

// requireRunSpans fails the test when an Event that carries a RunID lies
// outside the span of that Run, between its run_started and its run_ended.
func requireRunSpans(t *testing.T, events []Event) {
	t.Helper()
	open := map[models.RunID]bool{}
	ended := map[models.RunID]bool{}
	for index, event := range events {
		run := event.Head().RunID
		switch {
		case run == "":
		case event.Kind() == EventKindRunStarted:
			open[run] = true
		case event.Kind() == EventKindRunEnded:
			if !open[run] {
				t.Errorf("event %d: run_ended of %s outside its span", index, run)
			}
			open[run], ended[run] = false, true
		case !open[run]:
			t.Errorf("event %d: %s of %s outside its run_started and run_ended", index, event.Kind(), run)
		}
	}
}

func (r *recorder) kinds() []EventKind { return kindsOf(r.events()) }

func kindsOf(events []Event) []EventKind {
	var out []EventKind
	for _, event := range events {
		out = append(out, event.Kind())
	}
	return out
}

// recordingTranscript is an external Transcript that records appends.
type recordingTranscript struct {
	mu       sync.Mutex
	messages []models.Message
	appends  int
}

func (t *recordingTranscript) Len() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.messages)
}

func (t *recordingTranscript) Messages() []models.Message {
	t.mu.Lock()
	defer t.mu.Unlock()
	return cloneMessages(t.messages)
}

// Capabilities declares nothing: a recordingTranscript stores no Events.
func (t *recordingTranscript) Capabilities() Capabilities { return Capabilities{} }

func (t *recordingTranscript) Append(message models.Message) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.messages = append(t.messages, message)
	t.appends++
	return nil
}
