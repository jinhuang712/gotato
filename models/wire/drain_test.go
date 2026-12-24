package wire

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// The connection of a complete reply serves the next Turn, also when the
// provider ends the body a moment after the last event.
func TestAConnectionServesTheNextTurn(t *testing.T) {
	for _, api := range wireAPIs {
		var dialed atomic.Int32
		server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			writeReply(t, w, textReply[api])
			time.Sleep(5 * time.Millisecond)
		}))
		server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
			if state == http.StateNew {
				dialed.Add(1)
			}
		}
		server.Start()
		client := newClientFor(t, wireOf(api), server.URL, modelOf(models.ModelFacts{}))
		for range 3 {
			stream, err := client.Stream(context.Background(), hello())
			if err != nil {
				t.Fatal(err)
			}
			if events, err := collectEvents(t, stream); err != nil || textOf(events) != "ok" {
				t.Fatalf("%s: text = %q, err = %v", api, textOf(events), err)
			}
			_ = stream.Close()
		}
		server.Close()
		if got := dialed.Load(); got != 1 {
			t.Errorf("%s: three Turns took %d connections, want 1", api, got)
		}
	}
}

// A provider that leaves the stream open after its last event does not hold the
// reply back.
func TestAStreamLeftOpenDoesNotHoldTheReply(t *testing.T) {
	over := make(chan struct{})
	url, _ := playing(t, func(w http.ResponseWriter, _ *http.Request) {
		writeReply(t, w, textReply[APIChatCompletions])
		<-over
	})
	t.Cleanup(func() { close(over) })
	start := time.Now()
	events, err := collectEvents(t, open(t, context.Background(), chatClientAt(t, url), hello()))
	if err != nil || textOf(events) != "ok" {
		t.Fatalf("text = %q, err = %v", textOf(events), err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("the reply took %v", took)
	}
}
