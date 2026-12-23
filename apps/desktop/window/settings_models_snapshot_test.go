package window

import (
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The height of the pictures of the Models page, which shows all of it.
const modelsSnapHeight = 1240

// modelsApp is the sample App with Settings open on the Models page, its
// providers listed, the models of the connected ones held, their sizes
// read, and set called on the page's state.
func modelsApp(set func(v *modelsView)) *App {
	a := settingsApp(pageModels, new([]string), new([]string))
	a.catalog.learn(func(c contract.Catalog) contract.Catalog {
		c.Providers = sampleProviders()
		c.DefaultModel = "anthropic/claude-sonnet-5-5"
		return c
	})
	a.sizes.ceilings.hear(sampleSizes())
	set(a.models)
	return a
}

// sampleHeld holds the models of the sample's connected providers.
func sampleHeld(v *modelsView) {
	providers := sampleProviders()
	v.give(contract.ProviderModels{Provider: providers[0], Models: sampleProviderModels()},
		contract.ProviderModels{Provider: providers[1], Models: deepSeekModels()})
}

// The page at rest, and with its parts at work: OpenAI's key being added,
// a search of the catalog, and a problem with a key.
func TestSnapshotModelsPage(t *testing.T) {
	for name, set := range map[string]func(v *modelsView){
		"models-page": func(*modelsView) {},
		"models-key": func(v *modelsView) {
			v.keyOpen.Set("openai")
			v.keyDraft.Set("sk-made-up-1234")
		},
		"models-find": func(v *modelsView) {
			v.providerSearch.open.Set(true)
			v.providerSearch.text.Set("m")
		},
		"models-problem": func(v *modelsView) {
			v.problemAt.Set("openrouter")
			v.form.problem.Set("The key could not be saved: the key file is read-only")
			v.modelSearch.open.Set(true)
			v.modelSearch.text.Set("opus")
		},
	} {
		a := modelsApp(func(v *modelsView) {
			sampleHeld(v)
			set(v)
		})
		snap(t, name, snapWidth, modelsSnapHeight, a.View)
	}
}
