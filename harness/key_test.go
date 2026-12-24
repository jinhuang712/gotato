package harness

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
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

// writeFile writes a file of the configuration directory dir.
func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// keyRig is a Harness that builds its models on their providers, with a
// configuration directory whose models file sends Anthropic's requests to a
// fake provider, and no key yet.
func keyRig(t *testing.T, seen *keys) (*rig, string) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(seen.serve))
	t.Cleanup(server.Close)
	dir := t.TempDir()
	writeFile(t, dir, contract.ModelsFile, `{"providers": {"anthropic": {"endpoint": "`+server.URL+`/v1/messages"}}}`)
	r := newRig(t, nil, func(cfg *testConfig) { cfg.NewModel, cfg.Getenv, cfg.GlobalDir = nil, testEnv{}.get, dir })
	return r, dir
}

// A key written to the key file while the Daemon runs serves the next
// Prompt of a conversation that was refused before: the Harness reads the
// files again on each Prompt, and tells its Clients the catalog changed.
func TestAKeyWrittenLaterServesTheNextPrompt(t *testing.T) {
	t.Parallel()
	seen := &keys{}
	r, dir := keyRig(t, seen)
	s := r.create(t.TempDir())
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "hi"}); status != http.StatusBadRequest || code != contract.CodeNoKey {
		t.Fatalf("prompt with no key = %d %s, want 400 %s", status, code, contract.CodeNoKey)
	}
	kinds := r.notices()

	writeFile(t, dir, contract.KeyFile, "ANTHROPIC_API_KEY=late-key\n")
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "hi"}); status != http.StatusAccepted {
		t.Fatalf("prompt once the key is written = %d %s, want 202", status, code)
	}
	expect(t, kinds, contract.NoticeCatalog, "once the key is seen")
	testkit.Eventually(t, "the Run to complete", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
	if got := seen.all(); len(got) != 1 || got[0] != "late-key" {
		t.Errorf("the provider saw the keys %q, want one request with late-key", got)
	}
	var catalog contract.Catalog
	if status := r.do(http.MethodGet, contract.RouteCatalog, nil, &catalog); status != http.StatusOK || !catalog.KeySet {
		t.Errorf("catalog = %d %+v, want the key set", status, catalog)
	}
}

// A key that changes while the Daemon runs is the one the next Run sends.
func TestAChangedKeyIsUsedByTheNextRun(t *testing.T) {
	t.Parallel()
	seen := &keys{}
	r, dir := keyRig(t, seen)
	s := r.create(t.TempDir())
	for run, key := range []string{"first", "second"} {
		writeFile(t, dir, contract.KeyFile, "ANTHROPIC_API_KEY="+key+"\n")
		if status, code := r.prompt(s.ID, contract.Prompt{Text: "hi"}); status != http.StatusAccepted {
			t.Fatalf("prompt with the key %s = %d %s, want 202", key, status, code)
		}
		testkit.Eventually(t, "the Run to complete", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == run+1 })
	}
	if got := seen.all(); len(got) != 2 || got[0] != "first" || got[1] != "second" {
		t.Errorf("the provider saw the keys %q, want first then second", got)
	}
}

// A file changed by hand tells the Clients at the next Prompt, whatever other
// provider is connected; what they were told already is not told again.
func TestAKeyRemovedByHandIsTold(t *testing.T) {
	t.Parallel()
	r, dir := keyRig(t, &keys{})
	writeFile(t, dir, contract.KeyFile, "ANTHROPIC_API_KEY=k\nDEEPSEEK_API_KEY=k\n")
	r.catalogOf()
	s := r.create(t.TempDir())
	kinds := r.notices()
	writeFile(t, dir, contract.KeyFile, "ANTHROPIC_API_KEY=k\n")
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "hi", Model: "anthropic/claude-haiku-5-5"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s, want 202", status, code)
	}
	expect(t, kinds, contract.NoticeCatalog, "once a key is gone")
	if r.h.told.takes(r.h.setup().Catalog) {
		t.Error("the Clients were not told of the catalog as it is")
	}
}

// A Prompt while the models file was never read well is refused with the file's
// problem, though a key is there; the Daemon starts all the same.
func TestAPromptOnABrokenModelsFileIsRefused(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, contract.KeyFile, "ANTHROPIC_API_KEY=k\n")
	writeFile(t, dir, contract.ModelsFile, `{"default": `)
	r := newRig(t, nil, func(cfg *testConfig) { cfg.NewModel, cfg.Getenv, cfg.GlobalDir = nil, testEnv{}.get, dir })
	s := r.create(t.TempDir())
	status, answer := r.raw(http.MethodPost, path(contract.RoutePrompt, s.ID), contract.Prompt{Text: "hi"})
	if status != http.StatusBadRequest || !strings.Contains(string(answer), contract.ModelsFile) || !strings.Contains(string(answer), `"not_run":true`) {
		t.Errorf("prompt = %d %s, want a refusal that names the file", status, answer)
	}
}

// notices opens the Harness's events stream and returns the kinds it sends.
// The stream ends with the test.
func (r *rig) notices() <-chan string {
	r.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r.t.Cleanup(cancel)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, r.server.URL+contract.RouteEvents, http.NoBody)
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
