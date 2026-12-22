package window

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The sizes of the model selector, in points.
const (
	// selectorWidth is the width of the selector's panel, and panelPad the
	// room inside a floating panel.
	selectorWidth = 340
	panelPad      = 6
	// panelGap keeps a panel apart from the control it opens from.
	panelGap = 8
	// menuRow is the height of one row of a panel.
	menuRow = 30
)

// providerWidth is the most room the provider's name takes in the model's
// button, in points; a longer name is cut.
const providerWidth = 120

// providerCutSlack adds a fraction of a DIP to ShapeText's truncated width
// so floating-point rounding never drops one more glyph when laying out again.
const providerCutSlack = 0.05

// providerLabelAttrs are the text attributes ShapeText uses to measure the
// provider name inside modelButton at providerWidth.
var providerLabelAttrs = style.Of(style.FontSize(sizeUI), style.SingleLine(true))

// modelButton builds the control that names the model of the next Run after
// its provider, and the panel that changes it. The button is its words, with
// no chevron: the ground under the pointer says it opens.
func (a *App) modelButton(showProvider func() bool) {
	b := footerButton("model", a.modelOpen).Style(style.MinWidth(0)).
		Tooltip(a.modelTip)
	b.Children(func() {
		ctx := ui.Current()
		ui.Row().Style(style.Gap(gapTight), style.MinWidth(0)).Children(func() {
			ui.Show(func() bool {
				p, _ := a.modelLabel()
				return p != "" && showProvider()
			}, func() {
				ui.Text(func() string { p, _ := a.modelLabel(); return p }).
					Style(style.TextColor(a.look.muted), style.SingleLine(true), style.MaxWidth(providerWidth), style.Shrink(1), style.MinWidth(0),
						style.Width(func() style.Length {
							p, _ := a.modelLabel()
							if p == "" {
								return style.Auto
							}
							if l := ctx.ShapeText(p, providerLabelAttrs, providerWidth); l.Truncated {
								return style.Px(min(l.Width+providerCutSlack, providerWidth))
							}
							return style.Auto
						}))
				ui.Text("/").Style(style.TextColor(a.look.muted), style.NoShrink(true))
			})
			ui.Text(func() string { _, name := a.modelLabel(); return name }).
				Style(style.TextColor(a.look.text2), style.SingleLine(true), style.MinWidth(0))
		})
	})
	b.OnClick(func() {
		a.modelOpen.Set(!a.modelOpen.Peek())
	})
	a.popover(b, a.modelOpen, func(panel ui.Element) {
		a.floating(panel, radiusPanel).Style(style.Margin(panelGap, 0), style.Padding(panelPad), style.Width(selectorWidth), panelMotion).
			FocusGroup(ui.Vertical)
		a.modelRows()
	})
}

// footerButton is a button of the composer's footer whose ground stays while
// the panel open says shows.
func footerButton(key string, open *ui.Signal[bool]) ui.Element {
	return ui.ButtonBase().Key(key).Style(style.Height(controlHeight), style.Padding(0, padControl, 0, padControl), style.Radius(radiusControl), style.FontSize(sizeUI), style.When(open, style.Background(colors.fill)), ground)
}

// modelEntry is one row of the selector: a model, and the name of its
// provider when the row opens the provider's group. after says the group
// comes after the models of another provider.
type modelEntry struct {
	model contract.ModelInfo
	group string
	after bool
}

// modelEntries are the selector's rows: each model offered, grouped under
// the name of its provider when more than one provider offers them.
func (a *App) modelEntries() []modelEntry {
	offered := a.catalog.Get().Models
	grouped, provider := providersOffered(offered) > 1, ""
	entries := make([]modelEntry, 0, len(offered))
	for _, m := range offered {
		e := modelEntry{model: m}
		if grouped && m.Provider != provider {
			e.group, e.after = m.Provider, provider != ""
			provider = m.Provider
		}
		entries = append(entries, e)
	}
	return entries
}

// modelRows builds a row for each model offered, under the name of its
// provider when more than one provider offers them. The row of the model in
// use takes the focus as the panel opens.
func (a *App) modelRows() {
	ui.For(a.modelEntries, func(e modelEntry) string { return e.model.ID }, func(e modelEntry) {
		if e.group != "" {
			over := float32(panelPad / 2)
			if e.after {
				over += panelPad
			}
			a.providerLabel(e.group, over)
		}
		id := e.model.ID
		inUse := func() bool { return a.model() == id }
		row := a.menuRow("model-"+id, ui.Untrack(func() string { return a.modelName(id) }), inUse)
		if ui.Untrack(inUse) {
			row.AutoFocus()
		}
		row.OnClick(func() {
			a.pickedModel.Set(id)
			a.modelOpen.Set(false)
		})
	})
}

// providersOffered counts the providers of the models offered.
func providersOffered(offered []contract.ModelInfo) int {
	seen := map[string]bool{}
	for _, m := range offered {
		seen[m.Provider] = true
	}
	return len(seen)
}

// menuPad is the room left and right of a row of a panel.
const menuPad = 10
