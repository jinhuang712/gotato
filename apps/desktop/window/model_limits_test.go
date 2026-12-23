package window

import (
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// A conversation made before IDs named providers names its model without one,
// and that model has a window and a size as it has a name.
func TestAModelNamedWithoutItsProviderHasItsLimits(t *testing.T) {
	a := sampleApp()
	setCatalogModels(a, func([]contract.ModelInfo) []contract.ModelInfo {
		return []contract.ModelInfo{{ID: "p/alpha", WindowTokens: 200_000}}
	})
	a.sizes.ceilings.hear(contract.SoftCeilings{Models: []contract.SoftCeiling{{Model: "p/alpha", Tokens: 96_000, HardTokens: 167_000}}})
	a.picker.pickedModel.Set("alpha")
	if got := a.picker.windowTokens(); got != 200_000 {
		t.Errorf("the window is %d, want 200000", got)
	}
	page := a.newContextPage(newConversation("s1", func() {}), "")
	if got, want := page.limitsNow(), (contextLimits{window: 200_000, soft: 96_000, hard: 167_000, known: true}); got != want {
		t.Errorf("the limits are %+v, want %+v", got, want)
	}
}
