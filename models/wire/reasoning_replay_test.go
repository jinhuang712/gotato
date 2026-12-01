package wire

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// Without the beta header, block_binding is refused with a 400. The header
// joins any anthropic-beta value the configuration already sends.
func TestAnthropicBindingSendsItsBetaHeader(t *testing.T) {
	for _, tc := range []struct {
		binding          bool
		configured, want string
	}{
		{true, "", anthropicBindingBeta},
		{true, "files-api-2025-04-14", "files-api-2025-04-14," + anthropicBindingBeta},
		{false, "", ""},
		{false, "files-api-2025-04-14", "files-api-2025-04-14"},
	} {
		var got string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got = r.Header.Get("anthropic-beta")
			w.Header().Set("Content-Type", "text/event-stream")
			for _, event := range textReply[APIAnthropicMessages] {
				writeSSE(t, w, event)
			}
		}))
		headers := map[string]string{}
		if tc.configured != "" {
			headers["anthropic-beta"] = tc.configured
		}
		client, err := New(AnthropicMessages{}, Connection{Endpoint: server.URL, APIKey: "k", Headers: headers}, modelOf(models.ModelFacts{ThinkingBinding: tc.binding}))
		if err != nil {
			t.Fatal(err)
		}
		stream, err := client.Stream(context.Background(), models.ModelRequest{Messages: []models.Message{models.UserMessage("q")}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := collectEvents(t, stream); err != nil {
			t.Fatal(err)
		}
		server.Close()
		if got != tc.want {
			t.Errorf("binding=%v configured %q: anthropic-beta = %q, want %q", tc.binding, tc.configured, got, tc.want)
		}
	}
}
