package accounts

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models/catalog"
	"github.com/jinhuang712/gotato/models/wiretest"
)

// A fact the person states for a model while the Daemon runs counts at the
// model's next request, as a key does: the request asks the provider to drop
// reasoning whose prefix changed once the models file says the provider binds
// it, and a model that was built before the change is built again.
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
	asksToDrop := func() bool {
		t.Helper()
		if _, err := say(t, m); err != nil {
			t.Fatal(err)
		}
		requests := fake.Requests()
		return strings.Contains(string(requests[len(requests)-1].Body), "block_binding")
	}
	if asksToDrop() {
		t.Fatal("a model that states no binding asks the provider to drop reasoning")
	}
	write(t, dir, contract.ModelsFile, provider(`, "thinking_binding": true`))
	if !m.Config().Facts.ThinkingBinding {
		t.Fatal("the model does not say that its provider binds reasoning")
	}
	if !asksToDrop() {
		t.Error("the request after the fact was stated does not ask the provider to drop reasoning: the model was not built again")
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
