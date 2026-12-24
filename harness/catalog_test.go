package harness

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/host"
)

// catalogOf reads the Catalog.
func (r *rig) catalogOf() contract.Catalog {
	r.t.Helper()
	var c contract.Catalog
	if status := r.do(http.MethodGet, contract.RouteCatalog, nil, &c); status != http.StatusOK {
		r.t.Fatalf("catalog = %d", status)
	}
	return c
}

// The catalog lists every provider, which ones are connected, and the
// models offered with their rates from the catalog of providers; the
// models file names the default, and one that does not parse is a problem.
func TestTheCatalogComesFromTheProvidersAndTheFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("done")), func(cfg *testConfig) { cfg.GlobalDir = dir })
	c := r.catalogOf()
	connected := 0
	for _, p := range c.Providers {
		if p.Connected {
			connected++
			if p.ID != "anthropic" || p.KeyVariable != "ANTHROPIC_API_KEY" {
				t.Errorf("connected provider = %+v", p)
			}
		}
	}
	if connected != 1 || len(c.Models) != 4 || c.Models[0].Rates == nil || c.Models[0].Provider != "Anthropic" {
		t.Fatalf("catalog = %d connected, models %+v", connected, c.Models)
	}
	writeFile(t, dir, contract.ModelsFile, `{"default": {"model": "anthropic/claude-haiku-5-5", "effort": "low"}}`)
	if c := r.catalogOf(); c.DefaultModel != "anthropic/claude-haiku-5-5" || c.DefaultEffort != "low" || len(c.Problems) != 0 {
		t.Errorf("catalog = %s %s %q, want the file's default", c.DefaultModel, c.DefaultEffort, c.Problems)
	}
	writeFile(t, dir, contract.ModelsFile, `{`)
	if c := r.catalogOf(); len(c.Problems) != 1 || !strings.Contains(c.Problems[0].String(), contract.ModelsFile) || len(c.Models) != 4 {
		t.Errorf("a broken models file gives problems %q and %d models", c.Problems, len(c.Models))
	}
}

// RouteRefreshCatalog fetches the catalog again, keeps it in the data
// directory, and the catalog lists what it fetched.
func TestRefreshReplacesTheCatalog(t *testing.T) {
	t.Parallel()
	source := `{"anthropic": {"name": "Anthropic", "env": ["ANTHROPIC_API_KEY"], "npm": "@ai-sdk/anthropic",
	  "models": {"claude-new": {"name": "Claude New", "tool_call": true, "limit": {"context": 5000, "output": 100}}}}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(source)) }))
	defer server.Close()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("done")), func(cfg *testConfig) { cfg.CatalogSource = server.URL })
	var c contract.Catalog
	if status := r.do(http.MethodPost, contract.RouteRefreshCatalog, nil, &c); status != http.StatusOK {
		t.Fatalf("refresh = %d", status)
	}
	if len(c.Providers) != 1 || len(c.Models) != 1 || c.Models[0].ID != "anthropic/claude-new" || c.Models[0].WindowTokens != 5000 {
		t.Errorf("after a refresh: %+v", c)
	}
	if _, err := os.Stat(filepath.Join(r.h.cfg.DataDir, "catalog.json")); err != nil {
		t.Errorf("the fetched catalog is not kept: %v", err)
	}
}

// A Session stored before model IDs named providers lists under its whole
// ID, and its next Run uses the model of the provider connected.
func TestAnOldModelIDResolves(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("done")), nil)
	old, err := r.h.ensureProfile("claude-opus-5-5", "low")
	if err != nil {
		t.Fatal(err)
	}
	info, err := r.h.Runner().CreateSession(t.Context(), host.CreateSessionRequest{
		Agent: old, Metadata: map[string]string{contract.SessionWorkspace: t.TempDir()},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := r.session(info.ID); got.Model != "anthropic/claude-opus-5-5" || got.Effort != "low" {
		t.Errorf("old session lists as %s@%s", got.Model, got.Effort)
	}
	if status, code := r.prompt(info.ID, contract.Prompt{Text: "hi"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	testkit.Eventually(t, "the run", func() bool { return r.runsEnded(info.ID, core.RunStatusCompleted) == 1 })
	if agent := r.metadata(info.ID)["gotato.agent"]; agent != "anthropic/claude-opus-5-5@low" {
		t.Errorf("gotato.agent = %q, want the whole ID", agent)
	}
}

// A soft ceiling the person states for a model in the models file is the
// Session's, from the next Run on, and a negative one turns it off; a model the
// file states none for keeps its own.
func TestThePersonStatesAModelsSoftCeiling(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("1"), testkit.Text("2"), testkit.Text("3")), func(cfg *testConfig) { cfg.GlobalDir = dir })
	s := r.create(t.TempDir())
	for i, c := range []struct {
		stated string
		want   int
	}{
		{`{"anthropic/claude-haiku-5-5": 123456}`, 123456},
		{`{"anthropic/claude-haiku-5-5": -1}`, 0},
		{`{"anthropic/claude-opus-5-5": 123456}`, 0},
	} {
		writeFile(t, dir, contract.ModelsFile, `{"soft_ceiling_tokens": `+c.stated+`}`)
		if status, code := r.prompt(s.ID, contract.Prompt{Text: "hi", Model: "anthropic/claude-haiku-5-5"}); status != http.StatusAccepted {
			t.Fatalf("prompt = %d %s", status, code)
		}
		testkit.Eventually(t, "the run", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == i+1 })
		report, err := r.h.Runner().Inspect(t.Context(), s.ID, host.InspectConfig{})
		if err != nil || report.CompactSoftCeilingTokens != c.want {
			t.Errorf("%s: soft ceiling = %d, %v; want %d", c.stated, report.CompactSoftCeilingTokens, err, c.want)
		}
	}
	if problems := r.h.models.Catalog().Problems; len(problems) != 0 {
		t.Errorf("problems of the models file = %v", problems)
	}
}

// A Prompt may name only an effort its model takes; with none named, the
// Session's effort is changed to one the model takes.
func TestAnEffortIsTheModelsOwn(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, contract.ModelsFile, `{"providers": {"gw": {"wire": "openai-chat-completions", "endpoint": "https://gw.test/v1/chat/completions",
	  "key": "GW_KEY", "models": {"plain": {"window": 1000}}}}}`)
	r := newRig(t, testkit.NewFakeModel(testkit.Text("done")), func(cfg *testConfig) {
		cfg.GlobalDir, cfg.Getenv = dir, testEnv{"ANTHROPIC_API_KEY": "k", "GW_KEY": "k"}.get
	})
	s := r.create(t.TempDir())
	if status, _ := r.prompt(s.ID, contract.Prompt{Text: "hi", Model: "gw/plain", Effort: "high"}); status != http.StatusBadRequest {
		t.Errorf("an effort the model does not take = %d, want 400", status)
	}
	if status, _ := r.prompt(s.ID, contract.Prompt{Text: "hi", Model: "gw/plain"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d", status)
	}
	testkit.Eventually(t, "the run", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
	if got := r.session(s.ID); got.Model != "gw/plain" || got.Effort != "" {
		t.Errorf("session = %s@%s, want gw/plain with no effort", got.Model, got.Effort)
	}
}
