package window

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The sizes of the model selector, in points.
const (
	// selectorWidth is the width of the selector's panel, selectorTall the
	// tallest its rows get before they scroll, and providerWidth the most room
	// the provider's name takes in the model's button: a longer name is cut.
	selectorWidth = 340
	selectorTall  = 360
	providerWidth = 120
)

// providerCutSlack adds a fraction of a point to ShapeText's truncated width
// so floating-point rounding never drops one more glyph when laying out again.
const providerCutSlack = 0.05

// providerLabelAttrs are the text attributes ShapeText uses to measure the
// provider name inside modelButton at providerWidth.
var providerLabelAttrs = style.Of(style.FontSize(sizeUI), style.SingleLine(true))

// tellModel gives b, the button of the model, a tip while the footer has no room for
// all there is to say of the model: its name, and its provider or the plan.
func (p *modelPicker) tellModel(b ui.Element, showProvider, showPlan func() bool) {
	cut := b.Truncated()
	b.Tooltip(func() string {
		shown := showProvider
		if p.onPlan() {
			shown = showPlan
		}
		if shown() && !cut.Get() {
			return ""
		}
		return p.modelTip()
	})
}

// modelButton builds the control that names the model of the next Run after
// its provider, and the panel that changes it. The button is its words, with
// no chevron: the ground under the pointer says it opens.
func (p *modelPicker) modelButton(showProvider, showPlan func() bool) {
	b := footerButton("model", p.modelOpen).Style(style.MinWidth(0))
	p.tellModel(b, showProvider, showPlan)
	b.Children(func() {
		ctx := ui.Current()
		ui.Row().Style(style.Gap(gapTight), style.MinWidth(0)).Children(func() {
			ui.Show(func() bool {
				return p.modelLabel().provider != "" && showProvider()
			}, func() {
				ui.Text(func() string { return p.modelLabel().provider }).
					Style(style.TextColor(colors.muted), style.SingleLine(true), style.MaxWidth(providerWidth), style.Shrink(1), style.MinWidth(0),
						style.Width(func() style.Length {
							provider := p.modelLabel().provider
							if provider == "" {
								return style.Auto
							}
							if l := ctx.ShapeText(provider, providerLabelAttrs, providerWidth); l.Truncated {
								return style.Px(min(l.Width+providerCutSlack, providerWidth))
							}
							return style.Auto
						}))
				ui.Text("/").Style(style.TextColor(colors.muted), style.NoShrink(true))
			})
			ui.Text(func() string { return p.modelLabel().name }).
				Style(style.TextColor(colors.text2), style.SingleLine(true), style.MinWidth(0))
		})
	})
	b.OnClick(func() {
		p.modelOpen.Set(!p.modelOpen.Peek())
	})
	p.popups.popover(b, p.modelOpen, func(panel ui.Element) {
		floating(panel, radiusPanel).Style(style.Margin(panelGap, 0), style.Width(selectorWidth), panelMotion)
		p.fillPanel(panel)
	})
}

// footerButton is a button of the composer's footer whose ground stays while
// the panel open says shows.
func footerButton(key string, open *ui.Signal[bool]) ui.Element {
	return ui.ButtonBase().Key(key).Style(style.Height(controlHeight), style.Radius(radiusControl), style.FontSize(sizeUI),
		style.Padding(0, padControl, 0, padControl), style.When(open, style.Background(colors.fill)), ground)
}

// modelEntry is one row of the selector: a model and its name, and the name of
// its provider when the row opens the provider's group. after says the group
// comes after the models of another provider.
type modelEntry struct {
	model contract.ModelInfo
	name  string
	group string
	after bool
}

// pick makes the next Run use a model, and closes the panel.
func (p *modelPicker) pick(id string) {
	p.pickedModel.Set(id)
	p.modelOpen.Set(false)
}

// providersOffered counts the providers of the models offered.
func providersOffered(offered []contract.ModelInfo) int {
	seen := map[string]bool{}
	for _, m := range offered {
		seen[m.Provider] = true
	}
	return len(seen)
}
