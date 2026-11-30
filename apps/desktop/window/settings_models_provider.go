package window

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
)

// The counts a price and a window are written in.
const (
	// centsPerDollar finds whether a price is a whole number of cents, and
	// centsNear is how near a whole number of cents counts as one.
	centsPerDollar = 100
	centsNear      = 1e-6
)

// providerView builds the open provider's key, and its models.
func (a *App) providerView(c *ui.Context) {
	d := a.models.detail
	if d.Provider.ID != a.models.selected {
		return
	}
	a.keyRow(c, d.Provider)
	ui.Text(c, "Models").FontSize(sizeCaption).TextColor(a.look.muted).Padding(gapLoose*2, 0, gapTight, 0)
	a.field(c, "model-search", &a.models.search, fmt.Sprintf("Search %d models", len(d.Models))).Shrink(0).
		Label("Search the models")
	shown := a.searchedModels()
	ui.List(c.Key("models-list"), &a.models.list, len(shown), func(i int) {
		a.modelRow(c, d, shown[i])
	}).Grow(1).MinHeight(0).Padding(gapTight, 0, 0, 0)
}

// searchedModels are the open provider's models the search names.
func (a *App) searchedModels() []contract.ShownModel {
	query := strings.ToLower(strings.TrimSpace(a.models.search))
	var out []contract.ShownModel
	for _, m := range a.models.detail.Models {
		if query == "" || strings.Contains(strings.ToLower(m.Name+" "+m.ID), query) {
			out = append(out, m)
		}
	}
	return out
}

// keyRow builds the provider's key: set, with Change and Remove, or Add
// key; and the field a key is typed into, hidden as it is typed.
func (a *App) keyRow(c *ui.Context, p contract.ProviderInfo) {
	m := &a.models
	ui.Row(c.Key("key")).Height(settingRowHeight).Shrink(0).Gap(gapLoose).Children(func() {
		ui.Text(c, "Key").FontSize(sizeUI).TextColor(a.look.text2).Shrink(0)
		if m.keyOpen {
			a.keyField(c, p)
			return
		}
		ui.Spacer(c)
		if !p.Connected {
			if a.textButton(c, "add-key", "Add key", nil, nil).Background(a.look.fill2).Clicked() {
				m.keyOpen = true
			}
			return
		}
		ui.Text(c, "Set").FontSize(sizeUI).TextColor(a.look.muted).Padding(0, gapTight, 0, 0)
		a.rowActions(c, "key", a.look.muted, []rowAction{
			{"Change", func() { m.keyOpen = true }},
			{"Remove", func() {
				a.change("The key could not be removed", func(ctx context.Context) error { return a.cfg.Backend.RemoveKey(ctx, p.ID) })
			}},
		})
	})
}

// keyField builds the masked field a key is typed into, with Save and
// Cancel. Saving hands the key to the Daemon and empties the field; the key
// is never shown again.
func (a *App) keyField(c *ui.Context, p contract.ProviderInfo) {
	m := &a.models
	save := func() {
		value := strings.TrimSpace(m.keyDraft)
		m.keyDraft, m.keyOpen = "", false
		if value == "" {
			return
		}
		a.change("The key could not be saved", func(ctx context.Context) error { return a.cfg.Backend.SetKey(ctx, p.ID, value) })
	}
	field := a.field(c, "key-field", &m.keyDraft, p.KeyVariable).Password().AutoFocus().Grow(1).Label("Key")
	if field.Submitted() {
		save()
	}
	if a.solid(a.textButton(c, "key-save", "Save", nil, nil)).Clicked() {
		save()
	}
	if a.textButton(c, "key-cancel", "Cancel", nil, nil).Clicked() {
		m.keyDraft, m.keyOpen = "", false
	}
}

// modelRow builds one model: its name, its window and rates, Default for
// the default, and a switch that shows it in the composer. A right click,
// or the quiet action under the pointer, makes it the default.
func (a *App) modelRow(c *ui.Context, d contract.ProviderModels, m contract.ShownModel) {
	name := cmp.Or(m.Name, a.modelName(m.ID))
	row := ui.Row(c.Key(m.ID)).Height(modelRowHeight).Gap(gapLoose)
	canDefault := m.ID != d.DefaultModel && d.Provider.Connected
	if canDefault {
		a.defaultMenu(row, m.ID)
	}
	hovered := row.Hovered()
	row.Children(func() {
		a.modelNameAndFacts(c, m, name)
		ui.Spacer(c)
		switch {
		case m.ID == d.DefaultModel:
			a.label(c, "Default").Shrink(0)
		case canDefault && hovered:
			a.rowActions(c, m.ID, a.look.muted, []rowAction{{"Make default", func() { a.makeDefault(m.ID) }}})
		}
		if d.Provider.Connected {
			a.showSwitch(c, m, name)
		}
	})
}

// defaultMenu gives a model's row the menu that makes it the default.
func (a *App) defaultMenu(row ui.Element, id string) {
	row.ContextMenu(func(menu *ui.Menu) {
		if menu.Item("Make default").Chosen() {
			a.makeDefault(id)
		}
	})
}

// modelNameAndFacts builds a model's name, and its window and rates muted beside
// it.
func (a *App) modelNameAndFacts(c *ui.Context, m contract.ShownModel, name string) {
	ui.Text(c, name).FontSize(sizeUI).SingleLine().Shrink(1).MinWidth(0)
	if facts := modelFacts(m.ModelInfo); facts != "" {
		ui.Text(c, facts).FontSize(sizeCaption).TextColor(a.look.muted).FontFeatures("tnum").SingleLine().Shrink(0)
	}
}

// showSwitch builds the switch that shows a model in the composer.
func (a *App) showSwitch(c *ui.Context, m contract.ShownModel, name string) {
	on := m.Shown
	ui.Switch(c.Key("show-"+m.ID), &on).Label("Show " + name).Shrink(0)
	if on == m.Shown {
		return
	}
	for i := range a.models.detail.Models {
		if a.models.detail.Models[i].ID == m.ID {
			a.models.detail.Models[i].Shown = on
		}
	}
	a.change("The model could not be changed", func(ctx context.Context) error {
		return a.cfg.Backend.ShowModel(ctx, contract.ShowModel{Model: m.ID, Shown: on})
	})
}

// makeDefault makes a model the default of a new conversation.
func (a *App) makeDefault(id string) {
	a.models.detail.DefaultModel = id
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
