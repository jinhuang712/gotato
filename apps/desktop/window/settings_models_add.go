package window

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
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
	name, endpoint, variable, models *ui.Signal[string]
	wire                             *ui.Signal[int]
}

// newOwnProvider returns an empty form of a provider of one's own.
func newOwnProvider() ownProvider {
	return ownProvider{
		name: ui.NewSignal(""), endpoint: ui.NewSignal(""), variable: ui.NewSignal(""), models: ui.NewSignal(""),
		wire: ui.NewSignal(0),
	}
}

// clear empties the form.
func (o ownProvider) clear() {
	for _, field := range []*ui.Signal[string]{o.name, o.endpoint, o.variable, o.models} {
		field.Set("")
	}
	o.wire.Set(0)
}

// addProviderView builds the search over the catalog's providers, each
// with Add, and under it the form of a provider of one's own.
func (a *App) addProviderView() {
	a.field("provider-search", a.models.find, "Search the providers").Style(s.NoShrink(true)).Label("Search the providers")
	ui.List(a.foundProviders, func(p contract.ProviderInfo) string { return p.ID }, func(p contract.ProviderInfo, _ ui.ListRow) {
		ui.Row().Key(p.ID).Style(s.Height(modelRowHeight), s.Gap(gapLoose)).Children(func() {
			ui.Text(p.Name).Style(s.FontSize(sizeUI), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
			a.rowActions("add-"+p.ID, a.look.text2, []rowAction{a.addAction(p)})
		})
	}).Style(s.Grow(1), s.MinHeight(0), s.Padding(gapTight, 0, gapTight, 0)).Key("found-list")
	a.ownProviderForm()
}

// addAction is what adds a provider of the catalog: a sign-in for the
// ChatGPT plan, which has no key, and Add for every other.
func (a *App) addAction(p contract.ProviderInfo) rowAction {
	if p.ID == contract.ProviderChatGPT {
		return rowAction{"Sign in", a.signIn}
	}
	return rowAction{"Add", func() { a.addProvider(contract.NewProvider{ID: p.ID}) }}
}

// foundProviders are the catalog's providers not yet on the left whose
// name holds the search. A binding that calls it follows the catalog and
// the search.
func (a *App) foundProviders() []contract.ProviderInfo {
	query := strings.ToLower(strings.TrimSpace(a.models.find.Get()))
	var out []contract.ProviderInfo
	for _, p := range a.catalog.Get().Providers {
		if !p.Connected && !p.Added && strings.Contains(strings.ToLower(p.Name), query) {
			out = append(out, p)
		}
	}
	return out
}

// ownProviderForm builds the fields of a provider of one's own: its name,
// its wire, its endpoint, the variable of its key and its models.
func (a *App) ownProviderForm() {
	own := a.models.own
	ui.Column().Key("own").Style(s.NoShrink(true), s.Gap(gapTight), s.Padding(gapLoose*2, 0, 0, 0)).Children(func() {
		ui.Text("A provider of your own").Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.Padding(0, 0, gapTight, 0))
		a.formField("Name", own.name, "My gateway")
		a.formRow("Wire", func() {
			ui.Segmented(own.wire, wireNames...).Key("wire").Style(s.FontSize(sizeUI))
		})
		a.formField("Endpoint", own.endpoint, "https://example.com/v1/chat/completions")
		a.formField("Key variable", own.variable, "MY_GATEWAY_KEY")
		a.formField("Models", own.models, "Model names, parted by commas")
		a.formRow("", func() {
			a.solid(a.textButton("own-add", "Add the provider", nil, nil)).OnClick(func() {
				a.addOwnProvider()
			})
		})
	})
}

// formField builds one field of the form, with its name before it.
func (a *App) formField(name string, value *ui.Signal[string], placeholder string) {
	a.formRow(name, func() {
		a.field("own-"+name, value, placeholder).Style(s.Grow(1)).Label(name)
	})
}

// formRow builds one row of the form: a name, then what control builds.
func (a *App) formRow(name string, control func()) {
	ui.Row().Key("row-" + name).Style(s.Gap(gapLoose)).Children(func() {
		ui.Text(name).Style(s.FontSize(sizeUI), s.TextColor(a.look.text2), s.Width(formLabel), s.NoShrink(true))
		control()
	})
}

// addOwnProvider sends the form to the Daemon. The form stays until the
// provider is added.
func (a *App) addOwnProvider() {
	own := a.models.own
	var models []string
	for name := range strings.SplitSeq(own.models.Peek(), ",") {
		if name = strings.TrimSpace(name); name != "" {
			models = append(models, name)
		}
	}
	a.addProvider(contract.NewProvider{
		Name: strings.TrimSpace(own.name.Peek()), Wire: wires[own.wire.Peek()], Endpoint: strings.TrimSpace(own.endpoint.Peek()),
		KeyVariable: strings.TrimSpace(own.variable.Peek()), Models: models,
	})
}

// addProvider names a provider in the models file, and opens it once the
// Daemon added it.
func (a *App) addProvider(p contract.NewProvider) {
	if a.cfg.Backend == nil {
		return
	}
	m := &a.models
	m.problem.Set("")
	go func() {
		info, err := a.cfg.Backend.AddProvider(a.ctx, p)
		a.cfg.Post(func() {
			if err != nil {
				m.problem.Set(problemOf("The provider could not be added", err))
				return
			}
			a.openProvider(info)
		})
	}()
}

// openProvider opens a provider the Daemon just added or connected, and
// loads its models and the catalog again.
func (a *App) openProvider(info contract.ProviderInfo) {
	m := &a.models
	catalog := a.catalog.Peek()
	catalog.Providers = withProvider(catalog.Providers, info)
	a.catalog.Set(catalog)
	m.reset(info.ID)
	m.detail.Set(contract.ProviderModels{})
	a.loadProvider(info.ID)
	a.reload()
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
