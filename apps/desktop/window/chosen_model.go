package window

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// modelPicker is the choice of the model and the effort of the next Run, and
// the menus of the composer that change it.
type modelPicker struct {
	kit

	convs   *conversations
	catalog modelCatalog
	popups  *popups

	// pickedModel and pickedEffort are what the person chose for the next
	// Run; modelOpen and effortOpen say whether the menu of the models and
	// that of the efforts show.
	pickedModel  *ui.Signal[string]
	pickedEffort *ui.Signal[string]
	modelOpen    *ui.Signal[bool]
	effortOpen   *ui.Signal[bool]
}

func newModelPicker(k kit, convs *conversations, catalog modelCatalog, over *popups) modelPicker {
	return modelPicker{
		kit: k, convs: convs, catalog: catalog, popups: over,
		pickedModel:  ui.NewSignal(""),
		pickedEffort: ui.NewSignal(""),
		modelOpen:    ui.NewSignal(false),
		effortOpen:   ui.NewSignal(false),
	}
}

// forget lets go of what the person chose, as another conversation opens.
func (p *modelPicker) forget() {
	p.pickedModel.Set("")
	p.pickedEffort.Set("")
}

// model is the model the next Run uses: the one picked here, else the one
// the conversation used last, else the Daemon's default.
func (p *modelPicker) model() string {
	if picked := p.pickedModel.Get(); picked != "" {
		return picked
	}
	if s, ok := p.convs.session(p.convs.selected.Get()); ok && s.Model != "" {
		return s.Model
	}
	return p.catalog.Get().DefaultModel
}

// effort is the effort the next Run uses, chosen as model is, among the
// efforts the model takes: none when it takes none.
func (p *modelPicker) effort() string {
	want := p.catalog.Get().DefaultEffort
	if picked := p.pickedEffort.Get(); picked != "" {
		want = picked
	} else if s, ok := p.convs.session(p.convs.selected.Get()); ok && s.Effort != "" {
		want = s.Effort
	}
	return effortAmong(p.modelEfforts(), want)
}

// modelEfforts are the efforts the model of the next Run takes.
func (p *modelPicker) modelEfforts() []string {
	m, _ := p.catalog.info(p.model())
	return m.Efforts
}

// preferredEffort is the effort a model is given when the one wanted is not
// one it takes.
const preferredEffort = "high"

// effortAmong is want when efforts holds it, else high, else the least, and
// none when there are none.
func effortAmong(efforts []string, want string) string {
	switch {
	case len(efforts) == 0:
		return ""
	case slices.Contains(efforts, want):
		return want
	case slices.Contains(efforts, preferredEffort):
		return preferredEffort
	default:
		return efforts[0]
	}
}

// modelLabel names the model of the next Run and its provider, as the person
// reads them; the provider is empty when the catalog does not know it.
func (p *modelPicker) modelLabel() modelLabel {
	if p.model() == "" {
		return modelLabel{name: "No model"}
	}
	m, _ := p.catalog.info(p.model())
	return modelLabel{m.Provider, p.catalog.name(p.model())}
}

// modelLabel is a model and its provider, in the words of the catalog.
type modelLabel struct{ provider, name string }

// modelTip keeps the provider and plan available when the footer narrows.
func (p *modelPicker) modelTip() string {
	label := p.modelLabel()
	if p.onPlan() {
		return label.name + " · " + lineOnPlan
	}
	if label.provider != "" {
		return label.provider + " / " + label.name
	}
	return label.name
}

// windowTokens is the size of the context window of the model in use, or 0
// when the catalog does not say. A binding that calls it follows the
// catalog and the model.
func (p *modelPicker) windowTokens() int {
	m, _ := p.catalog.info(p.model())
	return m.WindowTokens
}

// onPlan reports whether the model of the next Run is one of the person's
// ChatGPT plan, and the plan is connected.
func (p *modelPicker) onPlan() bool {
	return providerIn(p.model()) == contract.ProviderChatGPT && p.catalog.chatGPT().Connected
}
