package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
)

// bigFrameBytes is the size of a frame larger than any small line buffer.
const bigFrameBytes = 300 << 10

// stored is a stored Event with number n.
func stored(n uint64) core.Event {
	return core.RunStarted{SessionID: "s", Number: n}
}

// delta is a delta that follows the stored Event n.
func delta(n uint64, text string) core.Event {
	return core.TextDelta{SessionID: "s", Number: n, Text: text}
}

// sse writes events as the runtime's session stream does.
func sse(t *testing.T, events ...core.Event) string {
	t.Helper()
	var b strings.Builder
	for _, event := range events {
		data, err := core.MarshalEvent(event)
		if err != nil {
			t.Fatal(err)
		}
		if event.Class() == core.EventClassStored {
			fmt.Fprintf(&b, "id: %d\n", event.Head().Number)
		}
		fmt.Fprintf(&b, "event: %s\ndata: %s\n\n", event.Kind(), data)
	}
	return b.String()
}

// head is the first frame of a session stream whose Record held held Events.
func head(epoch string, held int) string {
	return fmt.Sprintf("retry: 1000\nevent: stream\ndata: {\"session_id\":\"s\",\"record_epoch\":%q,\"after\":0,\"head\":%d}\n\n", epoch, held)
}

// script serves one scripted answer per connection to the stream route and
// records each connection's query.
type script struct {
	t       *testing.T
	mu      sync.Mutex
	queries []string
	answers []func(w http.ResponseWriter, r *http.Request)
}

func (s *script) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/v1/sessions/s/stream" {
		http.NotFound(w, r)
		return
	}
	s.mu.Lock()
	n := len(s.queries)
	s.queries = append(s.queries, r.URL.RawQuery)
	s.mu.Unlock()
	if n >= len(s.answers) {
		<-r.Context().Done()
		return
	}
	s.answers[n](w, r)
}

func (s *script) seen() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.queries...)
}

// streamOK answers a stream with its head and body, then closes it.
func streamOK(epoch, body string) func(w http.ResponseWriter, r *http.Request) {
	return streamHeld(epoch, 0, body)
}

// streamHeld is streamOK of a Record that held held Events as the stream
// opened.
func streamHeld(epoch string, held int, body string) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set(contract.RuntimeHeaderEpoch, "header-"+epoch)
		_, _ = io.WriteString(w, head(epoch, held)+body)
	}
}

// refuse answers a stream with an error status.
func refuse(status int, body string) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func newScript(t *testing.T, answers ...func(w http.ResponseWriter, r *http.Request)) (*script, *Client) {
	t.Helper()
	s := &script{t: t, answers: answers}
	socket := filepath.Join(shortDir(t), "d.sock")
	serveSocket(t, socket, s)
	return s, New(Config{Socket: socket})
}

// drain reads a Stream to its end.
func drain(s *Stream) ([]core.Event, error) {
	var events []core.Event
	for {
		event, err := s.Next(context.Background())
		if err != nil {
			return events, err
		}
		events = append(events, event)
	}
}

func TestStreamDecodesEventsAndDeltas(t *testing.T) {
	big := strings.Repeat("x", bigFrameBytes)
	body := sse(t, stored(1)) + ": keepalive\n\n" + sse(t, delta(1, big), stored(2))
	srv, c := newScript(t, streamOK("e1", body))
	s, err := c.Stream(context.Background(), "s", Position{After: 7, Epoch: "e0"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if s.Epoch() != "e1" {
		t.Fatalf("epoch %q, want the first frame's e1", s.Epoch())
	}
	events, err := drain(s)
	if !errors.Is(err, io.EOF) {
		t.Fatalf("end %v, want io.EOF", err)
	}
	if len(events) != 3 {
		t.Fatalf("%d events, want 3", len(events))
	}
	if d, ok := events[1].(core.TextDelta); !ok || d.Text != big || d.Head().Number != 1 {
		t.Fatalf("second event %T is not the big delta", events[1])
	}
	if events[2].Head().Number != 2 || events[2].Class() != core.EventClassStored {
		t.Fatalf("third event %+v", events[2])
	}
	if q := srv.seen()[0]; q != "after=7&record_epoch=e0" {
		t.Fatalf("query %q", q)
	}
}

// The first frame tells the number of the last stored Event the Record held.
func TestStreamKnowsTheLastEventTheRecordHeld(t *testing.T) {
	_, c := newScript(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "event: stream\ndata: {\"session_id\":\"s\",\"record_epoch\":\"e1\",\"after\":0,\"head\":42}\n\n")
	})
	s, err := c.Stream(context.Background(), "s", Position{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if s.Head() != 42 {
		t.Errorf("Head = %d, want 42", s.Head())
	}
}

func TestStreamEndsOnReconnectAndError(t *testing.T) {
	reconnect := sse(t, stored(1)) + "event: reconnect\nretry: 50\ndata: {\"retry_after_ms\":50,\"why\":\"draining\"}\n\n" + sse(t, stored(2))
	failed := sse(t, stored(1)) + "event: error\ndata: {\"code\":\"store_failure\",\"message\":\"disk\",\"retryable\":true}\n\n"
	_, c := newScript(t, streamOK("e1", reconnect), streamOK("e1", failed))
	s, err := c.Stream(context.Background(), "s", Position{})
	if err != nil {
		t.Fatal(err)
	}
	events, err := drain(s)
	if !errors.Is(err, io.EOF) || len(events) != 1 {
		t.Fatalf("reconnect: %d events, end %v", len(events), err)
	}
	s, err = c.Stream(context.Background(), "s", Position{})
	if err != nil {
		t.Fatal(err)
	}
	events, err = drain(s)
	want := &Error{Code: "store_failure", Message: "disk", Retryable: true}
	var got *Error
	if !errors.As(err, &got) || *got != *want || len(events) != 1 {
		t.Fatalf("error frame: %d events, end %#v", len(events), err)
	}
}

func TestStreamRefusals(t *testing.T) {
	_, c := newScript(t,
		refuse(http.StatusNotFound, `{"code":"not_found","message":"no Session"}`),
		refuse(http.StatusConflict, `{"code":"cannot_resume","message":"replaced","record_epoch":"e2"}`))
	if _, err := c.Stream(context.Background(), "s", Position{}); !IsCode(err, "not_found") {
		t.Fatalf("got %v, want not_found", err)
	}
	_, err := c.Stream(context.Background(), "s", Position{After: 3, Epoch: "e1"})
	var e *Error
	if !errors.As(err, &e) || e.Code != "cannot_resume" || e.Epoch != "e2" || e.Status != http.StatusConflict {
		t.Fatalf("got %#v, want cannot_resume with epoch e2", err)
	}
}

func TestStreamNextStopsWithItsContext(t *testing.T) {
	_, c := newScript(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, head("e1", 0))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	s, err := c.Stream(context.Background(), "s", Position{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.Next(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want context.Canceled", err)
	}
}

// watchLog records what a Watch reports.
type watchLog struct {
	mu     sync.Mutex
	items  []string
	cancel context.CancelFunc
	stopAt int
	seen   int
}

func (l *watchLog) add(item string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.items = append(l.items, item)
}

func (l *watchLog) watcher() Watcher {
	return Watcher{
		Apply: func(e core.Event) {
			l.add(fmt.Sprintf("%s#%d", e.Kind(), e.Head().Number))
			l.mu.Lock()
			l.seen++
			if l.seen == l.stopAt {
				l.cancel()
			}
			l.mu.Unlock()
		},
		Reset: func() { l.add("reset") },
		State: func(s ConnState, _ error) { l.add(string(s)) },
	}
}

func (l *watchLog) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.items...)
}

func TestWatchResumesAfterADroppedConnection(t *testing.T) {
	first := sse(t, stored(1), delta(1, "a"), stored(2))
	// The second connection repeats Event 2, which the Watch has applied.
	second := sse(t, stored(2), stored(3))
	srv, c := newScript(t, streamOK("e1", first), streamOK("e1", second))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	log := &watchLog{cancel: cancel, stopAt: 4}
	if err := c.Watch(ctx, "s", log.watcher()); !errors.Is(err, context.Canceled) {
		t.Fatalf("Watch ended with %v", err)
	}
	want := []string{"connected", "run_started#1", "text_delta#1", "run_started#2", "reconnecting", "connected", "run_started#3"}
	if got := log.all(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
	if q := srv.seen(); q[0] != "" || q[1] != "after=2&record_epoch=e1" {
		t.Fatalf("queries %q", q)
	}
}

// A Watch says once for each connection that it caught up: after the last
// Event the Record held as the stream opened, also when the connection dropped
// before it, and at once when there is nothing to read.
func TestWatchSaysWhenItCaughtUp(t *testing.T) {
	held := func(n int, events ...core.Event) func(http.ResponseWriter, *http.Request) {
		return streamHeld("e1", n, sse(t, events...))
	}
	_, c := newScript(t, held(3, stored(1)), held(3, stored(2), stored(3), stored(4)), held(4, stored(5)))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	log := &watchLog{cancel: cancel, stopAt: 5}
	w := log.watcher()
	w.State = nil
	w.CaughtUp = func() { log.add("caught up") }
	if err := c.Watch(ctx, "s", w); !errors.Is(err, context.Canceled) {
		t.Fatalf("Watch ended with %v", err)
	}
	want := []string{"run_started#1", "run_started#2", "run_started#3", "caught up", "run_started#4", "caught up", "run_started#5"}
	if got := log.all(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
}

// A stored Event of a kind that this Client does not know moves the position
// as any other: the Watch catches up with it, and goes on after it.
func TestWatchCountsAnEventOfAnUnknownKind(t *testing.T) {
	unknown := "id: 2\nevent: later_kind\ndata: {\"kind\":\"later_kind\",\"session_id\":\"s\",\"number\":2}\n\n"
	srv, c := newScript(t, streamHeld("e1", 2, sse(t, stored(1))+unknown), streamHeld("e1", 2, sse(t, stored(3))))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	log := &watchLog{cancel: cancel, stopAt: 3}
	w := log.watcher()
	w.State = nil
	w.CaughtUp = func() { log.add("caught up") }
	if err := c.Watch(ctx, "s", w); !errors.Is(err, context.Canceled) {
		t.Fatalf("Watch ended with %v", err)
	}
	want := []string{"run_started#1", "later_kind#2", "caught up", "caught up", "run_started#3"}
	if got := log.all(); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
	if q := srv.seen(); q[1] != "after=2&record_epoch=e1" {
		t.Errorf("the second connection asks %q, want to go on after 2", q[1])
	}
}

// A stream that opens and fails at once keeps the wait as long as it grew, and
// one that brought something new, or that held for longer than the wait, sets
// it back.
func TestWatchKeepsItsWaitUntilAStreamHolds(t *testing.T) {
	const grown = 8 * watchBackoffFirst
	failed := "event: error\ndata: {\"code\":\"store_failure\",\"message\":\"disk\"}\n\n"
	_, c := newScript(t, streamOK("e1", failed), streamOK("e1", sse(t, stored(1))+failed), streamOK("e1", failed))
	wt := &watch{client: c, session: "s"}
	for _, tc := range []struct {
		name         string
		before, want time.Duration
	}{
		{"fails at once", grown, grown},
		{"brings an Event", grown, watchBackoffFirst},
		{"holds longer than the wait", 0, watchBackoffFirst},
	} {
		wt.backoff, wt.resets = tc.before, 1
		if err := wt.attempt(t.Context()); !IsCode(err, "store_failure") {
			t.Fatalf("%s: attempt = %v", tc.name, err)
		}
		if wt.backoff != tc.want || (wt.resets == 0) != (tc.want == watchBackoffFirst) {
			t.Errorf("%s: the wait is %v after %d resets, want %v", tc.name, wt.backoff, wt.resets, tc.want)
		}
	}
}

func TestWatchResetsWhenTheRecordWasReplaced(t *testing.T) {
	srv, c := newScript(t,
		streamOK("e1", sse(t, stored(1), stored(2))),
		refuse(http.StatusConflict, `{"code":"cannot_resume","message":"replaced","record_epoch":"e2"}`),
		streamOK("e2", sse(t, stored(1))))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	log := &watchLog{cancel: cancel, stopAt: 3}
	if err := c.Watch(ctx, "s", log.watcher()); !errors.Is(err, context.Canceled) {
		t.Fatalf("Watch ended with %v", err)
	}
	want := []string{"connected", "run_started#1", "run_started#2", "reconnecting", "reset", "connected", "run_started#1"}
	if got := log.all(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
	if q := srv.seen(); q[1] != "after=2&record_epoch=e1" || q[2] != "" {
		t.Fatalf("queries %q", q)
	}
}

func TestWatchGivesUpOnAMissingSession(t *testing.T) {
	_, c := newScript(t, refuse(http.StatusNotFound, `{"code":"not_found","message":"no Session"}`))
	log := &watchLog{}
	err := c.Watch(context.Background(), "s", log.watcher())
	if !IsCode(err, "not_found") {
		t.Fatalf("got %v, want not_found", err)
	}
	if got := log.all(); !reflect.DeepEqual(got, []string{"lost"}) {
		t.Fatalf("states %v", got)
	}
}

// Persistent not_found after an initial connection resets once immediately and
// then backs off instead of tight-looping.
func TestWatchBacksOffOnRepeatedNotFound(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if attempts.Add(1) == 1 {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, head("e1", 0))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"code":"not_found","message":"deleted"}`)
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 350*time.Millisecond)
	defer cancel()
	c := New(Config{BaseURL: srv.URL})
	var resets, reconnects atomic.Int32
	_ = c.Watch(ctx, "s", Watcher{
		Reset: func() { resets.Add(1) },
		State: func(s ConnState, _ error) {
			if s == ConnStateReconnecting {
				reconnects.Add(1)
			}
		},
	})
	if n := attempts.Load(); n > 6 {
		t.Fatalf("attempts during 350ms = %d, want backoff (<= 6)", n)
	}
	if resets.Load() < 2 || reconnects.Load() == 0 {
		t.Fatalf("resets=%d reconnects=%d, want backoff after repeated not_found", resets.Load(), reconnects.Load())
	}
}

func TestFramesCloseConcurrentAndSizeCapAndContentType(t *testing.T) {
	// Concurrent close is race-free.
	ctx, cancel := context.WithCancel(context.Background())
	pr, pw := io.Pipe()
	f := newFrames(&http.Response{Body: pr}, cancel)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { _ = f.close() })
	}
	wg.Wait()
	_ = pw.Close()
	if ctx.Err() == nil {
		t.Fatal("close did not cancel stream context")
	}

	// Oversized line fails with errFrameTooLarge.
	const testFrameLimit = 128
	huge := newFrameReader(strings.NewReader("data: "+strings.Repeat("a", testFrameLimit+10)+"\n\n"), testFrameLimit)
	if _, err := huge.next(); !errors.Is(err, errFrameTooLarge) {
		t.Fatalf("oversized frame err = %v, want errFrameTooLarge", err)
	}

	// Non-SSE Content-Type rejected by openStream.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<html>login</html>")
	}))
	defer srv.Close()
	c := New(Config{BaseURL: srv.URL})
	if _, err := c.Stream(context.Background(), "s", Position{}); err == nil || !strings.Contains(err.Error(), "content-type") {
		t.Fatalf("non-SSE Stream err = %v, want content-type error", err)
	}
}

// Oversized stored SSE frames fail Watch terminally with ConnStateLost instead
// of reconnecting forever from the unchanged cursor.
func TestWatchGivesUpOnOversizedFrame(t *testing.T) {
	log := &watchLog{}
	wt := &watch{w: log.watcher(), backoff: watchBackoffFirst}
	wrapped := fmt.Errorf("stream: %w", errFrameTooLarge)
	err := wt.after(context.Background(), wrapped)
	if !errors.Is(err, errFrameTooLarge) {
		t.Fatalf("after(errFrameTooLarge) = %v, want errFrameTooLarge", err)
	}
	if got := log.all(); !reflect.DeepEqual(got, []string{"lost"}) {
		t.Fatalf("states = %v, want [lost]", got)
	}
}
