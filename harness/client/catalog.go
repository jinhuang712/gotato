package client

import (
	"context"
	"net/http"

	"github.com/jinhuang712/gotato/harness/contract"
)

// Catalog returns what a new Run in workspace would be built from.
func (c *Client) Catalog(ctx context.Context, workspace string) (contract.Catalog, error) {
	return c.ask[contract.Catalog](ctx, http.MethodGet, withQuery(contract.RouteCatalog, given("workspace", workspace)), nil)
}

// RefreshCatalog fetches the catalog of providers and models again, and
// returns what a new Run in workspace would be built from.
func (c *Client) RefreshCatalog(ctx context.Context, workspace string) (contract.Catalog, error) {
	return c.ask[contract.Catalog](ctx, http.MethodPost, withQuery(contract.RouteRefreshCatalog, given("workspace", workspace)), nil)
}

// Provider returns a provider, every model it has and which are shown.
func (c *Client) Provider(ctx context.Context, id string) (contract.ProviderModels, error) {
	return c.ask[contract.ProviderModels](ctx, http.MethodGet, pathOf(contract.RouteProvider, id), nil)
}

// AddProvider names a provider in the person's models file: the catalog's
// one of an ID, or one of the person's own.
func (c *Client) AddProvider(ctx context.Context, p contract.NewProvider) (contract.ProviderInfo, error) {
	return c.ask[contract.ProviderInfo](ctx, http.MethodPost, contract.RouteProviders, p)
}

// SetKey writes the key of a provider to the person's key file.
func (c *Client) SetKey(ctx context.Context, provider, value string) error {
	return c.call(ctx, http.MethodPost, pathOf(contract.RouteProviderKey, provider), contract.SetKey{Value: value})
}

// RemoveKey removes the key of a provider from the person's key file.
func (c *Client) RemoveKey(ctx context.Context, provider string) error {
	return c.call(ctx, http.MethodDelete, pathOf(contract.RouteProviderKey, provider), nil)
}

// SignIn starts a sign-in to a provider, which only
// contract.ProviderChatGPT has, and returns its URL, which the person opens
// in their browser. The Daemon finishes it in the background; SignInState
// reports how it stands.
func (c *Client) SignIn(ctx context.Context, provider string) (contract.SignIn, error) {
	return c.ask[contract.SignIn](ctx, http.MethodPost, pathOf(contract.RouteProviderSignIn, provider), nil)
}

// SignInState returns the last sign-in to a provider: pending, connected or
// failed.
func (c *Client) SignInState(ctx context.Context, provider string) (contract.SignIn, error) {
	return c.ask[contract.SignIn](ctx, http.MethodGet, pathOf(contract.RouteProviderSignIn, provider), nil)
}

// ShowModel shows a model in the composer, or stops showing it.
func (c *Client) ShowModel(ctx context.Context, m contract.ShowModel) error {
	return c.call(ctx, http.MethodPost, contract.RouteShowModel, m)
}

// SetDefault makes a model the default of a new conversation.
func (c *Client) SetDefault(ctx context.Context, model string) error {
	return c.call(ctx, http.MethodPost, contract.RouteDefaultModel, contract.SetDefault{Model: model})
}

// SoftCeilings returns the sizes past which conversations are compacted, by
// model.
func (c *Client) SoftCeilings(ctx context.Context) (contract.SoftCeilings, error) {
	return c.ask[contract.SoftCeilings](ctx, http.MethodGet, contract.RouteSoftCeilings, nil)
}

// SuggestSoftCeilings is SoftCeilings with the sizes that would have served
// the person better.
func (c *Client) SuggestSoftCeilings(ctx context.Context) (contract.SoftCeilings, error) {
	return c.ask[contract.SoftCeilings](ctx, http.MethodGet, withQuery(contract.RouteSoftCeilings, given("suggest", "true")), nil)
}

// SetSoftCeiling states the size past which the conversations of a model are
// compacted.
func (c *Client) SetSoftCeiling(ctx context.Context, s contract.SetSoftCeiling) error {
	return c.call(ctx, http.MethodPost, contract.RouteSoftCeilings, s)
}

// Scenarios returns the kinds of work a Session is spawned for, and what each
// presets.
func (c *Client) Scenarios(ctx context.Context) (contract.ScenarioList, error) {
	return c.ask[contract.ScenarioList](ctx, http.MethodGet, contract.RouteScenarios, nil)
}

// SetScenario puts a scenario in place of the person's of its name, and takes
// that away when it states nothing.
func (c *Client) SetScenario(ctx context.Context, s contract.NamedScenario) error {
	return c.call(ctx, http.MethodPost, contract.RouteScenarios, s)
}
