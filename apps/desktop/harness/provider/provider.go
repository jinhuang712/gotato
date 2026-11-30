// Package provider builds the Model a Session talks to, on Gotato's model
// bridge. It holds no call of its own: the bridge sends, retries and reads
// the stream, and this package only says where the model is and what it is.
package provider

import (
	"errors"
	"time"

	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/model"
)

const (
	// DefaultEndpoint is where the Anthropic Messages API is served.
	DefaultEndpoint = "https://api.anthropic.com/v1/messages"
	// DefaultVersion is the anthropic-version header a request carries.
	DefaultVersion = "2026-10-21"
	// windowTokens is the context window of the current Claude models.
	windowTokens = 1_000_000
	// cacheRetention is how long the provider keeps a prompt cache by default.
	cacheRetention = 5 * time.Minute
)

// Config names one model behind the Anthropic Messages API.
type Config struct {
	// Endpoint is the complete URL requests are posted to. Empty is
	// DefaultEndpoint.
	Endpoint string
	// APIKey is the credential. New refuses an empty one.
	APIKey string
	// Model is the model's id as the provider knows it, such as
	// "claude-haiku-5-5". New refuses an empty one.
	Model string
	// Effort is how hard the model works on a request: "low", "medium",
	// "high", "xhigh" or "max". Empty leaves the provider's default.
	Effort string
}

// New returns the Model that cfg names.
func New(cfg Config) (gotato.Model, error) {
	if cfg.Model == "" {
		return nil, errors.New("provider: no model named")
	}
	if cfg.APIKey == "" {
		return nil, errors.New("provider: no API key")
	}
	endpoint := cfg.Endpoint
	if endpoint == "" {
		endpoint = DefaultEndpoint
	}
	wire := model.AnthropicMessages{Version: DefaultVersion}
	conn := model.Connection{Endpoint: endpoint, APIKey: cfg.APIKey}
	return model.New(wire, conn, Describe(cfg.Model, cfg.Effort))
}

// Describe is what the Model of a model id and an effort says of itself: its
// name, its window and how hard it works. New's Model reports the same.
func Describe(name, effort string) gotato.ModelConfig {
	return gotato.ModelConfig{
		Name:     name,
		Facts:    gotato.ModelFacts{Window: gotato.WindowTokens(windowTokens), CacheRetention: cacheRetention},
		Sampling: gotato.Sampling{ReasoningEffort: effort},
	}
}
