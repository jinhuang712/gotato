// Package provider builds the Model a Session talks to, on Gotato's model
// bridge, from a provider of the catalog, its key and a model ID: where the
// model is, how to speak to it and what it is. It holds no call of its own:
// the bridge sends, retries and reads the stream. Keys reach it as values,
// and it reads no file.
package provider

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/catalog"
	"github.com/jinhuang712/gotato/models/wire"
)

const (
	// DefaultVersion is the anthropic-version header an Anthropic request
	// carries.
	DefaultVersion = "2026-10-21"
	// defaultCacheRetention is how long a provider is taken to keep a prompt
	// cache when the catalog does not say.
	defaultCacheRetention = 5 * time.Minute
)

// ChatGPT is the ID of the provider that runs models on a person's ChatGPT
// plan, signed in with ChatGPT: its key is the access token of the sign-in,
// and its requests take the shape the plan accepts (wire.Responses
// ChatGPTPlan).
const ChatGPT = "chatgpt"

// anthropic is the ID of Anthropic itself, the one provider known to take the
// beta header that wire.AnthropicMessages.DropMismatched sends.
const anthropic = "anthropic"

// idSeparator parts a provider from a model in a model ID.
const idSeparator = "/"

// preferredEffort is the effort a model is given when nothing names one and
// it takes it.
const preferredEffort = "high"

// ErrNotConnected is the error of a model whose provider has no key.
var ErrNotConnected = errors.New("provider: the model's provider has no key")

// Account is a provider with its key: the catalog's facts, and the key that
// connects it.
type Account struct {
	catalog.Provider

	ID string
	// key is the provider's key; empty is not connected. It is never
	// written out.
	key string
}

// NewAccount returns the provider of an ID with its facts and its key; an
// empty key is not connected.
func NewAccount(id string, p catalog.Provider, key string) Account {
	return Account{ID: id, Provider: p, key: key}
}

// Connected reports whether the provider's key is set.
func (a Account) Connected() bool { return a.key != "" }

// KeyVariable is the variable to set the provider's key in.
func (a Account) KeyVariable() string {
	if len(a.Env) == 0 {
		return ""
	}
	return a.Env[0]
}

// Model is the model of the provider by its name at the provider.
func (a Account) Model(name string) Found {
	return Found{ID: a.ID + idSeparator + name, Name: name, Account: a, Model: a.Models[name]}
}

// Found is a model of a provider.
type Found struct {
	catalog.Model

	// ID is the model's whole ID, "<provider>/<model>", and Name its ID
	// at its provider.
	ID, Name string
	Account  Account
}

// Find finds a model of accounts by its whole ID. An ID that names no provider
// of accounts is a model's own name, and is that of the first connected
// provider that has it.
func Find(accounts []Account, id string) (Found, bool) {
	if provider, name, ok := strings.Cut(id, idSeparator); ok {
		for _, a := range accounts {
			if _, has := a.Models[name]; has && a.ID == provider {
				return a.Model(name), true
			}
		}
	}
	for _, a := range accounts {
		if _, has := a.Models[id]; has && a.Connected() {
			return a.Model(id), true
		}
	}
	return Found{}, false
}

// New returns the Model of a model ID of accounts and an effort, on its
// provider's wire, endpoint and key. The options set how that wire is used, such
// as how often a request is sent again (wire.WithRetry).
func New(accounts []Account, id, effort string, options ...wire.Option) (models.Model, error) {
	found, ok := Find(accounts, id)
	if !ok {
		return nil, fmt.Errorf("provider: no provider has the model %s", id)
	}
	if !found.Account.Connected() {
		return nil, ErrNotConnected
	}
	return found.build(effort, options)
}

// Conn is what reaching a model takes: its wire, endpoint and key. Two
// equal Conns reach the model the same way.
type Conn struct {
	Wire           catalog.Wire
	Endpoint       string
	CacheKeyHeader string
	key            string
}

// Conn is how the model is reached.
func (f Found) Conn() Conn {
	return Conn{
		Wire:           cmp.Or(f.Wire, f.Account.Wire),
		Endpoint:       cmp.Or(f.Endpoint, f.Account.Endpoint),
		CacheKeyHeader: f.Account.CacheKeyHeader,
		key:            f.Account.key,
	}
}

// build is the Model of f at an effort, with options of its wire.
func (f Found) build(effort string, options []wire.Option) (models.Model, error) {
	conn := f.Conn()
	var wireAPI wire.API
	switch conn.Wire {
	case catalog.WireAnthropicMessages:
		wireAPI = wire.AnthropicMessages{Version: DefaultVersion, DropMismatched: f.Account.ID == anthropic}
	case catalog.WireResponses:
		wireAPI = wire.Responses{ChatGPTPlan: f.Account.ID == ChatGPT}
	case catalog.WireChatCompletions:
		wireAPI = wire.ChatCompletions{SendEffort: true}
	case catalog.WireGemini:
		wireAPI = wire.Gemini{}
		conn.Endpoint = geminiEndpoint(conn.Endpoint, f.Name)
	default:
		return nil, fmt.Errorf("provider: the model %s names no known wire", f.ID)
	}
	return wire.New(wireAPI, wire.Connection{Endpoint: conn.Endpoint, APIKey: conn.key, CacheKeyHeader: conn.CacheKeyHeader}, f.Describe(effort), options...)
}

// geminiEndpoint is the URL of a model of the Gemini API, which has the model's
// name in its path. The catalog's endpoint ends before the name; a person's own
// may be the whole URL, or hold "{model}" where the name goes.
func geminiEndpoint(endpoint, model string) string {
	escaped := url.PathEscape(model)
	switch {
	case strings.Contains(endpoint, "{model}"):
		return strings.ReplaceAll(endpoint, "{model}", escaped)
	case strings.Contains(endpoint, ":streamGenerateContent"):
		return endpoint
	default:
		return strings.TrimRight(endpoint, "/") + "/" + escaped + ":streamGenerateContent?alt=sse"
	}
}

// Describe is what the Model of f at an effort says of itself, as far as the
// catalog knows it. A model the catalog states no reply length for keeps its
// wire's default.
func (f Found) Describe(effort string) models.ModelConfig {
	window := models.WindowUnknown()
	if f.Window > 0 {
		window = models.WindowTokens(f.Window)
	}
	return models.ModelConfig{
		Name: f.Name,
		Facts: models.ModelFacts{
			Window: window, CacheRetention: f.cacheRetention(), PriceTierTokens: f.priceTier(),
			Images: f.TakesImages(), ImageEdgePixels: f.ImageEdgePixels, ImagePixels: f.ImagePixels,
			ThinkingBinding: f.ThinkingBinding, MidSystem: f.MidSystem, ProgressNotes: f.ProgressNotes,
		},
		Sampling: models.Sampling{ReasoningEffort: effort, MaxTokens: f.maxTokens()},
	}
}

// maxTokens is the longest reply to ask for, or 0 to leave it to the provider.
// The source writes the whole window where it knows no limit of the reply. A
// prompt has no room beside that, and a server that checks the two together
// refuses every request, so only a wire that needs a limit is given it.
func (f Found) maxTokens() uint32 {
	if f.Window > 0 && f.Output >= f.Window && f.Conn().Wire != catalog.WireAnthropicMessages {
		return 0
	}
	return uint32(min(max(f.Output, 0), math.MaxUint32))
}

// cacheRetention is how long f's provider keeps the prompt cache.
func (f Found) cacheRetention() time.Duration {
	if f.CacheMinutes <= 0 {
		return defaultCacheRetention
	}
	return time.Duration(f.CacheMinutes) * time.Minute
}

// priceTier is the smallest prompt size past which the catalog prices f
// higher, or 0 when it prices every size alike or states no rates.
func (f Found) priceTier() int {
	if f.Rates == nil {
		return 0
	}
	tier := 0
	for _, t := range f.Rates.Tiers {
		if t.AboveTokens > 0 && (tier == 0 || t.AboveTokens < tier) {
			tier = t.AboveTokens
		}
	}
	return tier
}

// Describe is what the Model of a model ID of accounts and an effort says of
// itself, and of an ID no provider has, its name and an unknown window.
func Describe(accounts []Account, id, effort string) models.ModelConfig {
	found, ok := Find(accounts, id)
	if !ok {
		found = Found{ID: id, Name: id}
	}
	return found.Describe(effort)
}

// Takes reports whether the model takes effort; an empty effort is taken by
// a model that takes none.
func (f Found) Takes(effort string) bool {
	if len(f.Efforts) == 0 {
		return effort == ""
	}
	return slices.Contains(f.Efforts, effort)
}

// EffortOr is effort when the model takes it, else the effort the model is
// given by default: high when it takes it, else its least, else none.
func (f Found) EffortOr(effort string) string {
	switch {
	case len(f.Efforts) == 0:
		return ""
	case f.Takes(effort):
		return effort
	case f.Takes(preferredEffort):
		return preferredEffort
	default:
		return f.Efforts[0]
	}
}
