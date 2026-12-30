package http_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// reader is a client that counts the pieces it is handed, and leaves once it was
// handed the frame that begins with last.
type reader struct {
	*httptest.ResponseRecorder

	last   []byte
	pieces int
	leave  context.CancelFunc
}

func (r *reader) Flush() {
	r.pieces++
	if bytes.Contains(r.Body.Bytes(), r.last) {
		r.leave()
	}
}

// A long history goes out in few pieces, each frame of it whole, once and in
// order, and its last Event waits for nothing.
func TestAHistoryGoesOutInFewPieces(t *testing.T) {
	t.Parallel()
	_, runner := newServer(t)
	s, err := runner.CreateSession(t.Context(), host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 40 {
		if _, err := runner.Run(t.Context(), host.RunRequest{SessionID: s.ID, Prompt: strings.Repeat("word ", 300) + strconv.Itoa(i)}); err != nil {
			t.Fatal(err)
		}
	}
	events, err := runner.Events(t.Context(), s.ID)
	if err != nil {
		t.Fatal(err)
	}
	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	client := &reader{ResponseRecorder: httptest.NewRecorder(), last: fmt.Appendf(nil, "id: %d\n", len(events)), leave: leave}
	httpapi.New(runner).ServeHTTP(client, httptest.NewRequest(http.MethodGet, "/v1/sessions/"+s.ID+"/stream", http.NoBody).WithContext(ctx))
	size := client.Body.Len()
	if most := size/(16<<10) + 4; client.pieces > most {
		t.Errorf("%d Events in %d bytes went out in %d pieces, want %d at most", len(events), size, client.pieces, most)
	}
	for i, stored := range readStored(t, newFrames(client.Body), len(events)) {
		if stored.number != uint64(i+1) || stored.kind != string(events[i].Kind()) {
			t.Fatalf("frame %d is Event %d, a %s; want the %s", i+1, stored.number, stored.kind, events[i].Kind())
		}
	}
}

// A stream that ends in the middle of a history sends what it held.
func TestAStreamEndsWithWhatItHeld(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	event := core.RunStarted{Header: core.NewHeader(models.SessionID("s"), models.RunID("r"), 0)}
	if err := httpapi.EndWhileHeld(rec, event); err != nil {
		t.Fatal(err)
	}
	if got := readAll(rec.Body); len(got) != 1 || got[0].event != string(event.Kind()) {
		t.Errorf("frames = %+v, want the one that was held", got)
	}
}
