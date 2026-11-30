package harness

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/apps/desktop/harness/provider"
	"github.com/jinhuang712/gotato/gotato"
)

// pong is a whole Anthropic Messages stream that says "pong".
const pong = `event: message_start
data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","content":[],"model":"claude-haiku-5-5","stop_reason":null,"usage":{"input_tokens":3,"output_tokens":0}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"pong"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}

event: message_stop
data: {"type":"message_stop"}

`

// liveProvider is a provider Config that a test changes while the Harness
// runs, as the person does when they write the key file.
type liveProvider struct {
	mu  sync.Mutex
	cfg provider.Config
}

// read is the Config as it stands.
func (p *liveProvider) read() provider.Config {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cfg
}

// set replaces the Config.
func (p *liveProvider) set(cfg provider.Config) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cfg = cfg
}

// keys records the key of every request a fake provider gets.
type keys struct {
	mu   sync.Mutex
	seen []string
}

// serve answers every request with pong and records its key.
func (k *keys) serve(w http.ResponseWriter, r *http.Request) {
	k.mu.Lock()
	k.seen = append(k.seen, r.Header.Get("x-api-key"))
	k.mu.Unlock()
	w.Header().Set("Content-Type", "text/event-stream")
	_, _ = io.WriteString(w, pong)
}

// all is the keys seen so far.
func (k *keys) all() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return append([]string(nil), k.seen...)
}

// A key written while the Daemon runs serves the next Prompt of a
// conversation that was refused before: the Harness reads the provider's
// Config again on each Prompt, and tells its Clients the catalog changed.
func TestAKeyWrittenLaterServesTheNextPrompt(t *testing.T) {
	seen := &keys{}
	server := httptest.NewServer(http.HandlerFunc(seen.serve))
	defer server.Close()
	live := &liveProvider{}
	r := newRig(t, nil, func(cfg *Config) { cfg.NewModel, cfg.Provider = nil, live.read })
	s := r.create(t.TempDir())
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "hi"}); status != http.StatusBadRequest || code != contract.CodeNoKey {
		t.Fatalf("prompt with no key = %d %s, want 400 %s", status, code, contract.CodeNoKey)
	}
	kinds := r.notices()

	live.set(provider.Config{Endpoint: server.URL, APIKey: "late-key"})
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "hi"}); status != http.StatusAccepted {
		t.Fatalf("prompt once the key is written = %d %s, want 202", status, code)
	}
	expect(t, kinds, contract.NoticeCatalog, "once the key is seen")
	eventually(t, "the Run to complete", func() bool { return r.runsEnded(s.ID, gotato.RunStatusCompleted) == 1 })
	if got := seen.all(); len(got) != 1 || got[0] != "late-key" {
		t.Errorf("the provider saw the keys %q, want one request with late-key", got)
	}
	var catalog contract.Catalog
	if status := r.do(http.MethodGet, contract.RouteCatalog, nil, &catalog); status != http.StatusOK || !catalog.KeySet || catalog.Endpoint != server.URL {
		t.Errorf("catalog = %d %+v, want the key set and the endpoint %s", status, catalog, server.URL)
	}
}

// A key that changes while the Daemon runs is the one the next Run sends.
func TestAChangedKeyIsUsedByTheNextRun(t *testing.T) {
	seen := &keys{}
	server := httptest.NewServer(http.HandlerFunc(seen.serve))
	defer server.Close()
	live := &liveProvider{cfg: provider.Config{Endpoint: server.URL, APIKey: "first"}}
	r := newRig(t, nil, func(cfg *Config) { cfg.NewModel, cfg.Provider = nil, live.read })
	s := r.create(t.TempDir())
	for run, key := range []string{"first", "second"} {
		live.set(provider.Config{Endpoint: server.URL, APIKey: key})
		if status, code := r.prompt(s.ID, contract.Prompt{Text: "hi"}); status != http.StatusAccepted {
			t.Fatalf("prompt with the key %s = %d %s, want 202", key, status, code)
		}
		eventually(t, "the Run to complete", func() bool { return r.runsEnded(s.ID, gotato.RunStatusCompleted) == run+1 })
	}
	if got := seen.all(); len(got) != 2 || got[0] != "first" || got[1] != "second" {
		t.Errorf("the provider saw the keys %q, want first then second", got)
	}
}

// notices opens the Harness's events stream and returns the kinds it sends.
// The stream ends with the test.
func (r *rig) notices() <-chan string {
	r.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r.t.Cleanup(cancel)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, r.server.URL+contract.RouteEvents, nil)
	if err != nil {
		r.t.Fatal(err)
	}
	response, err := r.server.Client().Do(request)
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { _ = response.Body.Close() })
	kinds := make(chan string, 64)
	go readNotices(response, kinds)
	return kinds
}
