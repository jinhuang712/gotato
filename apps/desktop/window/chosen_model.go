package window

import "slices"

// model is the model the next Run uses: the one picked here, else the one
// the conversation used last, else the Daemon's default.
func (a *App) model() string {
	if picked := a.pickedModel.Get(); picked != "" {
		return picked
	}
	if s, ok := a.session(a.selected.Get()); ok && s.Model != "" {
		return s.Model
	}
	return a.catalog.Get().DefaultModel
}

// effort is the effort the next Run uses, chosen as model is, among the
// efforts the model takes: none when it takes none.
func (a *App) effort() string {
	want := a.catalog.Get().DefaultEffort
	if picked := a.pickedEffort.Get(); picked != "" {
		want = picked
	} else if s, ok := a.session(a.selected.Get()); ok && s.Effort != "" {
		want = s.Effort
	}
	return effortAmong(a.modelEfforts(), want)
}

// modelEfforts are the efforts the model of the next Run takes.
func (a *App) modelEfforts() []string {
	m, _ := a.modelInfo(a.model())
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
func (a *App) modelLabel() (provider, name string) {
	if a.model() == "" {
		return "", "No model"
	}
	m, _ := a.modelInfo(a.model())
	return m.Provider, a.modelName(a.model())
}

// modelTip keeps the provider and plan available when the footer narrows.
func (a *App) modelTip() string {
	provider, name := a.modelLabel()
	if a.models.onPlan() {
		return name + " · " + lineOnPlan
	}
	if provider != "" {
		return provider + " / " + name
	}
	return name
}
