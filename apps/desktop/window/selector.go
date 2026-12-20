package window

import (
	"slices"
	"time"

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
	ui.PopoverBase(b, a.modelOpen, func(panel ui.Element) {
		a.floating(panel, radiusPanel).Style(style.Margin(panelGap, 0), style.Padding(panelPad), style.Width(selectorWidth), panelMotion).
			FocusGroup(ui.Vertical)
		a.modelRows()
	})
}

// modelTip keeps the provider and plan available when the footer narrows.
func (a *App) modelTip() string {
	provider, name := a.modelLabel()
	if a.onPlan() {
		return name + " · " + lineOnPlan
	}
	if provider != "" {
		return provider + " / " + name
	}
	return name
}

// footerButton is a button of the composer's footer whose ground stays while
// the panel open says shows.
func footerButton(key string, open *ui.Signal[bool]) ui.Element {
	return ui.ButtonBase().Key(key).Style(style.Height(controlHeight), style.Padding(0, padControl, 0, padControl), style.Radius(radiusControl), style.FontSize(sizeUI), style.When(open, style.Background(colors.fill)), ground)
}

// effortWidth is the width of the menu of the efforts, in points.
const effortWidth = 170

// effortButton builds the control that names the effort of the next Run, and
// the menu that changes it. The menu lists only the efforts the model takes.
// A model that takes one effort shows it as words alone, since there is
// nothing to choose, and one that takes none shows nothing.
func (a *App) effortButton() {
	ui.Show(func() bool { return len(a.modelEfforts()) > 1 }, a.effortMenuButton, func() {
		ui.Show(func() bool { return len(a.modelEfforts()) == 1 }, a.effortWords)
	})
}

// effortMenuButton builds the button of the efforts and its menu.
func (a *App) effortMenuButton() {
	closeWithButton(a.effortOpen)
	b := footerButton("effort", a.effortOpen).Style(footerMotion).Tooltip("Effort")
	b.Children(a.effortLabel)
	b.OnClick(func() {
		a.effortOpen.Set(!a.effortOpen.Peek())
	})
	ui.PopoverBase(b, a.effortOpen, func(panel ui.Element) {
		a.floating(panel, radiusPanel).Style(style.Margin(panelGap, 0), style.Padding(panelPad), style.Width(effortWidth), panelMotion).
			FocusGroup(ui.Vertical)
		ui.For(a.modelEfforts, func(e string) string { return e }, a.effortRow)
	})
}

// effortWords names the one effort a model takes where its button would
// stand, with no ground under the pointer.
func (a *App) effortWords() {
	ui.Box().Key("effort-words").Style(style.Height(controlHeight), style.Padding(0, padControl, 0, padControl), style.FontSize(sizeUI), style.Justify(style.Center), footerMotion).
		Tooltip("Effort").Children(a.effortLabel)
}

// effortLabel is the effort of the next Run, as a word, muted and leaning a
// little, so that it reads apart from the model's name beside it.
func (a *App) effortLabel() {
	ui.Text(func() string { return effortName(a.effort()) }).Style(style.TextColor(a.look.muted), style.Skew(effortLean, 0), style.SingleLine(true))
}

// effortLean is how far the effort's word leans to the right, in degrees.
// The font's italic leans further than the maintainer wanted.
const effortLean = -4

// footerMotion is how a control of the composer's footer comes and goes, as a
// model that takes efforts or none is picked: it fades, also with less
// motion asked for. It does not slide as the model's name before it takes
// another width, since the name takes it at once and a control sliding
// after it would cross it. footerSlide adds the slide to what stands after
// the effort, which moves into the room the effort leaves.
var (
	footerMotion = style.Of(
		style.Enter(style.Opacity(0)),
		style.Exit(style.Opacity(0)),
		ui.Animate(&ui.Transition{Animation: fadeMotion, Opacity: true, ExitDuration: footerLeaves}),
	)
	footerSlide = style.Of(
		style.Enter(style.Opacity(0)),
		style.Exit(style.Opacity(0)),
		ui.Animate(&ui.Transition{Animation: foldMotion, Opacity: true, Position: true, ExitDuration: footerLeaves}),
	)
)

// footerLeaves is how long a control of the footer takes to fade away.
const footerLeaves = 120 * time.Millisecond

// effortRow builds the row of one effort, which takes the focus as the menu
// opens while it is the effort in use. Picking it closes the menu.
func (a *App) effortRow(effort string) {
	inUse := func() bool { return a.effort() == effort }
	row := a.menuRow("effort-"+effort, effortName(effort), inUse)
	if ui.Untrack(inUse) {
		row.AutoFocus()
	}
	row.OnClick(func() {
		a.pickedEffort.Set(effort)
		a.effortOpen.Set(false)
	})
}

// panelMotion is how a panel opens from its button and closes back into
// it: it fades in as it comes a little way out of the button, and fades
// out the way it came, a little faster.
var panelMotion = style.Of(
	ui.Animate(&ui.Transition{
		Animation:    ui.Animation{Duration: panelTime, Ease: ui.EaseOut},
		ExitDuration: panelExitTime,
		Flip:         true,
		Colors:       true, Opacity: true, Radius: true, Shadow: true, Pose: true, Position: true, Size: true,
	}),
	style.Enter(style.Opacity(0), style.Y(-panelRise), style.Scale(panelScale)),
	style.Exit(style.Opacity(0), style.Y(-panelRise), style.Scale(panelScale)),
)

// How a panel opens: over panelTime, from panelRise points nearer its
// button and at panelScale of its size; it closes over panelExitTime.
const (
	panelTime     = 160 * time.Millisecond
	panelExitTime = 110 * time.Millisecond
	panelRise     = 6
	panelScale    = 0.98
)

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

// providerLabel names a provider over its models, with over points of room
// over the name: a group after the models of another provider stands apart
// from them.
func (a *App) providerLabel(name string, over float32) {
	a.label(name).Key("provider-" + name).Style(style.Padding(over, menuPad, panelPad/2, menuPad))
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

// menuRow builds one row of a panel: a label, with a check mark at its end
// while marked, when marked is given.
func (a *App) menuRow(key, label string, marked func() bool) ui.Element {
	return ui.ButtonBase().Key(key).Style(style.Height(menuRow), style.Padding(0, menuPad, 0, menuPad), style.Radius(radiusPick), style.FontSize(sizeUI), style.TextColor(a.look.text), rowGround).FocusRing(false).
		Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(gapLoose)).Children(func() {
				ui.Text(label).Style(style.SingleLine(true), style.Grow(1), style.MinWidth(0))
				if marked != nil {
					ui.Show(marked, func() {
						ui.Icon(iconCheck).Style(style.Width(iconSize), style.Height(iconSize), style.TextColor(a.look.text2))
					})
				}
			})
		})
}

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
