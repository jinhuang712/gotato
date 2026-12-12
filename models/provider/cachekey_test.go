package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/catalog"
)

// A model of a provider that names a cache key header sends each request's
// cache key in it, as OpenCode's providers ask of a coding agent.
func TestAModelSendsItsCacheKeyInTheHeaderItsProviderNames(t *testing.T) {
	got := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got <- r.Header.Get("x-opencode-session")
		http.Error(w, "stop here", http.StatusBadRequest)
	}))
	defer srv.Close()
	p := catalog.Provider{Wire: catalog.WireChatCompletions, Endpoint: srv.URL, CacheKeyHeader: "x-opencode-session",
		Models: map[string]catalog.Model{"m": {Window: 100000}}}
	model, err := New([]Account{NewAccount("go", p, "key")}, "go/m", "")
	if err != nil {
		t.Fatal(err)
	}
	request := models.ModelRequest{Messages: []models.Message{models.UserMessage("hi")}, CacheKey: "conversation-1"}
	if stream, err := model.Stream(context.Background(), request); err == nil {
		_ = stream.Close()
	}
	if header := <-got; header != "conversation-1" {
		t.Fatalf("x-opencode-session = %q, want the request's cache key", header)
	}
}
