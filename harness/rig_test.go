package harness

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/accounts"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// waitFor is how long a test polls for a state before it fails. No test that
// passes waits it out, so it leaves room for a machine under load.
const waitFor = 30 * time.Second

// pollEvery is how often a test looks at a state it waits for.
const pollEvery = 5 * time.Millisecond

// rig is one Harness served over HTTP for a test, with a fake model.
type rig struct {
	t      *testing.T
	h      *Harness
	server *httptest.Server
	model  *testkit.FakeModel
	mu     sync.Mutex
	chosen []string
}

// testConfig is the Config of a rig, and what its Models are built from:
// the environment its keys are read from and the URL its catalog is fetched
// from.
type testConfig struct {
	Config

	Getenv        func(string) string
	CatalogSource string
	ChatGPT       accounts.ChatGPTConfig
}

// newRig builds a Harness on a fake model and a directory of its own, with
// the person's models of its GlobalDir. A test that asks no model gives nil.
// edit changes the Config before New.
func newRig(t *testing.T, model *testkit.FakeModel, edit func(*testConfig)) *rig {
	t.Helper()
	model = cmp.Or(model, testkit.NewFakeModel())
	r := &rig{t: t, model: model}
	cfg := testConfig{
		DataDir: t.TempDir(),
		Version: "test",
		Getenv:  testEnv{"ANTHROPIC_API_KEY": "test-key"}.get,
		NewModel: func(name, effort string) (models.Model, error) {
			r.mu.Lock()
			r.chosen = append(r.chosen, name+"@"+effort)
			r.mu.Unlock()
			return model, nil
		},
	}
	if edit != nil {
		edit(&cfg)
	}
	if cfg.Models == nil {
		cfg.Models = accounts.New(accounts.Config{Dir: cfg.GlobalDir, Getenv: cfg.Getenv, CatalogDir: cfg.DataDir, CatalogSource: cfg.CatalogSource, ChatGPT: cfg.ChatGPT})
	}
	h, err := New(cfg.Config)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	r.h = h
	r.server = httptest.NewServer(h.Handler())
	t.Cleanup(func() {
		r.server.CloseClientConnections()
		r.server.Close()
		ctx, cancel := context.WithTimeout(context.Background(), waitFor)
		defer cancel()
		if err := h.Close(ctx); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return r
}

// testEnv is an environment of the names it holds, so that no key of the
// machine's own reaches a test.
type testEnv map[string]string

// get reads a name.
func (e testEnv) get(name string) string { return e[name] }

// do sends a request with body as JSON, decodes the answer into out when it
// is not nil, and returns the status.
func (r *rig) do(method, path string, body, out any) int {
	r.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			r.t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	request, err := http.NewRequest(method, r.server.URL+path, reader)
	if err != nil {
		r.t.Fatal(err)
	}
	response, err := r.server.Client().Do(request)
	if err != nil {
		r.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = response.Body.Close() }()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		r.t.Fatal(err)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			r.t.Fatalf("%s %s: %d %s: %v", method, path, response.StatusCode, raw, err)
		}
	}
	return response.StatusCode
}

// create makes a Session in workspace and returns it.
func (r *rig) create(workspace string) contract.SessionInfo {
	r.t.Helper()
	var info contract.SessionInfo
	if status := r.do(http.MethodPost, contract.RouteSessions, contract.NewSession{Workspace: workspace}, &info); status != http.StatusCreated {
		r.t.Fatalf("create = %d, want 201", status)
	}
	return info
}

// path fills the {id} of a route.
func path(route, id string) string { return strings.Replace(route, "{id}", id, 1) }

// prompt posts a Prompt and returns the status and the error code, if any.
func (r *rig) prompt(id string, p contract.Prompt) (int, string) {
	r.t.Helper()
	var answer struct {
		Code string `json:"code"`
	}
	status := r.do(http.MethodPost, path(contract.RoutePrompt, id), p, &answer)
	return status, answer.Code
}

// list reads the Session list.
func (r *rig) list() contract.SessionList {
	r.t.Helper()
	var list contract.SessionList
	if status := r.do(http.MethodGet, contract.RouteSessions, nil, &list); status != http.StatusOK {
		r.t.Fatalf("list = %d", status)
	}
	return list
}

// session finds one Session in the list.
func (r *rig) session(id string) contract.SessionInfo {
	r.t.Helper()
	for _, s := range r.list().Sessions {
		if s.ID == id {
			return s
		}
	}
	r.t.Fatalf("session %s is not in the list", id)
	return contract.SessionInfo{}
}

// eventually fails the test when ok does not hold within waitFor.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(waitFor)
	tick := time.NewTicker(pollEvery)
	defer tick.Stop()
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		<-tick.C
	}
}

// runsEnded counts the run_ended Events of a Session with status, read from
// its stored Events.
func (r *rig) runsEnded(id string, status core.RunStatus) int {
	r.t.Helper()
	count := 0
	for _, event := range r.storedOf(id) {
		if ended, ok := event.(core.RunEnded); ok && ended.Status == status {
			count++
		}
	}
	return count
}

// metadata reads a Session's stored metadata.
func (r *rig) metadata(id string) map[string]string {
	r.t.Helper()
	doc, err := r.h.Runner().Record(context.Background(), id)
	if err != nil {
		r.t.Fatalf("Record: %v", err)
	}
	return doc.Metadata
}

// blocked returns a fake model whose calls wait until release is called.
func blocked(scripts ...testkit.Script) (*testkit.FakeModel, func()) {
	model := testkit.NewFakeModel(scripts...)
	gate := make(chan struct{})
	model.Block = gate
	var once sync.Once
	return model, func() { once.Do(func() { close(gate) }) }
}
