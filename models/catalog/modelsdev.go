package catalog

import (
	"encoding/json"
	"fmt"
)

// SourceURL is the open catalog the facts come from.
const SourceURL = "https://models.dev/api.json"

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
