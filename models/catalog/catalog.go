// Package catalog holds the facts of the model providers and of their models:
// how each provider is reached, which variables hold its key, and each
// model's window, efforts and rates. The facts come from the open catalog at
// SourceURL; a trimmed copy is embedded in the program, and Store keeps a
// fresher one when the person asks for it.
package catalog

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"sync"
)

// Wire is the protocol a provider is spoken to in, one of the runtime's model
// wires.
type Wire string

// The wires a provider can be spoken to in.
const (
	// WireAnthropicMessages is the Anthropic Messages API.
	WireAnthropicMessages Wire = "anthropic-messages"
	// WireResponses is the OpenAI Responses API.
	WireResponses Wire = "openai-responses"
	// WireChatCompletions is the OpenAI Chat Completions API, which most
	// compatible servers speak.
	WireChatCompletions Wire = "openai-chat-completions"
	// WireGemini is the Google Gemini REST API.
	WireGemini Wire = "google-gemini"
)

// Known reports whether w is one of the wires a model can be built on.
func (w Wire) Known() bool {
	return w == WireAnthropicMessages || w == WireResponses || w == WireChatCompletions || w == WireGemini
}

// Catalog is every provider a model can be reached through, by provider ID.
type Catalog struct {
	Providers map[string]Provider `json:"providers"`
}

// Provider is one provider: its name, the variables that hold its key, its
// wire and its endpoint, and its models by model ID.
type Provider struct {
	Name string `json:"name,omitempty"`
	// Env are the names of the environment variables that hold the key, the
	// one to set first.
	Env  []string `json:"env,omitempty"`
	Wire Wire     `json:"wire,omitempty"`
	// Endpoint is the complete URL requests are posted to.
	Endpoint string `json:"endpoint,omitempty"`
	// CacheKeyHeader names the HTTP header that carries a Session's cache key
	// (models.ModelRequest.CacheKey), one for each conversation, for a
	// provider that routes a conversation and its prompt cache by one.
	CacheKeyHeader string           `json:"cache_key_header,omitempty"`
	Models         map[string]Model `json:"models,omitempty"`
}

// Model is one model of a provider.
type Model struct {
	Name string `json:"name,omitempty"`
	// Window is the context window, and Output the most a reply holds, in
	// tokens. Zero is not known.
	Window int `json:"window,omitempty"`
	Output int `json:"output,omitempty"`
	// Efforts are the efforts the model takes, least first. None is a model
	// that takes no effort.
	Efforts []string `json:"efforts,omitempty"`
	// Rates are the model's prices. Nil is not known.
	Rates *Rates `json:"rates,omitempty"`
	// Wire and Endpoint are the model's own, when they differ from its
	// provider's.
	Wire     Wire   `json:"wire,omitempty"`
	Endpoint string `json:"endpoint,omitempty"`
	// Released is the day the model came out, as YYYY-MM-DD, which orders
	// the newest first.
	Released string `json:"released,omitempty"`
	// Inputs are the kinds of input the model takes, such as "text" and
	// InputImage. Nil is not known, which takes text alone.
	Inputs []string `json:"inputs,omitempty"`
	// ImageEdgePixels and ImagePixels are the longest edge and the most
	// pixels of an image the model reads in full; it shrinks a larger one
	// itself. Zero is not known.
	ImageEdgePixels int `json:"image_edge_pixels,omitempty"`
	ImagePixels     int `json:"image_pixels,omitempty"`
	// ThinkingBinding is set when the provider refuses a reply's reasoning
	// that comes back under another prefix than it was written under
	// (models.ModelFacts.ThinkingBinding). Unset is not known, which asks the
	// provider for nothing.
	ThinkingBinding bool `json:"thinking_binding,omitempty"`
	// MidSystem is set when the model takes a system message in the middle
	// of a conversation (models.ModelFacts.MidSystem). Unset is not known,
	// which sends a notice as text in a user turn.
	MidSystem bool `json:"mid_system,omitempty"`
	// ProgressNotes is set when the model writes notes for the person between
	// its Tool calls, which its provider sends only when asked
	// (models.ModelFacts.ProgressNotes). Unset is not known, which asks for
	// none.
	ProgressNotes bool `json:"progress_notes,omitempty"`
	// CacheMinutes is how long the provider keeps the prompt cache a request
	// asks for (models.ModelFacts.CacheRetention), and Rates.CacheWrite is the
	// price of a write to that cache. Zero is not known.
	CacheMinutes int `json:"cache_minutes,omitempty"`
}

// InputImage is the kind of input of a model that takes images.
const InputImage = "image"

// TakesImages reports whether the model takes images.
func (m Model) TakesImages() bool { return slices.Contains(m.Inputs, InputImage) }

// Rates are the prices of a model, in US dollars per million tokens: input
// sent fresh, input read from the prompt cache, input written to it, and
// output. A request whose prompt is larger than a tier's AboveTokens is
// priced at that tier's rates.
type Rates struct {
	Input      float64    `json:"input"`
	CacheRead  float64    `json:"cache_read"`
	CacheWrite float64    `json:"cache_write"`
	Output     float64    `json:"output"`
	Tiers      []RateTier `json:"tiers,omitempty"`
}

// RateTier is the prices of a request whose prompt is larger than
// AboveTokens.
type RateTier struct {
	AboveTokens int     `json:"above_tokens"`
	Input       float64 `json:"input"`
	CacheRead   float64 `json:"cache_read"`
	CacheWrite  float64 `json:"cache_write"`
	Output      float64 `json:"output"`
}

// Over returns p with every fact o states put over it. A model o names is
// put over p's model of that ID, or added.
func (p Provider) Over(o Provider) Provider {
	out := p
	out.Name = orValue(o.Name, p.Name)
	out.Wire = Wire(orValue(string(o.Wire), string(p.Wire)))
	out.Endpoint = orValue(o.Endpoint, p.Endpoint)
	out.CacheKeyHeader = orValue(o.CacheKeyHeader, p.CacheKeyHeader)
	if len(o.Env) > 0 {
		out.Env = append(append([]string(nil), o.Env...), p.Env...)
	}
	out.Models = maps.Clone(p.Models)
	if out.Models == nil {
		out.Models = map[string]Model{}
	}
	for id, m := range o.Models {
		out.Models[id] = out.Models[id].Over(m)
	}
	return out
}

// Over returns m with every fact o states put over it.
func (m Model) Over(o Model) Model {
	out := m
	out.Name = orValue(o.Name, m.Name)
	out.Wire = Wire(orValue(string(o.Wire), string(m.Wire)))
	out.Endpoint = orValue(o.Endpoint, m.Endpoint)
	out.Released = orValue(o.Released, m.Released)
	if o.Window > 0 {
		out.Window = o.Window
	}
	if o.Output > 0 {
		out.Output = o.Output
	}
	if o.Efforts != nil {
		out.Efforts = o.Efforts
	}
	if o.Rates != nil {
		out.Rates = o.Rates
	}
	if o.Inputs != nil {
		out.Inputs = o.Inputs
	}
	if o.ImageEdgePixels > 0 {
		out.ImageEdgePixels = o.ImageEdgePixels
	}
	if o.ImagePixels > 0 {
		out.ImagePixels = o.ImagePixels
	}
	if o.CacheMinutes > 0 {
		out.CacheMinutes = o.CacheMinutes
	}
	out.ThinkingBinding = m.ThinkingBinding || o.ThinkingBinding
	out.MidSystem = m.MidSystem || o.MidSystem
	out.ProgressNotes = m.ProgressNotes || o.ProgressNotes
	return out
}

// orValue is value, or fallback when value is empty.
func orValue(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

// Parse reads a Catalog in its own form, as Store keeps it.
func Parse(raw []byte) (Catalog, error) {
	var c Catalog
	if err := json.Unmarshal(raw, &c); err != nil {
		return Catalog{}, fmt.Errorf("catalog: parse: %w", err)
	}
	if c.Providers == nil {
		c.Providers = map[string]Provider{}
	}
	return c, nil
}

// SnapshotFile is the name of the trimmed catalog the program carries,
// gzipped, as scripts/desktop-catalog.sh writes it.
const SnapshotFile = "snapshot.json.gz"

// snapshot is the trimmed catalog the program carries.
//
//go:embed snapshot.json.gz
var snapshot []byte

// embedded is the snapshot, parsed once.
var embedded = sync.OnceValues(func() (Catalog, error) {
	reader, err := gzip.NewReader(bytes.NewReader(snapshot))
	if err != nil {
		return Catalog{}, fmt.Errorf("catalog: read the snapshot: %w", err)
	}
	raw, err := io.ReadAll(reader)
	if err != nil {
		return Catalog{}, fmt.Errorf("catalog: read the snapshot: %w", err)
	}
	c, err := Parse(raw)
	if err != nil {
		return Catalog{}, err
	}
	return withOwnFacts(c), nil
})

// scanEmbedded is the catalog the program carries, with the models of only
// the providers want names.
func scanEmbedded(want map[string]bool) Catalog {
	reader, err := gzip.NewReader(bytes.NewReader(snapshot))
	if err == nil {
		var c Catalog
		if c, err = scan(reader, want); err == nil {
			return withOwnFacts(c)
		}
	}
	// [IMPORTANT] the snapshot is written by our own program and checked by a test; a broken one is a build mistake.
	panic(fmt.Errorf("catalog: read the snapshot: %w", err))
}

// Source gives a catalog with the models of the providers keep accepts. It
// may give the models of others too.
type Source interface {
	Lean(keep func(id string, p Provider) bool) (Catalog, error)
}

// Lean is c itself: a catalog in memory holds every model already.
func (c Catalog) Lean(func(id string, p Provider) bool) (Catalog, error) { return c, nil }

// Embedded is the catalog the program carries. Its maps are shared: a caller
// copies what it changes.
func Embedded() Catalog {
	c, err := embedded()
	if err != nil {
		// [IMPORTANT] the snapshot is written by our own program and checked by a test; a broken one is a build mistake.
		panic(err)
	}
	return c
}
