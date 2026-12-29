package cli

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

func TestSendNeverAbortsForeignRunWhenAdmissionCancels(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		setupRun func(p *printer)
	}{
		{
			name: "foreign-human-run",
			setupRun: func(p *printer) {
				p.apply(core.RunStarted{RunID: "foreign-run", RequestID: "desktop-req", Number: 1})
			},
		},
		{
			name: "unrelated-agent-run-after-notify-helper",
			setupRun: func(p *printer) {
				p.mu.Lock()
				p.helpers.started = true
				p.mu.Unlock()
				p.apply(core.RunStarted{RunID: "agent-run", RequestID: contract.AgentRequestID("unrelated"), Number: 2})
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			stop := make(chan struct{})
			var aborted atomic.Bool
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/daemon/v1/sessions/s1/prompt":
					select {
					case <-r.Context().Done():
					case <-stop:
					}
				case strings.HasSuffix(r.URL.Path, "/abort"):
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
			reqID := p.expect()
			tc.setupRun(p)
			f := &follower{client: c, session: "s1", printer: p, watched: make(chan error, 1)}

			ctx, cancel := context.WithTimeout(t.Context(), 120*time.Millisecond)
			defer cancel()
			start := time.Now()
			err := f.send(ctx, contract.Prompt{RequestID: reqID, Text: "hi"})
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("send err = %v, want context.DeadlineExceeded", err)
			}
			if elapsed := time.Since(start); elapsed > 2*time.Second {
				t.Fatalf("stalled admission took %v to cancel", elapsed)
			}
			if aborted.Load() {
				t.Error("aborted an unrelated Run when our submission never started")
			}
		})
	}
}

func TestSendAbortsOwnRunWhenRunStartedObservedBeforeAdmissionEnds(t *testing.T) {
	t.Parallel()
	stop := make(chan struct{})
	var abortedRun atomic.Value
	var srv *httptest.Server
	var p *printer
	var reqID string
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/daemon/v1/sessions/s1/prompt":
			// Server started our Run before the HTTP reply stalled.
			p.apply(core.RunStarted{RunID: "our-run", RequestID: reqID, Number: 1})
			select {
			case <-r.Context().Done():
			case <-stop:
			}
		case "/daemon/v1/sessions/s1/runs/our-run/abort":
			abortedRun.Store("our-run")
			w.WriteHeader(http.StatusAccepted)
		case "/v1/sessions/s1/abort":
			abortedRun.Store("unscoped")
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
	p = newPrinter(conversation{render: (&options{format: formatJSONL}).renderer(io.Discard), prompts: []string{"hi"}})
	reqID = p.expect()
	f := &follower{client: c, session: "s1", printer: p, watched: make(chan error, 1)}

	ctx, cancel := context.WithTimeout(t.Context(), 120*time.Millisecond)
	defer cancel()
	err := f.send(ctx, contract.Prompt{RequestID: reqID, Text: "hi"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("send err = %v, want context.DeadlineExceeded", err)
	}
	if got, _ := abortedRun.Load().(string); got != "our-run" {
		t.Fatalf("abort run_id = %q, want %q", got, "our-run")
	}
}

func TestSendAbortsLateRunStartedAfterAdmissionCancel(t *testing.T) {
	t.Parallel()
	stop := make(chan struct{})
	var abortedRun atomic.Value
	var p *printer
	var reqID string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/daemon/v1/sessions/s1/prompt":
			// Simulate admission completing on the Daemon 60ms after the 80ms client timeout.
			go func() {
				time.Sleep(140 * time.Millisecond)
				p.apply(core.RunStarted{RunID: "late-run", RequestID: reqID, Number: 1})
			}()
			select {
			case <-r.Context().Done():
			case <-stop:
			}
		case "/daemon/v1/sessions/s1/runs/late-run/abort":
			abortedRun.Store("late-run")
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
	p = newPrinter(conversation{render: (&options{format: formatJSONL}).renderer(io.Discard), prompts: []string{"hi"}})
	reqID = p.expect()
	f := &follower{client: c, session: "s1", printer: p, watched: make(chan error, 1)}

	ctx, cancel := context.WithTimeout(t.Context(), 80*time.Millisecond)
	defer cancel()
	err := f.send(ctx, contract.Prompt{RequestID: reqID, Text: "hi"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("send err = %v, want context.DeadlineExceeded", err)
	}
	if got, _ := abortedRun.Load().(string); got != "late-run" {
		t.Fatalf("late abort run_id = %q, want %q", got, "late-run")
	}
}
