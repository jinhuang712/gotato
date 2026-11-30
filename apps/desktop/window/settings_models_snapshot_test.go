package window

import (
	"testing"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
)

// modelsApp is the sample App with Settings open on the Models page, its
// providers listed and view set as the page's state.
func modelsApp(view modelsView) *App {
	a := settingsApp(pageModels, new([]string), new([]string))
	a.loaded = true
	a.catalog.Providers = sampleProviders()
	a.models = view
	return a
}

// anthropicOpen is the Models page with the connected Anthropic open.
func anthropicOpen() modelsView {
	return modelsView{selected: "anthropic", detail: contract.ProviderModels{
		Provider: sampleProviders()[0], Models: sampleProviderModels(), DefaultModel: "anthropic/claude-sonnet-5-5",
	}}
}

func TestSnapshotModelsConnected(t *testing.T) {
	snap(t, "models-connected", snapWidth, snapHeight, modelsApp(anthropicOpen()).View)
}

func TestSnapshotModelsKeyField(t *testing.T) {
	openrouter := sampleProviders()[2]
	a := modelsApp(modelsView{selected: openrouter.ID, keyOpen: true, keyDraft: "sk-made-up-1234",
		detail: contract.ProviderModels{Provider: openrouter, Models: []contract.ShownModel{
			{ID: "openrouter/auto", Name: "Auto"}, {ID: "openrouter/deepseek-v4", Name: "DeepSeek V4", WindowTokens: 128_000,
				Rates: &contract.Rates{Input: 0.27, Output: 1.1}},
		}}})
	snap(t, "models-key", snapWidth, snapHeight, a.View)
}

func TestSnapshotModelsAddSearch(t *testing.T) {
	snap(t, "models-add", snapWidth, snapHeight, modelsApp(modelsView{adding: true, find: "m"}).View)
}

func TestSnapshotModelsAddOwn(t *testing.T) {
	a := modelsApp(modelsView{adding: true, own: ownProvider{name: "My gateway", wire: 0,
		endpoint: "https://gw.example.com/v1/chat/completions", variable: "MY_GATEWAY_KEY", models: "gw-small, gw-large"}})
	a.models.problem = "The provider could not be added: the endpoint is not a web address"
	snap(t, "models-own", snapWidth, snapHeight, a.View)
}
