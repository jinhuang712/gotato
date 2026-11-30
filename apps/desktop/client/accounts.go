package client

import (
	"context"
	"net/http"
	"net/url"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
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

// ShowModel shows a model in the composer, or stops showing it.
func (c *Client) ShowModel(ctx context.Context, m contract.ShowModel) error {
	return c.call(ctx, http.MethodPost, contract.RouteShowModel, m, nil)
}

// SetDefault makes a model the default of a new conversation.
func (c *Client) SetDefault(ctx context.Context, model string) error {
	return c.call(ctx, http.MethodPost, contract.RouteDefaultModel, contract.SetDefault{Model: model}, nil)
}
