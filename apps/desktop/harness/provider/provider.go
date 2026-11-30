// Package provider builds the Model a Session talks to, on Gotato's model
// bridge, from the catalog of providers and the person's files: the key file,
// which connects a provider, and the models file, which states the default,
// the models offered, and providers the catalog lacks. It holds no call of
// its own: the bridge sends, retries and reads the stream, and this package
// only says where the model is, how to speak to it and what it is.
package provider

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jinhuang712/gotato/apps/desktop/harness/catalog"
	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/model"
)

const (
	// DefaultVersion is the anthropic-version header an Anthropic request
	// carries.
	DefaultVersion = "2026-10-21"
	// cacheRetention is how long a provider keeps a prompt cache by default.
	cacheRetention = 5 * time.Minute
)

// ErrNotConnected is the error of a model whose provider has no key.
var ErrNotConnected = errors.New("provider: the model's provider has no key")

// New returns the Model of a model ID and an effort, on its provider's wire,
// endpoint and key.
func (s Setup) New(id, effort string) (gotato.Model, error) {
	found, ok := s.Find(id)
	if !ok {
		return nil, fmt.Errorf("provider: no provider has the model %s", id)
	}
	if !found.Account.Connected() {
		return nil, ErrNotConnected
	}
	return found.build(effort)
}

// Conn is what reaching a model takes: its wire, endpoint and key. Two
// equal Conns reach the model the same way.
type Conn struct {
	Wire     catalog.Wire
	Endpoint string
	key      string
}

// Conn is how the model is reached.
func (f Found) Conn() Conn {
	return Conn{
		Wire:     catalog.Wire(cmp.Or(string(f.Wire), string(f.Account.Wire))),
		Endpoint: cmp.Or(f.Endpoint, f.Account.Endpoint),
		key:      f.Account.key,
	}
}

// build is the Model of f at an effort.
func (f Found) build(effort string) (gotato.Model, error) {
	conn := f.Conn()
	var wire model.WireAPI
	switch conn.Wire {
	case catalog.WireAnthropicMessages:
		wire = model.AnthropicMessages{Version: DefaultVersion}
	case catalog.WireResponses:
		wire = model.Responses{}
	case catalog.WireChatCompletions:
		wire = chatWithEffort{}
	default:
		return nil, fmt.Errorf("provider: the model %s names no known wire", f.ID)
	}
	return model.New(wire, model.Connection{Endpoint: conn.Endpoint, APIKey: conn.key}, f.Describe(effort))
}

// Describe is what the Model of f at an effort says of itself: the name its
// provider knows it by, its window, how hard it works and, when the catalog
// knows it, the longest reply it may write; a model the catalog states no
// length for keeps its wire's default.
func (f Found) Describe(effort string) gotato.ModelConfig {
	window := gotato.WindowUnknown()
	if f.Window > 0 {
		window = gotato.WindowTokens(f.Window)
	}
	sampling := gotato.Sampling{ReasoningEffort: effort}
	if f.Output > 0 {
		sampling.MaxTokens = uint32(min(f.Output, math.MaxUint32))
	}
	return gotato.ModelConfig{
		Name:     f.Name,
		Facts:    gotato.ModelFacts{Window: window, CacheRetention: cacheRetention},
		Sampling: sampling,
	}
}

// Describe is what the Model of a model ID and an effort says of itself, and
// of an ID no provider has, its name and an unknown window.
func (s Setup) Describe(id, effort string) gotato.ModelConfig {
	found, ok := s.Find(id)
	if !ok {
		found = Found{ID: id, Name: id}
	}
	return found.Describe(effort)
}
