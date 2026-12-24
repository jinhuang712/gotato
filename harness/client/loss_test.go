package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// Each loss is one of three, and says what is worth trying next.
func TestALossIsOneOfThree(t *testing.T) {
	socket := filepath.Join(shortDir(t), "none.sock")
	_, noDaemon := newSocketDialer(socket, nil).dial(t.Context(), "", "")
	_, refused := (&socketDialer{}).connect(t.Context(), socket)
	for name, c := range map[string]struct {
		err  error
		want Loss
	}{
		"nothing":                  {nil, LossNone},
		"a stream that ended":      {io.EOF, LossConnection},
		"a stream that moved":      {errMoved, LossConnection},
		"a store that failed":      {&Error{Code: "store_failure"}, LossConnection},
		"a Daemon that said so":    {errEnding, LossDaemon},
		"a refusal of a Daemon":    {fmt.Errorf("ask: %w", &Error{Code: "draining"}), LossDaemon},
		"a socket nobody holds":    {refused, LossDaemon},
		"no Daemon to be had":      {noDaemon, LossDaemon},
		"a Session that was there": {&Error{Code: "not_found"}, LossSession},
	} {
		if got := LossOf(c.err); got != c.want {
			t.Errorf("%s: LossOf(%v) = %d, want %d", name, c.err, got, c.want)
		}
	}
	if !errors.Is(noDaemon, ErrStart) || !NotRun(noDaemon) {
		t.Errorf("a dial with no Daemon failed with %v, want ErrStart, and that nothing ran", noDaemon)
	}
}

// A Watch of a Daemon that is gone, with nobody to look for another, ends: no
// other Daemon takes its socket.
func TestWatchGivesUpWithNoDaemon(t *testing.T) {
	socket := filepath.Join(shortDir(t), "d.sock")
	srv := &script{t: t, answers: []func(http.ResponseWriter, *http.Request){streamOK("e1", sse(t, stored(1)))}}
	stop := serveUntil(t, socket, srv)
	log := &watchLog{}
	w := log.watcher()
	state := w.State
	w.State = func(s ConnState, err error) {
		if s == ConnStateReconnecting {
			stop()
		}
		state(s, err)
	}
	if err := New(Config{Socket: socket}).Watch(t.Context(), "s", w); !errors.Is(err, ErrStart) {
		t.Fatalf("Watch = %v, want ErrStart", err)
	}
	if got, want := log.all(), []string{"connected", "run_started#1", "reconnecting", "lost"}; !reflect.DeepEqual(got, want) {
		t.Errorf("the Watch reports %q, want %q", got, want)
	}
}

// A Daemon that says it ends is left for another: by a refusal, or as the last
// word of a stream. The next connection goes there, though the socket of the
// first still answers.
func TestADaemonThatEndsIsLeft(t *testing.T) {
	for name, last := range map[string]func(c *Client) error{
		"a refusal": func(c *Client) error {
			return c.Prompt(t.Context(), "s", contract.Prompt{Text: "hello"})
		},
		"the end of a stream": func(c *Client) error {
			stream, err := c.Stream(t.Context(), "s", Position{})
			if err != nil {
				return err
			}
			_, err = stream.Next(t.Context())
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := shortDir(t)
			first, second := filepath.Join(dir, "a.sock"), filepath.Join(dir, "b.sock")
			serveSocket(t, first, endingDaemon())
			var redials atomic.Int32
			c := newSocketClient(newSocketDialer(first, func(context.Context) (string, error) {
				redials.Add(1)
				healthyAt(t, second)
				return second, nil
			}))
			if err := last(c); LossOf(err) != LossDaemon {
				t.Fatalf("the Daemon that ends said %v", err)
			}
			for range 2 {
				if !c.Healthy(t.Context()) {
					t.Fatal("the Client stays with the Daemon that ends")
				}
			}
			if n := redials.Load(); n != 1 {
				t.Errorf("the Client looked %d times for another Daemon, want 1", n)
			}
		})
	}
}

// endingDaemon is a Daemon that drains: it refuses a message, ends a stream
// with its advice, and holds no connection.
func endingDaemon() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+contract.RoutePrompt, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Connection", "close")
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(Error{Code: contract.RuntimeCodeDraining, Message: "draining", NotRun: true})
	})
	mux.HandleFunc("GET "+contract.RuntimeRouteStream, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Connection", "close")
		w.Header().Set("Content-Type", eventStreamType)
		_, _ = io.WriteString(w, head("e1", 0)+"event: reconnect\ndata: {\"retry_after_ms\":5,\"why\":\"draining\"}\n\n")
	})
	return mux
}
