package window

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// foundMark is how the letters a search of the models found stand out in a
// row, which has a ground of its own: heavier, with no ground.
var foundMark = style.Of(style.FontWeight(markWeight))

// modelPanel is the panel of the models while it is open: the field at its
// top, which keeps the focus, and the rows under it. It is made anew each time
// the panel opens, so a search is forgotten as the panel closes.
type modelPanel struct {
	*modelPicker
	panel, rows ui.Element
	field       *ui.TextInputElement
	// text is what the person typed, and lit the ID of the model that Enter
	// picks.
	text *ui.Signal[string]
	lit  *ui.Signal[string]
	// tall is the height the rows had before the first search, or 0.
	tall *ui.Signal[float32]
}

// fillPanel builds the content of the panel of the models. No line parts the
// field from the rows, which fade as they scroll under it.
func (p *modelPicker) fillPanel(panel ui.Element) {
	m := &modelPanel{modelPicker: p, panel: panel, text: ui.NewSignal(""), lit: ui.NewSignal(ui.Untrack(p.model)), tall: ui.NewSignal[float32](0)}
	ui.Row().Key("model-search").Style(style.Height(searchFieldHeight), style.NoShrink(true), style.Padding(0, panelPad+menuPad), style.Gap(gapLoose), style.TextColor(colors.muted)).Children(func() {
		ui.Icon(iconSearch).Style(style.Width(iconSize), style.Height(iconSize), style.NoShrink(true))
		m.field = ui.TextInputBase(m.text).Placeholder("Search the models").OnTextKey(m.key).OnChange(m.typed)
		m.field.Key("model-search-field").Label("Search the models").AutoFocus().
			Style(style.Grow(1), style.MinWidth(0), style.FontSize(sizeUI), style.TextColor(colors.text), style.PlaceholderColor(colors.muted))
	})
	m.rows = scrolling(selectorTall, func() { ui.Dynamic(m.found) }).FocusGroup(ui.Vertical).
		Style(style.Padding(0, panelPad, panelPad, panelPad), style.Height(m.height))
}

// height is the height of the rows. A panel over its button stands on it, and
// keeps the height it opened with, so that the field stays under the eyes as a
// search leaves fewer rows.
func (m *modelPanel) height() style.Length {
	if tall := m.tall.Get(); tall > 0 && m.panel.AttachedPlacement().Side == ui.SideTop {
		return style.Px(tall)
	}
	return style.Auto
}

// typed follows the field: Enter picks the first model found, and the one in
// use once the field is empty.
func (m *modelPanel) typed() {
	if m.tall.Peek() == 0 {
		m.tall.Set(m.rows.LayoutBounds().H)
	}
	lit := ui.Untrack(m.model)
	if strings.TrimSpace(m.text.Peek()) != "" {
		lit = ""
		if found := ui.Untrack(m.entries); len(found) > 0 {
			lit = found[0].model.ID
		}
	}
	m.lit.Set(lit)
}

// entries are the rows of the models found.
func (m *modelPanel) entries() []modelEntry { return m.modelEntries(m.text.Get()) }

// key takes the keys of the field: the arrows move among the rows, Enter picks
// one, and Escape empties the field. In an empty field Escape is the panel's.
func (m *modelPanel) key(k ui.TextKey) bool {
	switch {
	case k.Mods != 0:
		return false
	case k.Key == ui.KeyDown:
		m.step(1)
	case k.Key == ui.KeyUp:
		m.step(-1)
	case k.Key == ui.KeyEnter:
		if m.lit.Peek() != "" {
			m.pick(m.lit.Peek())
		}
	case k.Key == ui.KeyEscape && m.text.Peek() != "":
		k.SetText("")
		m.typed()
	default:
		return false
	}
	return true
}

// step moves by rows among the models found, and stops at both ends.
func (m *modelPanel) step(by int) {
	found := ui.Untrack(m.entries)
	if len(found) == 0 {
		return
	}
	at := slices.IndexFunc(found, func(e modelEntry) bool { return e.model.ID == m.lit.Peek() })
	m.lit.Set(found[min(max(at+by, 0), len(found)-1)].model.ID)
}

// found builds a row for each model found, under the name of its provider when
// more than one provider offers models, or says that there is none.
func (m *modelPanel) found() {
	found := m.entries()
	for _, e := range found {
		m.row(e)
	}
	if len(found) == 0 {
		label(fmt.Sprintf("No model matches “%s”.", strings.TrimSpace(m.text.Get()))).Style(style.Padding(gapTight, menuPad))
	}
}

// row builds the row of a model, with its provider's name over the first of
// each. The row Enter picks is filled and in view: in the middle as the panel
// opens, and then as near as it is.
func (m *modelPanel) row(e modelEntry) {
	id := e.model.ID
	lit := func() bool { return m.lit.Get() == id }
	whole := ui.Column().Key("entry-" + id).Style(style.NoShrink(true))
	whole.Children(func() {
		if e.group != "" {
			over := float32(panelPad / 2)
			if e.after {
				over += panelPad
			}
			providerLabel(e.group, over)
		}
		row := menuRowOf("model-"+id, func() {
			markedText(e.name, m.text.Get(), foundMark).Style(style.SingleLine(true), style.Grow(1), style.MinWidth(0))
			ui.Show(func() bool { return m.model() == id }, func() { iconIn(iconCheck, colors.text2, iconSize) })
		}).Label(e.name).Style(style.When(lit, style.Background(colors.fill))).OnClick(func() { m.pick(id) })
		align := style.Center
		ui.Effect(func() {
			if lit() {
				m.field.ActiveDescendant(row)
				whole.ScrollIntoView(ui.ScrollIntoViewOptions{Align: align, NearestContainer: true})
			}
			align = 0
		})
	})
}

// holdsWords reports whether text holds each of words, which are in lower case.
func holdsWords(text string, words []string) bool {
	text = strings.ToLower(text)
	return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) })
}

// modelEntries are the selector's rows: each model offered whose name and
// provider hold every word of find, grouped under the name of its provider when
// more than one provider offers models.
func (p *modelPicker) modelEntries(find string) []modelEntry {
	offered, words := p.catalog.Get().Models, contract.SearchWords(find)
	grouped, provider := providersOffered(offered) > 1, ""
	entries := make([]modelEntry, 0, len(offered))
	for _, m := range offered {
		e := modelEntry{model: m, name: p.catalog.name(m.ID)}
		if !holdsWords(m.Provider+" "+e.name, words) {
			continue
		}
		if grouped && m.Provider != provider {
			e.group, e.after = m.Provider, provider != ""
			provider = m.Provider
		}
		entries = append(entries, e)
	}
	return entries
}
