package window

import (
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// modelsApp is the sample App with Settings open on the Models page, its
// providers listed and set called on the page's state.
func modelsApp(set func(v modelsView)) *App {
	a := settingsApp(pageModels, new([]string), new([]string))
	a.loaded.Set(true)
	a.catalog.Update(func(c contract.Catalog) contract.Catalog {
		c.Providers = sampleProviders()
		return c
	})
	set(a.models)
	return a
}

// anthropicOpen sets the Models page to the connected Anthropic open.
func anthropicOpen(v modelsView) {
	v.selected.Set("anthropic")
	v.detail.Set(contract.ProviderModels{
		Provider: sampleProviders()[0], Models: sampleProviderModels(), DefaultModel: "anthropic/claude-sonnet-5-5",
	})
}

func TestSnapshotModelsConnected(t *testing.T) {
	snap(t, "models-connected", snapWidth, snapHeight, modelsApp(anthropicOpen).View)
}

func TestSnapshotModelsKeyField(t *testing.T) {
	openrouter := sampleProviders()[2]
	a := modelsApp(func(v modelsView) {
		v.selected.Set(openrouter.ID)
		v.keyOpen.Set(true)
		v.keyDraft.Set("sk-made-up-1234")
		v.detail.Set(contract.ProviderModels{Provider: openrouter, Models: []contract.ShownModel{
			{ID: "openrouter/auto", Name: "Auto"}, {ID: "openrouter/deepseek-v4", Name: "DeepSeek V4", WindowTokens: 128_000,
				Rates: &contract.Rates{Input: 0.27, Output: 1.1}},
		}})
	})
	snap(t, "models-key", snapWidth, snapHeight, a.View)
}

func TestSnapshotModelsAddSearch(t *testing.T) {
	a := modelsApp(func(v modelsView) {
		v.adding.Set(true)
		v.find.Set("m")
	})
	snap(t, "models-add", snapWidth, snapHeight, a.View)
}

func TestSnapshotModelsAddOwn(t *testing.T) {
	a := modelsApp(func(v modelsView) {
		v.adding.Set(true)
		v.own.name.Set("My gateway")
		v.own.wire.Set(0)
		v.own.endpoint.Set("https://gw.example.com/v1/chat/completions")
		v.own.variable.Set("MY_GATEWAY_KEY")
		v.own.models.Set("gw-small, gw-large")
		v.problem.Set("The provider could not be added: the endpoint is not a web address")
	})
	snap(t, "models-own", snapWidth, snapHeight, a.View)
}
