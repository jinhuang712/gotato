package window

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The sizes of the models' rows, in points.
const (
	// modelRowHeight is the height of a model's row, groupRowHeight that of
	// the row of its provider over it, groupMarkSize the size of that
	// provider's mark, and groupGap the room between two providers' models.
	modelRowHeight = 40
	groupRowHeight = 40
	groupMarkSize  = 22
	groupGap       = 10
	// modelIndent is the room before a model's name, under its provider's
	// mark.
	modelIndent = rowStart + groupMarkSize + rowGap
	// The widths of the columns after a model's name: its window, its cost,
	// where it compacts, Default, and its switch.
	colWindow  = 40
	colCost    = 40
	colSize    = 150
	colDefault = 88
	colSwitch  = 44
	// columnIcon is the size of the icon that heads a column, and searchButton
	// and searchIcon the sizes of the search of the models.
	columnIcon   = 13
	searchButton = 26
	searchIcon   = 14
	// sizeBoxWidth, sizeBoxHeight and sizeBoxPad are the sizes of the box a
	// size is typed in, and sizeRing the width of the ring it has while it
	// takes the keyboard.
	sizeBoxWidth  = 84
	sizeBoxHeight = 26
	sizeBoxPad    = 7
	sizeRing      = 1.5
	// suggestHeight is the height of the button of a suggested size.
	suggestHeight = 20
	// makeDefaultHeight and makeDefaultPad are the sizes of Make default.
	makeDefaultHeight = 24
	makeDefaultPad    = 7
)

// foldPast is how many models a provider lists at most before it lists only
// those turned on, with a row that shows the rest.
const foldPast = 10

// modelsPart builds the models of the connected providers, each provider's
// under its name, while one is connected and has models.
func (m *modelsView) modelsPart() {
	connected := func() []contract.ProviderInfo {
		var out []contract.ProviderInfo
		for _, p := range m.listedProviders() {
			// A provider whose models are not listed has no group: its head would
			// stand over no row, with a count of 0 of 0.
			if p.Connected && len(m.heldModels(p.ID)) > 0 {
				out = append(out, p)
			}
		}
		return out
	}
	ui.Show(func() bool { return len(connected()) > 0 }, func() {
		ui.Column().Key("models-part").Style(s.Gap(partHeadGap), s.Margin(partGap, 0, 0, 0)).Children(func() {
			m.a.partHeadRow(iconChat, "Models", m.modelColumns)
			m.a.plainBlock("model-groups", func() {
				ui.Show(m.searching, m.modelSearch)
				ui.Column().Style(s.Gap(groupGap)).Children(func() {
					ui.For(connected, providerID, m.modelGroup)
				})
			})
		})
	})
}

// modelColumns builds the heads of the models' columns, each over its
// column, and the search of the models.
func (m *modelsView) modelColumns() {
	head := func(svg *ui.SVG, tip string) {
		ui.Icon(svg).Label(tip).Tooltip(tip).Style(s.Width(columnIcon), s.Height(columnIcon), s.TextColor(m.a.look.muted))
	}
	modelCell(colWindow, s.Justify(s.End), func() { head(iconWindow, "Context window") })
	modelCell(colCost, s.Justify(s.Center), func() {})
	modelCell(colSize, s.Justify(s.Start), func() {
		ui.Box().Style(s.Padding(0, sizeBoxPad, 0, sizeBoxPad)).Children(func() { head(iconCompaction, "Compacted past") })
	})
	modelCell(colDefault, s.Justify(s.End), func() {})
	modelCell(colSwitch, s.Justify(s.End), func() {
		m.a.iconButtonOf("search-models", iconSearch, "Search the models", searchButton, searchIcon).OnClick(func() {
			on := !m.searching.Peek()
			m.searching.Set(on)
			if !on {
				m.search.Set("")
			}
		})
	})
}

// modelCell builds a column of a model's row: its width, and where what
// body builds stands in it.
func modelCell(width float32, justify s.Attr, body func()) {
	ui.Row().Style(s.Width(width), s.NoShrink(true), justify, s.Align(s.Center), s.Gap(gapTight)).Children(body)
}

// modelSearch builds the field that narrows the models to those whose name
// holds it.
func (m *modelsView) modelSearch() {
	ui.Row().Key("model-search").Style(s.Padding(0, rowEnd, gapLoose, rowStart), s.Align(s.Center)).Children(func() {
		m.a.field("model-search-field", m.search, "Search the models").AutoFocus().Style(s.Grow(1)).Label("Model search")
	})
}

// modelGroup builds a provider's models under its name, with a row that
// shows the rest when it lists only those turned on. It shows nothing when
// the search leaves none of them.
func (m *modelsView) modelGroup(p contract.ProviderInfo) {
	models := func() []contract.ShownModel { return m.listedModels(p.ID) }
	ui.Show(func() bool { return len(models()) > 0 || m.search.Get() == "" }, func() {
		ui.Column().Key("group-" + p.ID).Children(func() {
			m.groupHead(p)
			ui.For(models, func(x contract.ShownModel) string { return x.ID }, m.modelRow)
			m.foldRow(p)
		})
	})
}

// heldModels are the models of a provider the page holds. A binding that
// calls it follows them.
func (m *modelsView) heldModels(id string) []contract.ShownModel {
	if held, ok := m.held.Get()[id]; ok {
		return held.Get().Models
	}
	return nil
}

// listedModels are the models of a provider the page lists: those whose name
// or ID holds the search, else all of them, or only those turned on when
// there are more than foldPast and the person did not ask for the rest. A
// binding that calls it follows them.
func (m *modelsView) listedModels(id string) []contract.ShownModel {
	all := m.heldModels(id)
	query := strings.ToLower(strings.TrimSpace(m.search.Get()))
	switch {
	case query != "":
		return modelsWhere(all, func(x contract.ShownModel) bool { return strings.Contains(strings.ToLower(x.Name+" "+x.ID), query) })
	case len(all) <= foldPast || m.unfolded.Get()[id]:
		return all
	}
	return modelsWhere(all, func(x contract.ShownModel) bool { return x.Shown })
}

// modelsWhere are the models of all that keep says to keep, in order.
func modelsWhere(all []contract.ShownModel, keep func(contract.ShownModel) bool) []contract.ShownModel {
	var out []contract.ShownModel
	for _, x := range all {
		if keep(x) {
			out = append(out, x)
		}
	}
	return out
}

// groupHead builds the row of a provider over its models: its mark, its
// name, and how many of its models the composer offers.
func (m *modelsView) groupHead(p contract.ProviderInfo) {
	a := m.a
	count := func() string {
		all := m.heldModels(p.ID)
		on := 0
		for _, x := range all {
			if x.Shown {
				on++
			}
		}
		return thousands(on) + " of " + thousands(len(all))
	}
	ui.Row().Style(s.Height(groupRowHeight), s.Padding(0, rowEnd, 0, rowStart), s.Gap(rowGap), s.Align(s.Center)).Children(func() {
		a.providerMark(p.ID, p.Name, groupMarkSize)
		ui.Text(p.Name).Style(s.FontSize(sizeCaption), s.FontWeight(s.Weight(weightMedium)), s.TextColor(a.look.text2), s.SingleLine(true))
		ui.Text(count).Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.FontFeatures("tnum"), s.SingleLine(true))
	})
}

// foldRow builds, under the models of a provider of more than foldPast, the
// row that shows them all, or only those turned on again.
func (m *modelsView) foldRow(p contract.ProviderInfo) {
	folds := func() bool { return len(m.heldModels(p.ID)) > foldPast && m.search.Get() == "" }
	ui.Show(folds, func() {
		label := func() string {
			if m.unfolded.Get()[p.ID] {
				return "Show only those turned on"
			}
			return "Show all " + thousands(len(m.heldModels(p.ID)))
		}
		ui.Row().Style(s.Height(modelRowHeight), s.Padding(0, rowEnd, 0, modelIndent-padControl), s.Align(s.Center)).Children(func() {
			m.a.textButtonOf("fold-"+p.ID, label, nil, nil).Style(s.TextColor(m.a.look.muted)).OnClick(func() {
				unfolded := maps.Clone(m.unfolded.Peek())
				unfolded[p.ID] = !unfolded[p.ID]
				m.unfolded.Set(unfolded)
			})
		})
	})
}

// modelRow builds one model: its name, its window, its cost, where its
// conversations compact, Default or the way to make it so, and the switch
// that offers it in the composer. A right click makes it the default too.
func (m *modelsView) modelRow(x contract.ShownModel) {
	a := m.a
	name := cmp.Or(x.Name, ui.Untrack(func() string { return a.catalog.name(x.ID) }))
	hovered, typing := ui.NewSignal(false), ui.NewSignal(false)
	lit := func() bool { return hovered.Get() || typing.Get() }
	row := ui.Row().Key(x.ID).OnHover(hovered.Set).
		Style(s.Height(modelRowHeight), s.Padding(0, rowEnd, 0, modelIndent), s.Gap(rowGap), s.Align(s.Center), s.When(lit, s.Background(a.look.fill2)))
	m.defaultMenu(row, x.ID, func() bool { return x.Shown && a.catalog.Peek().DefaultModel != x.ID })
	row.Children(func() {
		ink := a.look.text2
		if x.Shown {
			ink = a.look.text
		}
		ui.Text(name).Style(s.FontSize(sizeUI), s.TextColor(ink), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		modelCell(colWindow, s.Justify(s.End), func() {
			if x.WindowTokens > 0 {
				ui.Text(thousands(x.WindowTokens)).Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.FontFeatures("tnum"), s.SingleLine(true))
			}
		})
		modelCell(colCost, s.Justify(s.Center), func() { m.cost(x.Rates) })
		modelCell(colSize, s.Justify(s.Start), func() {
			if x.Shown {
				m.sizeCell(x.ID, name, lit, typing)
			}
		})
		modelCell(colDefault, s.Justify(s.End), func() { m.defaultCell(x, hovered) })
		modelCell(colSwitch, s.Justify(s.End), func() { m.showSwitch(x, name) })
	})
}

// defaultCell builds Default for the default model, and under the pointer
// Make default for another the composer offers.
func (m *modelsView) defaultCell(x contract.ShownModel, hovered *ui.Signal[bool]) {
	a := m.a
	ui.Show(func() bool { return a.catalog.Get().DefaultModel == x.ID }, func() {
		a.tag("Default", a.look.fill2, a.look.text2).Style(s.Background(a.look.canvas))
	}, func() {
		ui.Show(func() bool { return x.Shown && hovered.Get() }, func() {
			a.textButton("default-"+x.ID, "Make default", nil, nil).
				Style(s.NoShrink(true), s.Height(makeDefaultHeight), s.Padding(0, makeDefaultPad, 0, makeDefaultPad), s.FontSize(sizeCaption), s.Background(a.look.canvas)).
				OnClick(func() { m.makeDefault(x.ID) })
		})
	})
}

// defaultMenu gives a model's row the menu that makes it the default,
// which holds its item while can says the model can be made the default.
func (m *modelsView) defaultMenu(row ui.Element, id string, can func() bool) {
	m.a.popups.contextMenu(row, func(menu *letterMenu) {
		if can() {
			menu.Item("Make default", ui.KeyM).OnClick(func() { m.makeDefault(id) })
		}
	})
}

// makeDefault makes a model the default of a new conversation.
func (m *modelsView) makeDefault(id string) {
	m.a.catalog.change(change[contract.Catalog]{key: id, show: func(c contract.Catalog) contract.Catalog {
		c.DefaultModel = id
		return c
	}, send: func(daemon Backend, ctx context.Context) error {
		return daemon.SetDefault(ctx, id)
	}}, m.told("The default could not be changed", "", func() {}))
}

// showSwitch builds the switch that offers a model in the composer.
func (m *modelsView) showSwitch(x contract.ShownModel, name string) {
	on := ui.NewSignal(x.Shown)
	ui.Watch(on.Get, func(v, _ bool) {
		if v != x.Shown {
			m.offer(x.ID, v)
		}
	})
	m.a.onOff("show-"+x.ID, on, "Offer "+name)
}

// offer has the composer offer a model, or not, and asks for the sizes again,
// which cover the models offered.
func (m *modelsView) offer(id string, shown bool) {
	models, ok := m.held.Peek()[providerIn(id)]
	if !ok {
		return
	}
	models.change(change[contract.ProviderModels]{key: id, show: func(p contract.ProviderModels) contract.ProviderModels {
		p.Models = slices.Clone(p.Models)
		for i := range p.Models {
			if p.Models[i].ID == id {
				p.Models[i].Shown = shown
			}
		}
		return p
	}, send: func(daemon Backend, ctx context.Context) error {
		return daemon.ShowModel(ctx, contract.ShowModel{Model: id, Shown: shown})
	}}, m.told("The model could not be changed", "", func() {
		m.a.catalog.reload()
		m.a.sizes.load()
	}))
}
