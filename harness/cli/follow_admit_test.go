package cli

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

func TestSendHonorsTimeoutDuringStalledAdmission(t *testing.T) {
	t.Parallel()
	stop := make(chan struct{})
	var aborted atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/daemon/v1/sessions/s1/prompt":
			select {
			case <-r.Context().Done():
			case <-stop:
			}
		case "/v1/sessions/s1/abort":
			aborted.Store(true)
			w.WriteHeader(http.StatusAccepted)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer func() {
		close(stop)
		srv.CloseClientConnections()
		srv.Close()
	}()

	c := client.New(client.Config{BaseURL: srv.URL})
	p := newPrinter(conversation{render: (&options{format: formatJSONL}).renderer(io.Discard), prompts: []string{"hi"}})
	f := &follower{client: c, session: "s1", printer: p, watched: make(chan error, 1)}

	ctx, cancel := context.WithTimeout(t.Context(), 120*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := f.send(ctx, contract.Prompt{Text: "hi"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("send err = %v, want context.DeadlineExceeded", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("stalled admission took %v to cancel", elapsed)
	}
	if !aborted.Load() {
		t.Error("expected best-effort abort after admission timeout")
	}
}
