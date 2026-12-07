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

// modelButton builds the control that names the model and effort of the next
// Run, and the panel that changes them.
func (a *App) modelButton() {
	b := ui.ButtonBase().Key("model").Style(style.Height(controlHeight), style.Padding(0, padControl, 0, padControl), style.Radius(radiusControl), style.FontSize(sizeUI), style.When(a.modelOpen, style.Background(a.look.fill)), ground).Tooltip("Model and effort")
	b.Children(func() {
		ui.Row().Style(style.Gap(gapTight)).Children(func() {
			ui.Text(func() string {
				name, _ := a.modelLabel()
				return name
			}).Style(style.TextColor(a.look.text2), style.SingleLine(true))
			ui.Text(func() string {
				_, effort := a.modelLabel()
				return effort
			}).Style(style.TextColor(a.look.muted), style.SingleLine(true))
			ui.Icon(iconDown).Style(style.Width(iconSize-3), style.Height(iconSize-3), style.TextColor(a.look.muted))
		})
	})
	b.OnClick(func() {
		a.modelOpen.Set(!a.modelOpen.Peek())
	})
	ui.PopoverBase(b, a.modelOpen, func(panel ui.Element) {
		a.floating(panel, radiusBlock).Style(style.Margin(panelGap, 0), style.Padding(panelPad), style.Width(selectorWidth), panelMotion).
			FocusGroup(ui.Vertical)
		a.modelPanel()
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

// modelPanel builds the selector's content: the models, then the efforts
// of the chosen model, when it takes any. Picking a model closes the panel;
// the effort is changed in place.
func (a *App) modelPanel() {
	a.modelRows()
	ui.DynamicOn(a.model, func(string) {
		efforts := ui.Untrack(a.modelEfforts)
		if len(efforts) == 0 {
			return
		}
		ui.Box().Style(style.Height(1), style.Margin(panelPad, 0), style.Background(a.look.line))
		a.label("Effort").Style(style.Padding(panelPad/2, menuPad))
		a.efforts(efforts)
	})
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
	return ui.ButtonBase().Key(key).Style(style.Height(menuRow), style.Padding(0, menuPad, 0, menuPad), style.Radius(radiusControl-2), style.FontSize(sizeUI), style.TextColor(a.look.text), rowGround).FocusRing(false).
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

// efforts builds the row of the model's efforts as one segmented control,
// whose thumb slides to the effort chosen. Choosing one picks it for the
// next Run.
func (a *App) efforts(efforts []string) {
	chosen := ui.NewSignal(max(0, slices.Index(efforts, ui.Untrack(a.effort))))
	seg := ui.SegmentedBase(chosen)
	seg.Group.Style(style.Width(style.Fill), style.Padding(2), style.Radius(radiusControl), style.Background(a.look.fill)).Label("Effort").Children(func() {
		for i, e := range efforts {
			a.effortSegment(seg.Segment(), effortName(e), func() bool { return chosen.Get() == i })
		}
	})
	ui.Watch(chosen.Get, func(i, _ int) {
		if efforts[i] != a.effort() {
			a.pickedEffort.Set(efforts[i])
		}
	})
}

// effortSegment builds one effort of the segmented control, which holds the
// thumb while chosen says so; the thumb slides to it from the one chosen
// before.
func (a *App) effortSegment(seg ui.Element, name string, chosen func() bool) {
	seg.Style(style.Width(0), style.Grow(1), style.MaxLines(1), style.Height(menuRow-4), style.Radius(radiusControl-2), style.Align(style.Center), style.Justify(style.Center),
		style.FontSize(sizeCaption), style.TextColor(a.look.text2), style.Checked(style.TextColor(a.look.text))).
		Children(func() {
			ui.Show(chosen, func() {
				ui.Box().Key("thumb").Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Radius(radiusControl-2), style.Background(a.look.raised),
					style.Shadow(style.BoxShadow{Spread: hairline, Color: a.look.line2}), style.ZIndex(-1), thumbMotion)
			})
			ui.Text(name).Style(style.SingleLine(true))
		})
}

// thumbMotion slides the effort's thumb from the effort it left to the
// one chosen.
var thumbMotion = ui.Animate(&ui.Transition{Match: effortThumb{}, Animation: foldMotion, Position: true, Size: true, Colors: true, Shadow: true})

// effortThumb is the identity the effort's thumb keeps as it slides.
type effortThumb struct{}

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

// modelLabel names the model and the effort of the next Run, as the person
// reads them.
func (a *App) modelLabel() (name, effort string) {
	if a.model() == "" {
		return "No model", ""
	}
	return a.modelName(a.model()), effortName(a.effort())
}
