package window

import (
	"context"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// modelCatalog is what a new Run would be built from, as the Daemon last said: the
// providers with their models, and whether a key is set.
type modelCatalog struct{ *mirror[contract.Catalog] }

// newModelCatalog returns the catalog of the folder that workspace names as it is
// asked for. answered follows each answer.
func newModelCatalog(d *daemon, workspace *ui.Signal[string], answered func(err error)) modelCatalog {
	return modelCatalog{newMirror(d, func() daemonCall[contract.Catalog] {
		dir := workspace.Peek()
		return func(daemon Backend, ctx context.Context) (contract.Catalog, error) { return daemon.Catalog(ctx, dir) }
	}, answered)}
}

// name is the name a model shows under: the catalog's, else its ID at
// its provider.
func (c modelCatalog) name(id string) string {
	if m, ok := c.info(id); ok && m.Name != "" {
		return m.Name
	}
	if _, name, ok := strings.Cut(id, modelSeparator); ok {
		return name
	}
	return id
}

// info is the catalog's entry of a model: of its whole ID, or of an ID
// with no provider, as a conversation made before IDs named providers keeps
// it, the first model of that name. A binding that calls it follows the
// catalog.
func (c modelCatalog) info(id string) (contract.ModelInfo, bool) {
	models := c.Get().Models
	for _, exact := range []bool{true, false} {
		for _, m := range models {
			_, name, _ := strings.Cut(m.ID, modelSeparator)
			if m.ID == id || (!exact && id != "" && name == id) {
				return m, true
			}
		}
	}
	return contract.ModelInfo{}, false
}

// named finds the catalog's model a reply names that passes want: the
// entry of that ID or of that name at its provider, else of the name the
// model's own starts with, as a provider may add a date.
func (c modelCatalog) named(model string, want func(contract.ModelInfo) bool) (contract.ModelInfo, bool) {
	for _, names := range []func(id, model string) bool{namesExactly, namesByPrefix} {
		for _, m := range c.Get().Models {
			if want(m) && names(m.ID, model) {
				return m, true
			}
		}
	}
	return contract.ModelInfo{}, false
}

// ratesOf finds the rates of the model a reply names.
func (u *usage) ratesOf(model string) (contract.Rates, bool) {
	m, ok := u.catalog.named(model, func(m contract.ModelInfo) bool { return m.Rates != nil })
	if !ok {
		return contract.Rates{}, false
	}
	return *m.Rates, true
}

// namesExactly reports whether a reply's model is the catalog's model id:
// its whole ID or its name at its provider.
func namesExactly(id, model string) bool {
	_, name, _ := strings.Cut(id, modelSeparator)
	return id == model || name == model
}

// namesByPrefix reports whether a reply's model starts with the name of
// the catalog's model id at its provider.
func namesByPrefix(id, model string) bool {
	_, name, _ := strings.Cut(id, modelSeparator)
	return model != "" && name != "" && strings.HasPrefix(model, name)
}

// chatGPT is the catalog's entry of the ChatGPT plan. A binding that calls
// it follows the catalog.
func (c modelCatalog) chatGPT() contract.ProviderInfo {
	providers := c.Get().Providers
	i := slices.IndexFunc(providers, func(p contract.ProviderInfo) bool { return p.ID == contract.ProviderChatGPT })
	if i < 0 {
		return contract.ProviderInfo{ID: contract.ProviderChatGPT}
	}
	return providers[i]
}
