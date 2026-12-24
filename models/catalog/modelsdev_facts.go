package catalog

import (
	"cmp"
	"path"
	"slices"
	"strconv"
	"strings"
)

// withOwnFacts is c with the facts Gotato states itself, which the source
// does not, put over it. It changes the models of c in place.
//
// What a Claude model is holds at every provider that serves it on Anthropic's
// wire: the limits of its images, and whether its reasoning is bound to the
// prefix it was written under. What a provider offers holds at that provider
// alone: how long Anthropic and OpenAI keep a prompt cache, which of
// Anthropic's models take a system message in mid-conversation and write notes
// between their Tool calls, and the header OpenCode's providers take a
// conversation's cache key in.
func withOwnFacts(c Catalog) Catalog {
	for _, p := range c.Providers {
		stateClaudeFacts(p)
	}
	for _, id := range openCodeIDs {
		if p, ok := c.Providers[id]; ok {
			p.CacheKeyHeader = openCodeSession
			c.Providers[id] = p
		}
	}
	if anthropic, ok := c.Providers[anthropicID]; ok {
		anthropic = withFact(withLongCache(anthropic), anthropicMidSystem, func(m *Model) { m.MidSystem = true })
		c.Providers[anthropicID] = withFact(anthropic, anthropicNotes, func(m *Model) { m.ProgressNotes = true })
	}
	if openAI, ok := c.Providers[openAIID]; ok {
		openAI = withOpenAICache(openAI)
		for id, m := range openAI.Models {
			openAI.Models[id] = m.withImages(openAIImages[id])
		}
		c.Providers[openAIID] = openAI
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

// The two numbers of each image limit below, in pixels: the long edge, and the
// whole image.
const (
	originalDetailEdge   = 6000
	originalDetailPixels = 10_000_000
	highResolutionEdge   = 2576
	highResolutionPixels = 3_750_000
	lowResolutionEdge    = 1568
	lowResolutionPixels  = 1_150_000
)

// originalDetail is the image limit of OpenAI's models that read an image at
// its original detail: 6,000 pixels on the long edge and 10,000 squares of 32
// pixels, which is a little over 10 megapixels.
var originalDetail = imageLimit{edge: originalDetailEdge, pixels: originalDetailPixels}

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
// reasoning's binding it does not state.
const anthropicID = "anthropic"

// imageLimit is the longest edge and the most pixels of an image a model reads
// in full.
type imageLimit struct{ edge, pixels int }

// The image limits of Anthropic's models: the high-resolution ones read 2,576
// pixels on the long edge and 3.75 megapixels, the earlier ones 1,568 and
// about 1.15 megapixels. Measured on 2026-12-04 by counting the tokens of
// images of growing size: a count stops growing at a model's limit.
var (
	highResolution = imageLimit{edge: highResolutionEdge, pixels: highResolutionPixels}
	lowResolution  = imageLimit{edge: lowResolutionEdge, pixels: lowResolutionPixels}
)

// anthropicImages are the image limits of Anthropic's models by claudeName.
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

// bindsThinking reports whether a Claude model, by claudeName, refuses its
// reasoning under another prefix than it was written under: the ones after the
// first of the fifth generation. Each of these on the provider's page of the
// check is one, as read on 2026-12-24. So were the 5 in the catalog that
// answered HTTP 400 on 2026-12-07, where the 9 others took their reasoning back
// or wrote none.
func bindsThinking(name string) bool {
	const generation = 5
	major, minor := claudeVersion(name)
	return major > generation || major == generation && minor > 0
}

// claudeVersion is the version in a Claude model's name, such as 5 and 5 of
// claude-opus-5-5, or zeros. A day at its end is no part of it.
func claudeVersion(name string) (major, minor int) {
	var numbers []int
	for word := range strings.SplitSeq(name, "-") {
		if n, err := strconv.Atoi(word); err == nil && len(word) < len("20060102") {
			numbers = append(numbers, n)
		}
	}
	numbers = append(numbers, 0, 0)
	return numbers[0], numbers[1]
}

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

// stateClaudeFacts states the image limits and the binding of the Claude models
// that p serves on Anthropic's wire.
func stateClaudeFacts(p Provider) {
	for id, m := range p.Models {
		if cmp.Or(m.Wire, p.Wire) != WireAnthropicMessages {
			continue
		}
		name := claudeName(id)
		m.ThinkingBinding = m.ThinkingBinding || bindsThinking(name)
		p.Models[id] = m.withImages(anthropicImages[name])
	}
}

// claudeName is a model ID as Anthropic writes it. Other providers put the
// maker before it, and a dot in its version: anthropic/claude-opus-5.5.
func claudeName(id string) string { return strings.ReplaceAll(path.Base(id), ".", "-") }

// withImages is m with an image limit; the zero limit is not known and states
// nothing.
func (m Model) withImages(limit imageLimit) Model {
	m.ImageEdgePixels = cmp.Or(limit.edge, m.ImageEdgePixels)
	m.ImagePixels = cmp.Or(limit.pixels, m.ImagePixels)
	return m
}
