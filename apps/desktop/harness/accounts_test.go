package harness

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/gotato"
)

// madeUpKey is a key no provider has; a test searches every answer and the
// log for it.
const madeUpKey = "made-up-key-7f3a9"

// raw sends a request and returns the status and the answer's bytes.
func (r *rig) raw(method, route string, body any) (int, []byte) {
	r.t.Helper()
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			r.t.Fatal(err)
		}
		reader = bytes.NewReader(encoded)
	}
	request, err := http.NewRequest(method, r.server.URL+route, reader)
	if err != nil {
		r.t.Fatal(err)
	}
	response, err := r.server.Client().Do(request)
	if err != nil {
		r.t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	answer, err := io.ReadAll(response.Body)
	if err != nil {
		r.t.Fatal(err)
	}
	return response.StatusCode, answer
}

// providerOf reads the facts of one provider.
func (r *rig) providerOf(id string) contract.ProviderModels {
	r.t.Helper()
	var p contract.ProviderModels
	if status := r.do(http.MethodGet, path(contract.RouteProvider, id), nil, &p); status != http.StatusOK {
		r.t.Fatalf("provider %s = %d", id, status)
	}
	return p
}

// captureLog sends the log to a buffer for the rest of the test.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return &buf
}

// Saving a key through the Daemon connects the provider and keeps the key
// file's other lines and its mode; removing it disconnects the provider.
// No answer and no log line holds the key.
func TestAKeySavedThroughTheDaemon(t *testing.T) {
	logged := captureLog(t)
	r, dir := keyRig(t, &keys{})
	writeFile(t, dir, contract.KeyFile, "# mine\nOTHER_KEY=x\n")
	kinds := r.notices()
	var answers [][]byte
	keep := func(status int, answer []byte) int { answers = append(answers, answer); return status }

	if status := keep(r.raw(http.MethodPost, path(contract.RouteProviderKey, "anthropic"), contract.SetKey{Value: madeUpKey})); status != http.StatusNoContent {
		t.Fatalf("set key = %d", status)
	}
	expect(t, kinds, contract.NoticeCatalog, "once the key is saved")
	if p := r.providerOf("anthropic"); !p.Provider.Connected || len(p.Models) == 0 {
		t.Errorf("after saving the key: %+v", p.Provider)
	}
	content, err := os.ReadFile(filepath.Join(dir, contract.KeyFile))
	if err != nil || string(content) != "# mine\nOTHER_KEY=x\nANTHROPIC_API_KEY="+madeUpKey+"\n" {
		t.Errorf("key file = %q %v", content, err)
	}
	if info, _ := os.Stat(filepath.Join(dir, contract.KeyFile)); info.Mode().Perm() != 0o600 {
		t.Errorf("key file mode = %v", info.Mode().Perm())
	}
	keep(r.raw(http.MethodGet, contract.RouteCatalog, nil))
	keep(r.raw(http.MethodGet, path(contract.RouteProvider, "anthropic"), nil))
	if status := keep(r.raw(http.MethodPost, path(contract.RouteProviderKey, "anthropic"), contract.SetKey{Value: madeUpKey + "\nX=y"})); status != http.StatusBadRequest {
		t.Errorf("a key of two lines = %d, want 400", status)
	}
	if status := keep(r.raw(http.MethodDelete, path(contract.RouteProviderKey, "anthropic"), nil)); status != http.StatusNoContent {
		t.Fatalf("remove key = %d", status)
	}
	if p := r.providerOf("anthropic"); p.Provider.Connected {
		t.Errorf("after removing the key the provider is still connected")
	}
	for _, answer := range append(answers, logged.Bytes()) {
		if bytes.Contains(answer, []byte(madeUpKey)) {
			t.Errorf("the key leaked: %s", answer)
		}
	}
}

// Showing a model and choosing the default keep the person's own
// providers in the models file.
func TestChoicesKeepThePersonsOwnProviders(t *testing.T) {
	r, dir := keyRig(t, &keys{})
	writeFile(t, dir, contract.KeyFile, "ANTHROPIC_API_KEY=k\n")
	before, _ := os.ReadFile(filepath.Join(dir, contract.ModelsFile))
	for _, call := range []struct {
		route string
		body  any
	}{
		{contract.RouteShowModel, contract.ShowModel{Model: "anthropic/claude-opus-5-5", Shown: false}},
		{contract.RouteDefaultModel, contract.SetDefault{Model: "anthropic/claude-haiku-5-5"}},
	} {
		if status, answer := r.raw(http.MethodPost, call.route, call.body); status != http.StatusNoContent {
			t.Fatalf("%s = %d %s", call.route, status, answer)
		}
	}
	c := r.catalogOf()
	if c.DefaultModel != "anthropic/claude-haiku-5-5" {
		t.Errorf("default = %s", c.DefaultModel)
	}
	for _, m := range c.Models {
		if m.ID == "anthropic/claude-opus-5-5" {
			t.Errorf("a hidden model is offered")
		}
	}
	var doc struct {
		Providers map[string]json.RawMessage `json:"providers"`
	}
	after, _ := os.ReadFile(filepath.Join(dir, contract.ModelsFile))
	if err := json.Unmarshal(after, &doc); err != nil || !strings.Contains(string(doc.Providers["anthropic"]), "/v1/messages") {
		t.Errorf("the person's provider was lost: before %s, after %s", before, after)
	}
	if status, _ := r.raw(http.MethodPost, contract.RouteShowModel, contract.ShowModel{Model: "nobody/none", Shown: true}); status != http.StatusBadRequest {
		t.Errorf("showing an unknown model = %d, want 400", status)
	}
}

// A provider of one's own, added through the Daemon with its key, serves a
// Prompt on its own endpoint; a catalog's provider added with no key is
// listed as added and not connected.
func TestAProviderOfOnesOwnIsUsed(t *testing.T) {
	seen := &keys{}
	server := httptest.NewServer(http.HandlerFunc(seen.serve))
	defer server.Close()
	r, _ := keyRig(t, &keys{})
	own := contract.NewProvider{Name: "My Gateway", Wire: "anthropic-messages", Endpoint: server.URL + "/v1/messages",
		KeyVariable: "MY_GATEWAY_KEY", Models: []string{"gw-small"}}
	var info contract.ProviderInfo
	if status := r.do(http.MethodPost, contract.RouteProviders, own, &info); status != http.StatusCreated || info.ID != "my-gateway" || !info.Added {
		t.Fatalf("add = %d %+v", status, info)
	}
	if status, _ := r.raw(http.MethodPost, contract.RouteProviders, own); status != http.StatusBadRequest {
		t.Errorf("adding it twice = %d, want 400", status)
	}
	if status, _ := r.raw(http.MethodPost, path(contract.RouteProviderKey, "my-gateway"), contract.SetKey{Value: madeUpKey}); status != http.StatusNoContent {
		t.Fatalf("set key = %d", status)
	}
	s := r.create(t.TempDir())
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "hi", Model: "my-gateway/gw-small"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	eventually(t, "the Run to complete", func() bool { return r.runsEnded(s.ID, gotato.RunStatusCompleted) == 1 })
	if got := seen.all(); len(got) != 1 || got[0] != madeUpKey {
		t.Errorf("the gateway saw %d requests", len(got))
	}
	if status := r.do(http.MethodPost, contract.RouteProviders, contract.NewProvider{ID: "openai"}, &info); status != http.StatusCreated || !info.Added || info.Connected {
		t.Errorf("add openai = %d %+v", status, info)
	}
	if status, _ := r.raw(http.MethodPost, contract.RouteProviders, contract.NewProvider{ID: "no-such"}); status != http.StatusNotFound {
		t.Errorf("adding an unknown provider = %d, want 404", status)
	}
}

// With no configuration directory nothing is written.
func TestNoConfigDirWritesNothing(t *testing.T) {
	r := newRig(t, nil, nil)
	if status, _ := r.raw(http.MethodPost, path(contract.RouteProviderKey, "anthropic"), contract.SetKey{Value: madeUpKey}); status != http.StatusBadRequest {
		t.Errorf("set key with no directory = %d, want 400", status)
	}
}

// The page of a provider with no key lists every model of it, and one of
// them can be shown, though the Daemon holds the models of only the
// providers in use.
func TestAProviderNotInUseListsItsModels(t *testing.T) {
	dir := t.TempDir()
	r := newRig(t, nil, func(cfg *testConfig) { cfg.GlobalDir = dir })
	p := r.providerOf("openai")
	if p.Provider.Connected || len(p.Models) == 0 {
		t.Fatalf("openai = %+v with %d models, want models and no key", p.Provider, len(p.Models))
	}
	show := contract.ShowModel{Model: p.Models[0].ID, Shown: true}
	if status, answer := r.raw(http.MethodPost, contract.RouteShowModel, show); status != http.StatusNoContent {
		t.Errorf("showing %s = %d %s", show.Model, status, answer)
	}
}
