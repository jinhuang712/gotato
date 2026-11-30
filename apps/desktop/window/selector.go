package window

import (
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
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
func (a *App) modelButton(c *ui.Context) {
	b := ui.ButtonBase(c.Key("model")).Height(controlHeight).PaddingX(padControl).Radius(radiusControl).
		FontSize(sizeUI).Tooltip("Model and effort")
	if !a.ground(b) && a.modelOpen {
		b.Background(a.look.fill)
	}
	b.Children(func() {
		ui.Row(c).Gap(gapTight).Children(func() {
			name, effort := a.modelLabel()
			ui.Text(c, name).TextColor(a.look.text2).SingleLine()
			ui.Text(c, effort).TextColor(a.look.muted).SingleLine()
			ui.Icon(c, iconDown).Size(iconSize-3, iconSize-3).TextColor(a.look.muted)
		})
	})
	if b.Clicked() {
		a.modelOpen = !a.modelOpen
		a.panelFresh = a.modelOpen
	}
	ui.PopoverBase(c, b, &a.modelOpen, func(panel ui.Element) {
		a.floating(panel, radiusBlock).Margin(panelGap, 0).Padding(panelPad).Width(selectorWidth).
			Transition(panelMotion).FocusGroup(ui.Vertical)
		a.modelPanel(c)
	})
}

// panelMotion is how a panel opens from its button and closes back into
// it: it fades in as it comes a little way out of the button, and fades
// out the way it came, a little faster.
var panelMotion = ui.ElementTransition{
	Duration:     panelTime,
	ExitDuration: panelExitTime,
	Enter:        &ui.Motion{Y: -panelRise, Scale: panelScale, Flip: true},
	Exit:         &ui.Motion{Y: -panelRise, Scale: panelScale, Flip: true},
}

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
func (a *App) modelPanel(c *ui.Context) {
	a.modelRows(c)
	efforts := a.modelEfforts()
	if len(efforts) == 0 {
		return
	}
	ui.Box(c).Height(1).Margin(panelPad, 0).Background(a.look.line)
	a.label(c, "Effort").Padding(panelPad/2, menuPad)
	a.efforts(c, efforts)
}

// modelRows builds a row for each model offered, under the name of its
// provider when more than one provider offers them.
func (a *App) modelRows(c *ui.Context) {
	grouped, provider := a.providersOffered() > 1, ""
	for _, m := range a.catalog.Models {
		if grouped && m.Provider != provider {
			a.providerLabel(c, m.Provider, provider)
			provider = m.Provider
		}
		var mark *ui.SVG
		if m.ID == a.model() {
			mark = iconCheck
		}
		row := a.menuRow(c, "model-"+m.ID, a.modelName(m.ID), mark)
		if mark != nil && a.panelFresh {
			row.Focus()
			a.panelFresh = false
		}
		if row.Clicked() {
			a.pickedModel, a.modelOpen = m.ID, false
		}
	}
}

// providerLabel names a provider over its models; a group after the
// models of another provider stands apart from them.
func (a *App) providerLabel(c *ui.Context, name, after string) {
	top := float32(panelPad / 2)
	if after != "" {
		top += panelPad
	}
	a.label(c.Key("provider-"+name), name).Padding(top, menuPad, panelPad/2, menuPad)
}

// providersOffered counts the providers of the models offered.
func (a *App) providersOffered() int {
	seen := map[string]bool{}
	for _, m := range a.catalog.Models {
		seen[m.Provider] = true
	}
	return len(seen)
}

// menuPad is the room left and right of a row of a panel.
const menuPad = 10

// menuRow builds one row of a panel: a label, with a mark at its end when
// one is given.
func (a *App) menuRow(c *ui.Context, key, label string, mark *ui.SVG) ui.Element {
	row := ui.ButtonBase(c.Key(key)).Height(menuRow).PaddingX(menuPad).Radius(radiusControl - 2).
		FontSize(sizeUI).TextColor(a.look.text).FocusRing(false)
	a.rowGround(row)
	row.Children(func() {
		ui.Row(c).FillWidth().Gap(gapLoose).Children(func() {
			ui.Text(c, label).SingleLine().Grow(1).MinWidth(0)
			if mark != nil {
				ui.Icon(c, mark).Size(iconSize, iconSize).TextColor(a.look.text2)
			}
		})
	})
	return row
}

// efforts builds the row of the model's efforts as one segmented control,
// whose thumb slides to the effort chosen.
func (a *App) efforts(c *ui.Context, efforts []string) {
	chosen := 0
	for i, e := range efforts {
		if e == a.effort() {
			chosen = i
		}
	}
	before := chosen
	seg := ui.SegmentedBase(c, &chosen, len(efforts))
	seg.Track.Padding(2).Radius(radiusControl).Background(a.look.fill).Label("Effort").Children(func() {
		for i, e := range efforts {
			a.effortSegment(c, seg.Segment(i), effortName(e), i, chosen)
		}
	})
	seg.Track.FillEqually()
	if chosen != before {
		a.pickedEffort = efforts[chosen]
	}
}

// effortSegment builds the effort at index at of the segmented control,
// of which chosen is the one chosen. The chosen one holds the thumb, which
// slides to it from the one chosen before.
func (a *App) effortSegment(c *ui.Context, s ui.Element, name string, at, chosen int) {
	s.Height(menuRow - 4).Radius(radiusControl - 2).Center().FontSize(sizeCaption).TextColor(a.look.text2)
	if at == chosen {
		s.TextColor(a.look.text)
	}
	s.Children(func() {
		if at == chosen {
			ui.Box(c.Key("thumb")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Radius(radiusControl-2).
				Background(a.look.raised).Shadow(0, 0, 0, hairline, a.look.line2).ZIndex(-1).Transition(thumbMotion)
		}
		ui.Text(c, name).SingleLine()
	})
}

// thumbMotion slides the effort's thumb from the effort it left to the
// one chosen.
var thumbMotion = ui.ElementTransition{Match: effortThumb{}, Duration: foldTime}

// effortThumb is the identity the effort's thumb keeps as it slides.
type effortThumb struct{}

// model is the model the next Run uses: the one picked here, else the one
// the conversation used last, else the Daemon's default.
func (a *App) model() string {
	if a.pickedModel != "" {
		return a.pickedModel
	}
	if s, ok := a.session(a.selected); ok && s.Model != "" {
		return s.Model
	}
	return a.catalog.DefaultModel
}

// effort is the effort the next Run uses, chosen as model is, among the
// efforts the model takes: none when it takes none.
func (a *App) effort() string {
	want := a.catalog.DefaultEffort
	if a.pickedEffort != "" {
		want = a.pickedEffort
	} else if s, ok := a.session(a.selected); ok && s.Effort != "" {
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
