package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"

	"github.com/jinhuang712/gotato/models/wiretest"
)

const cliModelBodyLimit = 1 << 20

// heldRun is the scripted model server of a fixture and the one run whose
// model request the server holds until it is released.
type heldRun struct {
	// holds is whether the server holds a request of cliHoldPrompt.
	holds    bool
	wire     *wiretest.Server
	server   *httptest.Server
	attempts atomic.Int64

	started                chan struct{}
	latch                  chan struct{}
	startOnce, releaseOnce sync.Once
	result                 chan cliResult
	done                   chan struct{}
	cancel                 context.CancelFunc
}

func newHeldRun(scenario string) *heldRun {
	return &heldRun{holds: scenario == "steer", started: make(chan struct{}), latch: make(chan struct{})}
}

// serve starts the model server.
func (h *heldRun) serve() {
	h.wire = wiretest.New()
	h.server = httptest.NewServer(http.HandlerFunc(h.serveModel))
}

func (h *heldRun) closeServer() {
	if h.server != nil {
		h.server.Close()
	}
}

// start begins run and returns once its model request is held.
func (h *heldRun) start(ctx context.Context, run func(context.Context) cliResult) error {
	h.result, h.done = make(chan cliResult, 1), make(chan struct{})
	runCtx, cancelRun := context.WithCancel(ctx)
	h.cancel = cancelRun
	go func() {
		defer close(h.done)
		h.result <- run(runCtx)
	}()
	waitCtx, cancel := context.WithTimeout(ctx, cliCommandWait)
	defer cancel()
	select {
	case <-h.started:
		return nil
	case <-h.result:
		return errors.New("the target session stopped before its model request was held")
	case <-waitCtx.Done():
		return errors.New("the target session did not reach its model request")
	}
}

func (h *heldRun) release() {
	h.releaseOnce.Do(func() { close(h.latch) })
}

// stop ends the held run, if one was started, and waits until it has ended.
func (h *heldRun) stop() {
	h.release()
	if h.cancel != nil {
		h.cancel()
		<-h.done
	}
}

// asksModel reports whether r is a request to the fixture's model, with its key.
func asksModel(r *http.Request) bool {
	return r.Method == http.MethodPost && !r.URL.IsAbs() && r.URL.Path == "/v1/messages" && r.Header.Get("x-api-key") == "isolated-eval"
}

// readModelRequest reads the body of a request to the model, and the JSON of the
// messages in it.
func readModelRequest(body io.Reader) (raw, messages []byte, err error) {
	raw, err = io.ReadAll(io.LimitReader(body, cliModelBodyLimit))
	if err != nil {
		return nil, nil, err
	}
	var request struct {
		Messages []any `json:"messages"`
	}
	if err := json.Unmarshal(raw, &request); err != nil {
		return nil, nil, err
	}
	messages, err = json.Marshal(request.Messages)
	return raw, messages, err
}

func (h *heldRun) serveModel(w http.ResponseWriter, r *http.Request) {
	// Count even requests rejected before the wire recorder sees them.
	h.attempts.Add(1)
	// [SECURITY] The loopback fixture is also a deny-only forward proxy.
	if !asksModel(r) {
		http.Error(w, "fixture does not forward network requests", http.StatusForbidden)
		return
	}
	raw, content, err := readModelRequest(r.Body)
	if err != nil {
		http.Error(w, "invalid fixture request", http.StatusBadRequest)
		return
	}
	// [SECURITY] wiretest's tool and quirk directives may change what the model executes. This fixture only generates text.
	if bytes.Contains(content, []byte("[quirk:")) || bytes.Contains(content, []byte("use-tool")) {
		http.Error(w, "fixture accepts text prompts only", http.StatusBadRequest)
		return
	}
	if h.holds && bytes.Contains(content, []byte(cliHoldPrompt)) {
		w = &cliHeldResponse{ResponseWriter: w, beforeBody: func() {
			// [LIVENESS] Flush the provider headers first so the wait for an operator does not hit the model's response-header timeout.
			h.startOnce.Do(func() { close(h.started) })
			select {
			case <-h.latch:
			case <-r.Context().Done():
			}
		}}
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	h.wire.ServeHTTP(w, r)
}

type cliHeldResponse struct {
	http.ResponseWriter

	beforeBody func()
}

func (w *cliHeldResponse) Flush() {
	_ = http.NewResponseController(w.ResponseWriter).Flush()
	if w.beforeBody != nil {
		w.beforeBody()
		w.beforeBody = nil
	}
}
