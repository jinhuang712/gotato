package window

import (
	"errors"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// A change the Daemon refuses does not stay on the page: the switch and the
// default go back to what holds, and the page says why.
func TestARefusedChangeOfAModelGoesBack(t *testing.T) {
	r, d := newModelsRig(t)
	d.locked(func() { d.refused = errors.New("models.json does not parse") })
	r.turn("Offer Opus 5.5")
	r.until("the page says why", func() bool { return r.shows("The model could not be changed") })
	if r.switchOf("Offer Opus 5.5").Checked || !r.shows("2 of 8") {
		t.Errorf("a refused switch shows as made: %q", r.tt.Texts())
	}
	if err := r.tt.Hover("Haiku 5.5"); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	r.click("Make default", func() bool { return r.shows("The default could not be changed") })
	if got := r.app.catalog.Peek().DefaultModel; got != "anthropic/claude-sonnet-5-5" {
		t.Errorf("after a refusal the default shows as %q", got)
	}
}

// The page follows the catalog: a refresh, and a change made elsewhere, show in
// the models it lists.
func TestTheModelsPageFollowsTheCatalog(t *testing.T) {
	r, d := newModelsRig(t)
	add := func(name string) {
		d.locked(func() {
			d.models["deepseek"] = append(slices.Clone(d.models["deepseek"]), contract.ShownModel{ID: "deepseek/" + name, Name: name})
		})
	}
	add("DeepSeek Next")
	r.click("More", func() bool { return true })
	r.tt.Key(0, ui.KeyR)
	r.tt.Frame()
	r.until("the refresh brings the model", func() bool { return r.shows("DeepSeek Next") })
	add("DeepSeek Later")
	r.app.noticed(contract.Notice{Kind: contract.NoticeCatalog})
	r.until("the notice brings the model", func() bool { return r.shows("DeepSeek Later") })
}
