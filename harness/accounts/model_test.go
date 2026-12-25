package accounts

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models/catalog"
	"github.com/jinhuang712/gotato/models/wiretest"
)

// A fact the person states for a model while the Daemon runs counts at the
// model's next request, as a key does: the request asks for the model's notes
// once the models file says that it writes them, and a model that was built
// before the change is built again.
func TestAFactStatedWhileTheDaemonRunsCountsAtTheNextRequest(t *testing.T) {
	fake := wiretest.New()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	dir := t.TempDir()
	write(t, dir, contract.KeyFile, "MY_KEY=k\n")
	provider := func(facts string) string {
		return `{"providers": {"mine": {"name": "Mine", "wire": "anthropic-messages", "key": "MY_KEY",
		  "endpoint": "` + server.URL + `/v1/messages", "models": {"m": {"window": 200000` + facts + `}}}}}`
	}
	write(t, dir, contract.ModelsFile, provider(""))
	a := New(Config{Dir: dir, Getenv: env{}.get, CatalogDir: t.TempDir()})
	m := a.Model("mine/m", "")
	asksForNotes := func() bool {
		t.Helper()
		if _, err := say(t, m); err != nil {
			t.Fatal(err)
		}
		requests := fake.Requests()
		return strings.Contains(string(requests[len(requests)-1].Body), `"display":"updates"`)
	}
	if asksForNotes() {
		t.Fatal("a model that states no notes asks the provider for them")
	}
	write(t, dir, contract.ModelsFile, provider(`, "progress_notes": true`))
	if !m.Config().Facts.ProgressNotes {
		t.Fatal("the model does not say that it writes notes")
	}
	if !asksForNotes() {
		t.Error("the request after the fact was stated does not ask the provider for notes: the model was not built again")
	}
}

// A model keeps its connections while the files state the same of it.
func TestAModelIsBuiltOnceWhileItsFactsStand(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, contract.KeyFile, "ANTHROPIC_API_KEY=k\n")
	m := &providerModel{read: func() *setup { return setupIn(testCatalog(), dir, env{}.get) }, id: "anthropic/a1"}
	first, err := m.current(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.current(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Error("the model was built again though nothing changed")
	}
	write(t, dir, contract.ModelsFile, `{"providers": {"anthropic": {"models": {"a1": {"inputs": ["text", "`+catalog.InputImage+`"]}}}}}`)
	third, err := m.current(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if third == first {
		t.Error("the model was not built again after the files stated that it takes images")
	}
}

// A provider that takes no more requests for a while names a wait, more than
// once when many conversations share its key. The Run waits for it, since one
// that ended there would wait for a person to go on.
func TestABusyProviderIsWaitedFor(t *testing.T) {
	var asked atomic.Int32
	fake := wiretest.New()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if asked.Add(1) <= resends {
			w.Header().Set("Retry-After-Ms", "1")
			http.Error(w, "slow down", http.StatusTooManyRequests)
			return
		}
		fake.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	dir := t.TempDir()
	write(t, dir, contract.KeyFile, "MY_KEY=k\n")
	write(t, dir, contract.ModelsFile, `{"providers": {"mine": {"name": "Mine", "wire": "openai-chat-completions", "key": "MY_KEY",
	  "endpoint": "`+server.URL+`/v1/chat/completions", "models": {"m": {"window": 200000}}}}}`)
	m := New(Config{Dir: dir, Getenv: env{}.get, CatalogDir: t.TempDir()}).Model("mine/m", "")
	if _, err := say(t, m); err != nil {
		t.Errorf("the call ended after %d requests: %v", asked.Load(), err)
	}
}
