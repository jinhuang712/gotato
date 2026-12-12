package catalog

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// SourceURL is the open catalog the facts come from.
const SourceURL = "https://models.dev/api.json"

// The packages the source names a provider's protocol by.
const (
	npmAnthropic = "@ai-sdk/anthropic"
	npmOpenAI    = "@ai-sdk/openai"
	npmCompat    = "@ai-sdk/openai-compatible"
	npmGoogle    = "@ai-sdk/google"
)

// The base URLs of the providers the source gives no URL for.
const (
	anthropicBase = "https://api.anthropic.com/v1"
	openAIBase    = "https://api.openai.com/v1"
	googleBase    = "https://generativelanguage.googleapis.com/v1beta"
)

// The shapes a model of the source may name, which pick a wire of their own.
const (
	shapeResponses   = "responses"
	shapeCompletions = "completions"
)

// The source's words for what a model is and takes.
const (
	statusDeprecated = "deprecated"
	optionEffort     = "effort"
	tierContext      = "context"
)

// devProvider is a provider as the source writes it.
type devProvider struct {
	Name   string              `json:"name"`
	Env    []string            `json:"env"`
	NPM    string              `json:"npm"`
	API    string              `json:"api"`
	Models map[string]devModel `json:"models"`
}

// devModel is a model as the source writes it.
type devModel struct {
	Name     string `json:"name"`
	ToolCall bool   `json:"tool_call"`
	Status   string `json:"status"`
	Released string `json:"release_date"`
	Limit    struct {
		Context int `json:"context"`
		Output  int `json:"output"`
	} `json:"limit"`
	Reasoning []struct {
		Type   string   `json:"type"`
		Values []string `json:"values"`
	} `json:"reasoning_options"`
	Modalities struct {
		Input []string `json:"input"`
	} `json:"modalities"`
	Cost     *devCost `json:"cost"`
	Provider *struct {
		NPM   string `json:"npm"`
		API   string `json:"api"`
		Shape string `json:"shape"`
	} `json:"provider"`
}

// devCost is a model's prices as the source writes them; a missing price is
// nil.
type devCost struct {
	devRates
	Tiers []struct {
		devRates
		Tier struct {
			Type string `json:"type"`
			Size int    `json:"size"`
		} `json:"tier"`
	} `json:"tiers"`
}

// devRates are four prices, each nil when the source names none.
type devRates struct {
	Input      *float64 `json:"input"`
	Output     *float64 `json:"output"`
	CacheRead  *float64 `json:"cache_read"`
	CacheWrite *float64 `json:"cache_write"`
}

// FromModelsDev reads the source's catalog and keeps what a Run needs: each
// provider a wire fits, and of it each model that takes tools and is not
// deprecated.
func FromModelsDev(raw []byte) (Catalog, error) {
	var source map[string]devProvider
	if err := json.Unmarshal(raw, &source); err != nil {
		return Catalog{}, fmt.Errorf("catalog: parse the source: %w", err)
	}
	out := Catalog{Providers: map[string]Provider{}}
	for id, p := range source {
		if provider, ok := providerOf(p); ok {
			out.Providers[id] = provider
		}
	}
	return withOwnFacts(out), nil
}

// withOwnFacts is c with the facts Gotato states itself, which the source
// does not, put over it: the image limits of Anthropic's and OpenAI's models
// and how long their prompt cache is kept, which of Anthropic's models bind
// reasoning, take a system message in mid-conversation and write notes between
// their Tool calls, and the header OpenCode's providers take a conversation's
// cache key in. It changes the models of Anthropic and OpenAI in place.
func withOwnFacts(c Catalog) Catalog {
	for _, id := range openCodeIDs {
		if p, ok := c.Providers[id]; ok {
			p.CacheKeyHeader = openCodeSession
			c.Providers[id] = p
		}
	}
	if anthropic, ok := c.Providers[anthropicID]; ok {
		anthropic = withImageLimits(withLongCache(anthropic), anthropicImages)
		anthropic = withFact(anthropic, anthropicBinding, func(m *Model) { m.ThinkingBinding = true })
		anthropic = withFact(anthropic, anthropicMidSystem, func(m *Model) { m.MidSystem = true })
		c.Providers[anthropicID] = withFact(anthropic, anthropicNotes, func(m *Model) { m.ProgressNotes = true })
	}
	if openAI, ok := c.Providers[openAIID]; ok {
		c.Providers[openAIID] = withImageLimits(withOpenAICache(openAI), openAIImages)
	}
	return c
}

// openCodeIDs are the source's IDs of OpenCode's providers, which ask a
// coding agent to send a stable ID for each conversation in openCodeSession,
// to route it and keep its prompt cache.
var openCodeIDs = []string{"opencode", "opencode-go"}

// openCodeSession is the header OpenCode's providers take a conversation's ID
// in.
const openCodeSession = "x-opencode-session"

// openAIID is the source's ID of OpenAI, whose image limits it does not
// state.
const openAIID = "openai"

// originalDetail is the image limit of OpenAI's models that read an image at
// its original detail: 6,000 pixels on the long edge and 10,000 squares of 32
// pixels, which is a little over 10 megapixels.
var originalDetail = imageLimit{edge: 6000, pixels: 10_000_000}

// openAIImages are the image limits of OpenAI's models by model ID: the ones
// its own agent tool sends an image to at original detail.
var openAIImages = map[string]imageLimit{
	"gpt-5.5":       originalDetail,
	"gpt-5.6-luna":  originalDetail,
	"gpt-5.6-sol":   originalDetail,
	"gpt-5.6-terra": originalDetail,
	"gpt-6-astra":   originalDetail,
	"gpt-6-luna":    originalDetail,
	"gpt-6-sol":     originalDetail,
	"gpt-6.1-sol":   originalDetail,
	"gpt-6.1-terra": originalDetail,
	"gpt-6.2-astra": originalDetail,
	"gpt-6.2-sol":   originalDetail,
}

// anthropicID is the source's ID of Anthropic, whose image limits and
// thinking binding it does not state.
const anthropicID = "anthropic"

// imageLimit is the longest edge and the most pixels of an image a model reads
// in full.
type imageLimit struct{ edge, pixels int }

// The image limits of Anthropic's models: the high-resolution ones read 2,576
// pixels on the long edge and 3.75 megapixels, the earlier ones 1,568 and
// about 1.15 megapixels. Measured on 2026-12-04 by counting the tokens of
// images of growing size: a count stops growing at a model's limit.
var (
	highResolution = imageLimit{edge: 2576, pixels: 3_750_000}
	lowResolution  = imageLimit{edge: 1568, pixels: 1_150_000}
)

// anthropicImages are the image limits of Anthropic's models by model ID.
var anthropicImages = map[string]imageLimit{
	"claude-haiku-4-5":          lowResolution,
	"claude-haiku-4-5-20251001": lowResolution,
	"claude-opus-4-6":           lowResolution,
	"claude-sonnet-4-6":         lowResolution,
	"claude-opus-4-7":           highResolution,
	"claude-opus-4-8":           highResolution,
	"claude-opus-5":             highResolution,
	"claude-sonnet-5":           highResolution,
	"claude-fable-5":            highResolution,
	"claude-fable-5-1":          highResolution,
	"claude-fable-5-2":          highResolution,
	"claude-opus-5-5":           highResolution,
	"claude-sonnet-5-5":         highResolution,
	"claude-haiku-5-5":          highResolution,
}

// anthropicBinding are Anthropic's models that refuse a reply's reasoning
// sent back under another system part, by model ID. Measured on 2026-12-07 by
// sending each model its own reasoning back under a changed system part: these
// 5 answered HTTP 400, and the other 9 of the catalog took it or wrote none.
var anthropicBinding = []string{
	"claude-fable-5-1",
	"claude-fable-5-2",
	"claude-haiku-5-5",
	"claude-opus-5-5",
	"claude-sonnet-5-5",
}

// anthropicMidSystem are Anthropic's models that take a system message in the
// middle of a conversation, by model ID. Each is named on the provider's page
// of such messages and took one on 2026-12-08, after a user message. Claude
// Sonnet 5 took one too and is left out, since the page says it has none; the
// 5 other models of the catalog answered HTTP 400.
var anthropicMidSystem = []string{
	"claude-fable-5",
	"claude-fable-5-1",
	"claude-fable-5-2",
	"claude-haiku-5-5",
	"claude-opus-4-8",
	"claude-opus-5",
	"claude-opus-5-5",
	"claude-sonnet-5-5",
}

// anthropicNotes are Anthropic's models that write notes for the person between
// their Tool calls, by model ID, as the provider's page of thinking named them
// on 2026-12-08. Claude Haiku 5.5 writes such notes as text and is not among
// them.
var anthropicNotes = []string{
	"claude-fable-5",
	"claude-fable-5-1",
	"claude-fable-5-2",
	"claude-opus-5-5",
	"claude-sonnet-5-5",
}

// How long the two providers keep a prompt cache, in minutes, as their pages
// of prompt caching said on 2026-12-08: Anthropic an hour when a request asks
// for it, and OpenAI half an hour by default from GPT-5.6 on.
const (
	anthropicCacheMinutes = 60
	openAICacheMinutes    = 30
)

// longWritePrice is the price of a write to Anthropic's one-hour cache, as a
// multiple of the input's. The source states the price of the 5-minute one.
const longWritePrice = 2

// withLongCache is p, Anthropic, with every model on the one-hour cache, at the
// price of a write to it.
func withLongCache(p Provider) Provider {
	for id, m := range p.Models {
		m.CacheMinutes = anthropicCacheMinutes
		if m.Rates != nil {
			rates := *m.Rates
			rates.CacheWrite = longWritePrice * rates.Input
			rates.Tiers = slices.Clone(rates.Tiers)
			for i := range rates.Tiers {
				rates.Tiers[i].CacheWrite = longWritePrice * rates.Tiers[i].Input
			}
			m.Rates = &rates
		}
		p.Models[id] = m
	}
	return p
}

// withOpenAICache is p, OpenAI, with the life of the cache of its models that
// are priced for cache writes, which are GPT-5.6 and later: the API takes the
// life of a cache in a request from those on.
func withOpenAICache(p Provider) Provider {
	for id, m := range p.Models {
		if m.Rates != nil && m.Rates.CacheWrite > 0 {
			m.CacheMinutes = openAICacheMinutes
			p.Models[id] = m
		}
	}
	return p
}

// withFact is p with state applied to the models ids names.
func withFact(p Provider, ids []string, state func(*Model)) Provider {
	for _, id := range ids {
		if m, ok := p.Models[id]; ok {
			state(&m)
			p.Models[id] = m
		}
	}
	return p
}

// withImageLimits is p with the image limits of the models limits names.
func withImageLimits(p Provider, limits map[string]imageLimit) Provider {
	for id, m := range p.Models {
		if limit, ok := limits[id]; ok {
			m.ImageEdgePixels, m.ImagePixels = limit.edge, limit.pixels
			p.Models[id] = m
		}
	}
	return p
}

// providerOf is the Provider of a source provider, and false when no wire
// fits it or none of its models is kept.
func providerOf(p devProvider) (Provider, bool) {
	wire, endpoint, ok := reach(providerWire(p.NPM), p.API, "")
	if !ok {
		return Provider{}, false
	}
	out := Provider{Name: p.Name, Env: p.Env, Wire: wire, Endpoint: endpoint, Models: map[string]Model{}}
	for id, m := range p.Models {
		if model, ok := modelOf(p, out, m); ok {
			out.Models[id] = model
		}
	}
	return out, len(out.Models) > 0
}

// modelOf is the Model of a source model of provider p, built as provider,
// and false when it is not kept.
func modelOf(p devProvider, provider Provider, m devModel) (Model, bool) {
	if !m.ToolCall || m.Status == statusDeprecated {
		return Model{}, false
	}
	out := Model{Name: m.Name, Window: m.Limit.Context, Output: m.Limit.Output, Released: m.Released,
		Rates: ratesOf(m.Cost), Efforts: effortsOf(m), Inputs: m.Modalities.Input}
	if m.Provider == nil {
		return out, true
	}
	wire, endpoint, ok := ownReach(p, m)
	if !ok {
		return Model{}, false
	}
	if wire != provider.Wire || endpoint != provider.Endpoint {
		out.Wire, out.Endpoint = wire, endpoint
	}
	return out, true
}

// effortsOf is the efforts a source model takes.
func effortsOf(m devModel) []string {
	var efforts []string
	for _, option := range m.Reasoning {
		if option.Type == optionEffort && len(option.Values) > 0 {
			efforts = option.Values
		}
	}
	return efforts
}

// ownReach is the wire and endpoint a source model of p names of its own,
// from its package, base URL and shape, and false when no wire fits them.
func ownReach(p devProvider, m devModel) (Wire, string, bool) {
	own := m.Provider
	wire, known := providerWire(p.NPM), true
	if own.NPM != "" {
		wire, known = modelWire(own.NPM)
	}
	if !known {
		return "", "", false
	}
	return reach(wire, orValue(own.API, p.API), own.Shape)
}

// providerWire is the wire of a provider's package: Anthropic's package is
// the Anthropic wire, OpenAI's the Responses wire, Google's the Gemini wire,
// and any other, with a base URL, Chat Completions.
func providerWire(npm string) Wire {
	switch npm {
	case npmAnthropic:
		return WireAnthropicMessages
	case npmOpenAI:
		return WireResponses
	case npmGoogle:
		return WireGemini
	default:
		return WireChatCompletions
	}
}

// modelWire is the wire of a model's own package, and false for a package
// none of the four wires is: a model's own package names its protocol.
func modelWire(npm string) (Wire, bool) {
	if npm == npmAnthropic || npm == npmOpenAI || npm == npmCompat || npm == npmGoogle {
		return providerWire(npm), true
	}
	return "", false
}

// reach is the endpoint of a wire at a base URL, with a shape picking the
// wire. The providers the source gives no URL for have their own; a base
// URL that needs a variable filled in is not reached.
func reach(wire Wire, api, shape string) (Wire, string, bool) {
	base := api
	switch {
	case base != "":
	case wire == WireAnthropicMessages:
		base = anthropicBase
	case wire == WireResponses:
		base = openAIBase
	case wire == WireGemini:
		base = googleBase
	}
	switch shape {
	case shapeResponses:
		wire = WireResponses
	case shapeCompletions:
		wire = WireChatCompletions
	}
	if base == "" || strings.Contains(base, "${") {
		return "", "", false
	}
	return wire, Endpoint(wire, base), true
}

// Endpoint is the complete URL of a wire at a base URL.
func Endpoint(wire Wire, base string) string {
	base = strings.TrimRight(base, "/")
	switch wire {
	case WireAnthropicMessages:
		return base + "/messages"
	case WireResponses:
		return base + "/responses"
	case WireGemini:
		return base + "/models"
	default:
		return base + "/chat/completions"
	}
}

// ratesOf is the Rates of the source's prices, nil when it names none. A
// tier takes the base price of a price it does not name.
func ratesOf(cost *devCost) *Rates {
	if cost == nil || cost.Input == nil || cost.Output == nil {
		return nil
	}
	rates := cost.over(Rates{})
	for _, t := range cost.Tiers {
		if t.Tier.Type != tierContext || t.Tier.Size <= 0 {
			continue
		}
		tier := t.over(rates)
		rates.Tiers = append(rates.Tiers, RateTier{
			AboveTokens: t.Tier.Size, Input: tier.Input, CacheRead: tier.CacheRead, CacheWrite: tier.CacheWrite, Output: tier.Output,
		})
	}
	return &rates
}

// over is base with every price r names put over it.
func (r devRates) over(base Rates) Rates {
	out := Rates{Input: base.Input, CacheRead: base.CacheRead, CacheWrite: base.CacheWrite, Output: base.Output}
	for _, p := range []struct {
		from *float64
		to   *float64
	}{{r.Input, &out.Input}, {r.Output, &out.Output}, {r.CacheRead, &out.CacheRead}, {r.CacheWrite, &out.CacheWrite}} {
		if p.from != nil {
			*p.to = *p.from
		}
	}
	return out
}
