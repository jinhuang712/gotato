package window

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
)

// formLabel is the width of the name of a field of the form of a
// provider of one's own, in points.
const formLabel = 96

// wires are the wires a provider of one's own can speak, as the models file
// names them, and wireNames how the form names them.
var (
	wires     = []string{"openai-chat-completions", "openai-responses", "anthropic-messages"}
	wireNames = []string{"Chat Completions", "Responses", "Anthropic"}
)

// ownProvider is what the person types for a provider of their own.
type ownProvider struct {
	name, endpoint, variable, models string
	wire                             int
}

// addProviderView builds the search over the catalog's providers, each
// with Add, and under it the form of a provider of one's own.
func (a *App) addProviderView(c *ui.Context) {
	m := &a.models
	a.field(c, "provider-search", &m.find, "Search the providers").Shrink(0).Label("Search the providers")
	found := a.foundProviders()
	ui.List(c.Key("found-list"), &m.found, len(found), func(i int) {
		p := found[i]
		ui.Row(c.Key(p.ID)).Height(modelRowHeight).Gap(gapLoose).Children(func() {
			ui.Text(c, p.Name).FontSize(sizeUI).SingleLine().Grow(1).MinWidth(0)
			a.rowActions(c, "add-"+p.ID, a.look.text2, []rowAction{{"Add", func() { a.addProvider(contract.NewProvider{ID: p.ID}) }}})
		})
	}).Grow(1).MinHeight(0).Padding(gapTight, 0, gapTight, 0)
	a.ownProviderForm(c)
}

// foundProviders are the catalog's providers not yet on the left whose
// name holds the search.
func (a *App) foundProviders() []contract.ProviderInfo {
	query := strings.ToLower(strings.TrimSpace(a.models.find))
	var out []contract.ProviderInfo
	for _, p := range a.catalog.Providers {
		if !p.Connected && !p.Added && strings.Contains(strings.ToLower(p.Name), query) {
			out = append(out, p)
		}
	}
	return out
}

// ownProviderForm builds the fields of a provider of one's own: its name,
// its wire, its endpoint, the variable of its key and its models.
func (a *App) ownProviderForm(c *ui.Context) {
	own := &a.models.own
	ui.Column(c.Key("own")).Shrink(0).Gap(gapTight).Padding(gapLoose*2, 0, 0, 0).Children(func() {
		ui.Text(c, "A provider of your own").FontSize(sizeCaption).TextColor(a.look.muted).Padding(0, 0, gapTight, 0)
		a.formField(c, "Name", &own.name, "My gateway")
		a.formRow(c, "Wire", func() {
			ui.Segmented(c.Key("wire"), &own.wire, wireNames...).FontSize(sizeUI)
		})
		a.formField(c, "Endpoint", &own.endpoint, "https://example.com/v1/chat/completions")
		a.formField(c, "Key variable", &own.variable, "MY_GATEWAY_KEY")
		a.formField(c, "Models", &own.models, "Model names, parted by commas")
		a.formRow(c, "", func() {
			if a.solid(a.textButton(c, "own-add", "Add the provider", nil, nil)).Clicked() {
				a.addOwnProvider()
			}
		})
	})
}

// formField builds one field of the form, with its name before it.
func (a *App) formField(c *ui.Context, name string, value *string, placeholder string) {
	a.formRow(c, name, func() {
		a.field(c, "own-"+name, value, placeholder).Grow(1).Label(name)
	})
}

// formRow builds one row of the form: a name, then what control builds.
func (a *App) formRow(c *ui.Context, name string, control func()) {
	ui.Row(c.Key("row-" + name)).Gap(gapLoose).Children(func() {
		ui.Text(c, name).FontSize(sizeUI).TextColor(a.look.text2).Width(formLabel).Shrink(0)
		control()
	})
}

// addOwnProvider sends the form to the Daemon. The form stays until the
// provider is added.
func (a *App) addOwnProvider() {
	own := a.models.own
	var models []string
	for name := range strings.SplitSeq(own.models, ",") {
		if name = strings.TrimSpace(name); name != "" {
			models = append(models, name)
		}
	}
	a.addProvider(contract.NewProvider{
		Name: strings.TrimSpace(own.name), Wire: wires[own.wire], Endpoint: strings.TrimSpace(own.endpoint),
		KeyVariable: strings.TrimSpace(own.variable), Models: models,
	})
}

// addProvider names a provider in the models file, and opens it once the
// Daemon added it.
func (a *App) addProvider(p contract.NewProvider) {
	if a.cfg.Backend == nil {
		return
	}
	a.models.problem = ""
	go func() {
		info, err := a.cfg.Backend.AddProvider(a.ctx, p)
		a.cfg.Post(func() {
			if err != nil {
				a.models.problem = problemOf("The provider could not be added", err)
				return
			}
			a.catalog.Providers = withProvider(a.catalog.Providers, info)
			a.models = modelsView{selected: info.ID}
			a.loadProvider(info.ID)
			a.reload()
		})
	}()
}

// withProvider is providers with info in place of the provider of its ID,
// or added after them.
func withProvider(providers []contract.ProviderInfo, info contract.ProviderInfo) []contract.ProviderInfo {
	out := append([]contract.ProviderInfo(nil), providers...)
	for i := range out {
		if out[i].ID == info.ID {
			out[i] = info
			return out
		}
	}
	return append(out, info)
}
