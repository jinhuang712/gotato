package window

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The counts a price and a window are written in.
const (
	// centsPerDollar finds whether a price is a whole number of cents, and
	// centsNear is how near a whole number of cents counts as one.
	centsPerDollar = 100
	centsNear      = 1e-6
)

// providerView builds the open provider's key, and its models, once the
// page holds the models of the provider open.
func (a *App) providerView() {
	m := &a.models
	ui.Show(func() bool { return m.detail.Get().Provider.ID == m.selected.Get() }, func() {
		ui.DynamicOn(func() contract.ProviderInfo { return m.detail.Get().Provider }, a.keyRow)
		ui.Text("Models").Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.Padding(gapLoose*2, 0, gapTight, 0))
		a.field("model-search", m.search, "").
			Placeholder(func() string { return fmt.Sprintf("Search %d models", len(m.detail.Get().Models)) }).
			Style(s.NoShrink(true)).Label("Search the models")
		m.list = ui.List(a.searchedModels, func(x contract.ShownModel) string { return x.ID }, func(x contract.ShownModel, _ ui.ListRow) {
			a.modelRow(x)
		}).Style(s.Grow(1), s.MinHeight(0), s.Padding(gapTight, 0, 0, 0))
		m.list.Key("models-list")
	})
}

// searchedModels are the open provider's models the search names. A
// binding that calls it follows the models and the search.
func (a *App) searchedModels() []contract.ShownModel {
	query := strings.ToLower(strings.TrimSpace(a.models.search.Get()))
	var out []contract.ShownModel
	for _, m := range a.models.detail.Get().Models {
		if query == "" || strings.Contains(strings.ToLower(m.Name+" "+m.ID), query) {
			out = append(out, m)
		}
	}
	return out
}

// keyRow builds the provider's key: set, with Change and Remove, or Add
// key; and the field a key is typed into, hidden as it is typed. The
// ChatGPT plan has a sign-in in place of a key.
func (a *App) keyRow(p contract.ProviderInfo) {
	if p.ID == contract.ProviderChatGPT {
		a.signInRow(p)
		return
	}
	ui.Row().Key("key").Style(s.Height(settingRowHeight), s.NoShrink(true), s.Gap(gapLoose)).Children(func() {
		ui.Text("Key").Style(s.FontSize(sizeUI), s.TextColor(a.look.text2), s.NoShrink(true))
		ui.Show(a.models.keyOpen, func() { a.keyField(p) }, func() { a.keyState(p) })
	})
}

// keyState builds what the key row says while no key is typed: Add key, or
// Set with Change and Remove.
func (a *App) keyState(p contract.ProviderInfo) {
	m := &a.models
	ui.Spacer()
	if !p.Connected {
		a.textButton("add-key", "Add key", nil, nil).Style(s.Background(a.look.fill2)).OnClick(func() {
			m.keyOpen.Set(true)
		})
		return
	}
	ui.Text("Set").Style(s.FontSize(sizeUI), s.TextColor(a.look.muted), s.Padding(0, gapTight, 0, 0))
	a.rowActions("key", a.look.muted, []rowAction{
		{"Change", func() { m.keyOpen.Set(true) }},
		{"Remove", func() {
			a.change("The key could not be removed", func(ctx context.Context) error { return a.cfg.Backend.RemoveKey(ctx, p.ID) })
		}},
	})
}

// keyField builds the masked field a key is typed into, with Save and
// Cancel. Saving hands the key to the Daemon and empties the field; the key
// is never shown again.
func (a *App) keyField(p contract.ProviderInfo) {
	m := &a.models
	closeKey := func() {
		m.keyDraft.Set("")
		m.keyOpen.Set(false)
	}
	save := func() {
		value := strings.TrimSpace(m.keyDraft.Peek())
		closeKey()
		if value == "" {
			return
		}
		a.change("The key could not be saved", func(ctx context.Context) error { return a.cfg.Backend.SetKey(ctx, p.ID, value) })
	}
	field := a.field("key-field", m.keyDraft, p.KeyVariable).Password(true)
	field.OnSubmit(save)
	field.AutoFocus().Style(s.Grow(1)).Label("Key")
	a.solid(a.textButton("key-save", "Save", nil, nil)).OnClick(save)
	a.textButton("key-cancel", "Cancel", nil, nil).OnClick(closeKey)
}

// modelRow builds one model: its name, its window and rates, Default for
// the default, and a switch that shows it in the composer. A right click,
// or the quiet action under the pointer, makes it the default. What it
// shows of the provider follows the page's models.
func (a *App) modelRow(m contract.ShownModel) {
	name := func() string { return cmp.Or(m.Name, a.modelName(m.ID)) }
	detail := a.models.detail
	isDefault := func() bool { return detail.Get().DefaultModel == m.ID }
	canDefault := func() bool { d := detail.Get(); return m.ID != d.DefaultModel && d.Provider.Connected }
	hovered := ui.NewSignal(false)
	row := ui.Row().Key(m.ID).Style(s.Height(modelRowHeight), s.Gap(gapLoose)).OnHover(hovered.Set)
	a.defaultMenu(row, m.ID, canDefault)
	row.Children(func() {
		a.modelNameAndFacts(m, name)
		ui.Spacer()
		ui.Show(isDefault, func() {
			a.label("Default").Style(s.NoShrink(true))
		}, func() {
			ui.Show(func() bool { return canDefault() && hovered.Get() }, func() {
				a.rowActions(m.ID, a.look.muted, []rowAction{{"Make default", func() { a.makeDefault(m.ID) }}})
			})
		})
		ui.Show(func() bool { return detail.Get().Provider.Connected }, func() {
			a.showSwitch(m, ui.Untrack(name))
		})
	})
}

// defaultMenu gives a model's row the menu that makes it the default,
// which holds its item while can says the model can be made the default.
func (a *App) defaultMenu(row ui.Element, id string, can func() bool) {
	row.ContextMenu(func(menu *ui.Menu) {
		if ui.Untrack(can) {
			menu.Item("Make default").OnClick(func() { a.makeDefault(id) })
		}
	})
}

// modelNameAndFacts builds a model's name, which follows what name reads,
// and its window and rates muted beside it.
func (a *App) modelNameAndFacts(m contract.ShownModel, name func() string) {
	ui.Text(name).Style(s.FontSize(sizeUI), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
	if facts := modelFacts(m.ModelInfo); facts != "" {
		ui.Text(facts).Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true))
	}
}

// showSwitch builds the switch that shows a model in the composer. A turn
// of it marks the model in the page's models at once and sends the change
// to the Daemon.
func (a *App) showSwitch(m contract.ShownModel, name string) {
	on := ui.NewSignal(m.Shown)
	ui.Watch(on.Get, func(v, _ bool) {
		models := a.models.detail.Peek().Models
		changed := false
		for i := range models {
			if models[i].ID == m.ID && models[i].Shown != v {
				models[i].Shown, changed = v, true
			}
		}
		if !changed {
			return
		}
		a.change("The model could not be changed", func(ctx context.Context) error {
			return a.cfg.Backend.ShowModel(ctx, contract.ShowModel{Model: m.ID, Shown: v})
		})
	})
	a.onOff("show-"+m.ID, on, "Show "+name)
}

// makeDefault makes a model the default of a new conversation.
func (a *App) makeDefault(id string) {
	d := a.models.detail.Peek()
	d.DefaultModel = id
	a.models.detail.Set(d)
	a.change("The default could not be changed", func(ctx context.Context) error { return a.cfg.Backend.SetDefault(ctx, id) })
}

// modelFacts are a model's window and its input and output rates per
// million tokens, as "1M, $0.10, $0.50"; a fact not known is left out.
func modelFacts(m contract.ModelInfo) string {
	var parts []string
	if m.WindowTokens > 0 {
		parts = append(parts, thousands(m.WindowTokens))
	}
	if m.Rates != nil {
		parts = append(parts, dollars(m.Rates.Input), dollars(m.Rates.Output))
	}
	return strings.Join(parts, ", ")
}

// dollars writes a price: whole dollars bare, cents with two places, and a
// smaller part as it is.
func dollars(v float64) string {
	cents := v * centsPerDollar
	switch {
	case math.Abs(v-math.Round(v)) < centsNear:
		return fmt.Sprintf("$%.0f", v)
	case math.Abs(cents-math.Round(cents)) < centsNear:
		return fmt.Sprintf("$%.2f", v)
	}
	return "$" + strconv.FormatFloat(v, 'f', -1, 64)
}
