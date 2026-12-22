package client

import (
	"context"
	"net/http"
	"net/url"

	"github.com/jinhuang712/gotato/harness/contract"
)

// RefreshCatalog fetches the catalog of providers and models again, and
// returns what a new Run in workspace would be built from.
func (c *Client) RefreshCatalog(ctx context.Context, workspace string) (contract.Catalog, error) {
	path := contract.RouteRefreshCatalog
	if workspace != "" {
		path += "?" + url.Values{"workspace": {workspace}}.Encode()
	}
	var out contract.Catalog
	err := c.call(ctx, http.MethodPost, path, nil, &out)
	return out, err
}

// Provider returns a provider, every model it has and which are shown.
func (c *Client) Provider(ctx context.Context, id string) (contract.ProviderModels, error) {
	var out contract.ProviderModels
	err := c.call(ctx, http.MethodGet, pathOf(contract.RouteProvider, id), nil, &out)
	return out, err
}

// AddProvider names a provider in the person's models file: the catalog's
// one of an ID, or one of the person's own.
func (c *Client) AddProvider(ctx context.Context, p contract.NewProvider) (contract.ProviderInfo, error) {
	var out contract.ProviderInfo
	err := c.call(ctx, http.MethodPost, contract.RouteProviders, p, &out)
	return out, err
}

// SetKey writes the key of a provider to the person's key file.
func (c *Client) SetKey(ctx context.Context, provider, value string) error {
	return c.call(ctx, http.MethodPost, pathOf(contract.RouteProviderKey, provider), contract.SetKey{Value: value}, nil)
}

// RemoveKey removes the key of a provider from the person's key file.
func (c *Client) RemoveKey(ctx context.Context, provider string) error {
	return c.call(ctx, http.MethodDelete, pathOf(contract.RouteProviderKey, provider), nil, nil)
}

// SignIn starts a sign-in to a provider, which only
// contract.ProviderChatGPT has, and returns its URL, which the person opens
// in their browser. The Daemon finishes it in the background; SignInState
// reports how it stands.
func (c *Client) SignIn(ctx context.Context, provider string) (contract.SignIn, error) {
	var out contract.SignIn
	err := c.call(ctx, http.MethodPost, pathOf(contract.RouteProviderSignIn, provider), nil, &out)
	return out, err
}

// SignInState returns the last sign-in to a provider: pending, connected or
// failed.
func (c *Client) SignInState(ctx context.Context, provider string) (contract.SignIn, error) {
	var out contract.SignIn
	err := c.call(ctx, http.MethodGet, pathOf(contract.RouteProviderSignIn, provider), nil, &out)
	return out, err
}

// ShowModel shows a model in the composer, or stops showing it.
func (c *Client) ShowModel(ctx context.Context, m contract.ShowModel) error {
	return c.call(ctx, http.MethodPost, contract.RouteShowModel, m, nil)
}

// Scenarios returns the kinds of work a Session is spawned for, and what each
// presets.
func (c *Client) Scenarios(ctx context.Context) (contract.ScenarioList, error) {
	var out contract.ScenarioList
	err := c.call(ctx, http.MethodGet, contract.RouteScenarios, nil, &out)
	return out, err
}

// SetScenario puts a scenario in place of the person's of its name, and takes
// that away when it states nothing.
func (c *Client) SetScenario(ctx context.Context, s contract.NamedScenario) error {
	return c.call(ctx, http.MethodPost, contract.RouteScenarios, s, nil)
}

// SoftCeilings returns the sizes past which conversations are compacted, by
// model.
func (c *Client) SoftCeilings(ctx context.Context) (contract.SoftCeilings, error) {
	var out contract.SoftCeilings
	err := c.call(ctx, http.MethodGet, contract.RouteSoftCeilings, nil, &out)
	return out, err
}

// SuggestSoftCeilings is SoftCeilings with the sizes that would have served
// the person better.
func (c *Client) SuggestSoftCeilings(ctx context.Context) (contract.SoftCeilings, error) {
	var out contract.SoftCeilings
	err := c.call(ctx, http.MethodGet, contract.RouteSoftCeilings+"?suggest=true", nil, &out)
	return out, err
}

// SetSoftCeiling states the size past which the conversations of a model are
// compacted.
func (c *Client) SetSoftCeiling(ctx context.Context, s contract.SetSoftCeiling) error {
	return c.call(ctx, http.MethodPost, contract.RouteSoftCeilings, s, nil)
}

// SetDefault makes a model the default of a new conversation.
func (c *Client) SetDefault(ctx context.Context, model string) error {
	return c.call(ctx, http.MethodPost, contract.RouteDefaultModel, contract.SetDefault{Model: model}, nil)
}
