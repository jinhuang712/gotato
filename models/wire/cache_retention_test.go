package wire

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// sentCacheTTL returns the cache ttl an encoded request asks for, and fails
// when an Anthropic request's markers disagree.
func sentCacheTTL(t *testing.T, api apiKind, body string) string {
	t.Helper()
	switch api {
	case APIAnthropicMessages:
		markers := cacheControls(t, body)
		if len(markers) == 0 {
			t.Fatalf("no cache_control in %s", body)
		}
		first, _ := markers[0]["ttl"].(string)
		for _, marker := range markers {
			if ttl, _ := marker["ttl"].(string); ttl != first || marker["type"] != "ephemeral" {
				t.Fatalf("cache_control markers disagree: %v", markers)
			}
		}
		return first
	default:
		raw, ok := topLevel(t, body)["prompt_cache_options"]
		if !ok {
			return ""
		}
		var options struct {
			TTL string `json:"ttl"`
		}
		if err := json.Unmarshal(raw, &options); err != nil {
			t.Fatal(err)
		}
		return options.TTL
	}
}

// The retention steers the encoder through the wire's Encode as well, from the
// model the Client was built with, and a negative one is refused by New.
func TestCacheRetentionReachesTheWireThroughTheClient(t *testing.T) {
	client, err := New(AnthropicMessages{}, Connection{Endpoint: "https://llm.example.com/v1/messages"},
		models.ModelConfig{Name: "m", Facts: models.ModelFacts{Window: models.WindowUnknown(), CacheRetention: 2 * time.Hour}})
	if err != nil {
		t.Fatal(err)
	}
	if got := client.Config().Facts.CacheRetention; got != 2*time.Hour {
		t.Fatalf("Config().Facts.CacheRetention = %v", got)
	}
	encoded, err := client.wire.Encode(Call{Model: client.Config(), Request: models.ModelRequest{SystemInstructions: "sys",
		CacheBreakpoints: []models.CacheBreakpoint{{After: models.CacheAnchorAfterSystem}}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := sentCacheTTL(t, APIAnthropicMessages, string(encoded.Body)); got != "1h" {
		t.Fatalf("ttl = %q, want 1h", got)
	}
	_, err = New(AnthropicMessages{}, Connection{Endpoint: "https://llm.example.com/v1/messages"},
		models.ModelConfig{Name: "m", Facts: models.ModelFacts{Window: models.WindowUnknown(), CacheRetention: -time.Minute}})
	if err == nil {
		t.Fatal("a negative retention was accepted")
	}
}
