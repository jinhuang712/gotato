package window

import (
	"context"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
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

// ratesOf returns what finds the prices of the model a request was sent to, nil
// while they are not known. It looks each model up once, for a ledger of many
// requests to few models.
func (c modelCatalog) ratesOf() func(timeline.TurnUsage) *contract.Rates {
	found := map[string]*contract.Rates{}
	return func(t timeline.TurnUsage) *contract.Rates {
		rates, ok := found[t.ModelID()]
		if !ok {
			info, _ := c.info(t.ModelID())
			rates = info.Rates
			found[t.ModelID()] = rates
		}
		return rates
	}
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
