package http_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/internal/workload"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
)

func runOnce(t *testing.T, runner *host.Runner) host.RunResponse {
	t.Helper()
	result, err := runner.Run(context.Background(), host.RunRequest{Prompt: "one"})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// A Session's stream goes on after the number in Last-Event-ID, as a browser's
// EventSource sends it by itself, or in the after parameter, which wins. Each
// stored Event has its number as its id, and the first frame tells the epoch.
func TestSessionStreamResumesAfterLastEventID(t *testing.T) {
	server, runner := newServer(t)
	first := runOnce(t, runner)
	id := first.SessionID
	rec, err := runner.Record(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	head := int(rec.Seq)

	resp, f, _ := openSession(t, server, id, "", map[string]string{"Last-Event-ID": "3"})
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("status %d, type %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	start := startOf(t, f)
	if start.SessionID != id || start.RecordEpoch == "" || start.RecordEpoch != first.RecordEpoch || start.After != 3 || start.Head != uint64(head) {
		t.Fatalf("stream frame = %+v; want session %s, epoch %q, after 3, head %d", start, id, first.RecordEpoch, head)
	}
	if resp.Header.Get("Record-Epoch") != start.RecordEpoch {
		t.Fatalf("Record-Epoch header %q, frame %q", resp.Header.Get("Record-Epoch"), start.RecordEpoch)
	}
	stored := readStored(t, f, head-3)
	for i, event := range stored {
		if event.number != uint64(4+i) {
			t.Fatalf("stored Events = %v at %d, want consecutive from 4", event.number, i)
		}
	}

	// A browser reconnects to the URL it opened, and its Last-Event-ID is the
	// later of the two.
	_, f2, _ := openSession(t, server, id, "?after=1", map[string]string{"Last-Event-ID": strconv.Itoa(head - 1)})
	startOf(t, f2)
	stored = readStored(t, f2, 1)
	if stored[0].number != uint64(head) {
		t.Fatalf("after Event %d the stream resumed at %d", head-1, stored[0].number)
	}

	// The same stream carries the Events of a later Run, live, from head+1.
	go func() { _, _ = runner.Run(context.Background(), host.RunRequest{SessionID: id, Prompt: "two"}) }()
	live := readStored(t, f, 3)
	if live[0].number != uint64(head)+1 {
		t.Fatalf("the live part starts at %d, want %d", live[0].number, head+1)
	}
}

// A position that cannot be resumed is refused before the stream starts, with
// the Record's current epoch, so the client starts over.
func TestSessionStreamRefusesWhatItCannotResume(t *testing.T) {
	server, runner := newServer(t)
	first := runOnce(t, runner)
	id := first.SessionID
	rec, _ := runner.Record(context.Background(), id)

	cases := []struct {
		name, id, query string
		headers         map[string]string
		status          int
		code            string
	}{
		{"another epoch", id, "?after=2&record_epoch=other", nil, http.StatusConflict, "cannot_resume"},
		{"another epoch in a header", id, "?after=2", map[string]string{"Record-Epoch": "other"}, http.StatusConflict, "cannot_resume"},
		{"past the head", id, "?after=" + strconv.FormatUint(rec.Seq+1, 10), nil, http.StatusConflict, "cannot_resume"},
		{"unknown Session", "missing", "", nil, http.StatusNotFound, "not_found"},
		{"not a number", id, "?after=x", nil, http.StatusBadRequest, "invalid_argument"},
		{"not a number in the header", id, "", map[string]string{"Last-Event-ID": "-1"}, http.StatusBadRequest, "invalid_argument"},
		{"header for another Session", id, "", map[string]string{"session-id": "other"}, http.StatusBadRequest, "invalid_argument"},
	}
	for _, c := range cases {
		resp, body := askSession(t, server, c.id, c.query, c.headers)
		var parsed struct {
			Code        string `json:"code"`
			RecordEpoch string `json:"record_epoch"`
		}
		_ = json.Unmarshal(body, &parsed)
		if resp.StatusCode != c.status || parsed.Code != c.code {
			t.Fatalf("%s: %d %s; want %d %q", c.name, resp.StatusCode, body, c.status, c.code)
		}
		if c.code == "cannot_resume" && parsed.RecordEpoch != first.RecordEpoch {
			t.Fatalf("%s: the refusal names epoch %q, want the Record's %q", c.name, parsed.RecordEpoch, first.RecordEpoch)
		}
	}

	// The Record created again under the same ID has another epoch: the old
	// one is refused, and no epoch starts from the first Event.
	if err := runner.DeleteSession(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.CreateSession(context.Background(), host.CreateSessionRequest{Agent: "echo", ID: id}); err != nil {
		t.Fatal(err)
	}
	resp, _ := askSession(t, server, id, "?after=1&record_epoch="+first.RecordEpoch, nil)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("a Record created again: %d, want 409", resp.StatusCode)
	}
	resp, f, _ := openSession(t, server, id, "", nil)
	start := startOf(t, f)
	if resp.StatusCode != http.StatusOK || start.RecordEpoch == first.RecordEpoch {
		t.Fatalf("the new Record: %d, epoch %q (the old one %q)", resp.StatusCode, start.RecordEpoch, first.RecordEpoch)
	}
}

// askSession asks for a Session's stream and reads the whole answer, for a
// request that is refused before a stream starts.
func askSession(t *testing.T, server *httptest.Server, id, query string, headers map[string]string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, server.URL+"/v1/sessions/"+id+"/stream"+query, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	return resp, body
}

// A Run's stream carries each stored Event's number as the SSE id too, and the
// result carries the Record's epoch, so a client that loses the stream
// reconnects through the Session's stream after the last number it saw.
func TestRunStreamCarriesNumbersAndTheEpoch(t *testing.T) {
	server, _ := newServer(t)
	id := newSession(t, server, "echo")
	resp, err := http.Post(server.URL+"/v1/sessions/"+id+"/runs/stream", "application/json", strings.NewReader(`{"prompt":"hi"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	f := newFrames(resp.Body)
	var last uint64
	var result host.RunResponse
	var sessionID string
	for {
		fr, err := f.next()
		if err != nil {
			break
		}
		if fr.event == "result" {
			if err := json.Unmarshal([]byte(fr.data), &result); err != nil {
				t.Fatal(err)
			}
			continue
		}
		var data struct {
			Number      uint64 `json:"number"`
			SessionID   string `json:"session_id"`
			RecordEpoch string `json:"record_epoch"`
		}
		_ = json.Unmarshal([]byte(fr.data), &data)
		sessionID = data.SessionID
		if classOfFrame(fr) == core.EventClassStored {
			if last == 0 {
				// The stream of a Run on an existing Session starts at the
				// Run's own first Event.
				last = data.Number - 1
			}
			if fr.id != strconv.FormatUint(data.Number, 10) || data.Number != last+1 {
				t.Fatalf("%s: id %q, number %d after %d", fr.event, fr.id, data.Number, last)
			}
			last = data.Number
		} else if fr.id != "" {
			t.Fatalf("%s carries id %q", fr.event, fr.id)
		}
	}
	if result.RecordEpoch == "" || sessionID != id || result.SessionID != id || last == 0 {
		t.Fatalf("result = %+v, session %q, last number %d", result, sessionID, last)
	}
	// Reconnect through the Session's stream after the last number seen: all
	// that is left is what the Run wrote after it.
	_, sf, _ := openSession(t, server, sessionID, "?after="+strconv.FormatUint(last, 10)+"&record_epoch="+result.RecordEpoch, nil)
	start := startOf(t, sf)
	if start.RecordEpoch != result.RecordEpoch {
		t.Fatalf("epoch %q, the result's %q", start.RecordEpoch, result.RecordEpoch)
	}
}

// A drain ends a Session's stream once the Runs are saved, after the stored
// Events, with the advice to reconnect, jittered, and the reason.
func TestDrainEndsASessionStreamWithAReconnectFrame(t *testing.T) {
	server, runner := newServer(t)
	first := runOnce(t, runner)
	_, f, _ := openSession(t, server, first.SessionID, "", nil)
	start := startOf(t, f)
	readStored(t, f, int(start.Head))
	if err := runner.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	fr, err := f.next()
	if err != nil || fr.event != "reconnect" || fr.retry == "" {
		t.Fatalf("after the drain: %+v, %v; want a reconnect frame", fr, err)
	}
	var hint host.Reconnect
	if err := json.Unmarshal([]byte(fr.data), &hint); err != nil || hint.Why != "draining" || strconv.FormatInt(hint.RetryAfterMS, 10) != fr.retry {
		t.Fatalf("reconnect = %+v (%v), retry %q", hint, err, fr.retry)
	}
	if _, err := f.next(); err != io.EOF {
		t.Fatalf("the stream went on after the reconnect frame: %v", err)
	}
}

// An idle stream sends a comment now and then, so a proxy keeps it open.
func TestSessionStreamSendsKeepaliveComments(t *testing.T) {
	runner, err := host.New(workload.WithAgents(host.Config{Store: testkit.MemStore()}, []profile.AgentProfile{{Name: "echo", Model: testkit.EchoModel{}}}...))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(httpapi.New(runner, httpapi.WithKeepAlive(30*time.Millisecond)))
	t.Cleanup(server.Close)
	first := runOnce(t, runner)
	_, f, _ := openSession(t, server, first.SessionID, "", nil)
	start := startOf(t, f)
	readStored(t, f, int(start.Head))
	fr, err := f.next()
	if err != nil || !fr.comment {
		t.Fatalf("an idle stream sent %+v, %v; want a comment", fr, err)
	}
}

// The stream of a Run sends the comment too while its model says nothing: a
// proxy that cut it would cancel the Run.
func TestRunStreamSendsKeepaliveComments(t *testing.T) {
	slow := &drainGate{gate: make(chan struct{}), started: make(chan struct{}, 1)}
	runner, err := host.New(workload.WithAgents(host.Config{Store: testkit.MemStore()}, []profile.AgentProfile{{Name: "echo", Model: slow}}...))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(httpapi.New(runner, httpapi.WithKeepAlive(30*time.Millisecond)))
	t.Cleanup(server.Close)
	created, err := runner.CreateSession(context.Background(), host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.Post(server.URL+"/v1/sessions/"+created.ID+"/runs/stream", "application/json", strings.NewReader(`{"prompt":"hi"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	f := newFrames(response.Body)
	comments := 0
	for {
		fr, err := f.next()
		if err != nil {
			t.Fatalf("the stream ended after %d comments: %v", comments, err)
		}
		if fr.event == "result" {
			break
		}
		if !fr.comment {
			continue
		}
		comments++
		if comments == 2 {
			close(slow.gate)
		}
	}
}

// timeoutLogStore fails the log read with an error that wraps DeadlineExceeded once armed.
type timeoutLogStore struct {
	testkit.StoreParts

	armed atomic.Bool
}

func (s *timeoutLogStore) Log(ctx context.Context, id string, after uint64, limit int) ([]record.Entry, error) {
	if s.armed.Load() {
		return nil, fmt.Errorf("store: log: %w", context.DeadlineExceeded)
	}
	return s.StoreParts.Log(ctx, id, after, limit)
}

// A Store error that wraps DeadlineExceeded is a failure, not the keep-alive timer.
func TestSessionStreamReportsAStoreTimeoutAsAnError(t *testing.T) {
	store := &timeoutLogStore{StoreParts: testkit.PartsOf(testkit.MemStore())}
	runner, err := host.New(workload.WithAgents(host.Config{Store: testkit.AsStore(store), StreamPoll: 5 * time.Millisecond}, []profile.AgentProfile{{Name: "echo", Model: testkit.EchoModel{}}}...))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(httpapi.New(runner, httpapi.WithKeepAlive(time.Minute)))
	t.Cleanup(server.Close)
	first := runOnce(t, runner)
	_, f, _ := openSession(t, server, first.SessionID, "", nil)
	start := startOf(t, f)
	readStored(t, f, int(start.Head))
	store.armed.Store(true)
	fr, err := f.next()
	if err != nil || fr.event != "error" {
		t.Fatalf("after a store timeout the stream sent %+v, %v; want an error frame", fr, err)
	}
}
