package window

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

// choice is one value of a setting, the word the window writes for it, and what
// builds the mark that stands beside the word, where the setting has marks.
type choice struct {
	value, label string
	mark         func()
}

// setting is a preference of a few values: its name in gotato config, its title
// in the window, the values it takes in the order they are offered, the one of a
// person who chose none, and where Prefs keeps it.
type setting struct {
	name, title string
	choices     []choice
	usual       string
	slot        prefSlot
}

// prefSlot is a field of Prefs that a setting is kept in. read gives it as the
// kind of value it is, and write takes it as gotato config does, and is false
// for what is no value of that kind.
type prefSlot struct {
	read  func(p Prefs) any
	write func(p *Prefs, value string) bool
}

// The values of a setting that is a switch.
const (
	switchOn  = "true"
	switchOff = "false"
)

func textSlot(field func(p *Prefs) *string) prefSlot {
	return prefSlot{func(p Prefs) any { return *field(&p) }, func(p *Prefs, value string) bool {
		*field(p) = value
		return true
	}}
}

func switchSlot(field func(p *Prefs) *bool) prefSlot {
	return prefSlot{func(p Prefs) any { return *field(&p) }, func(p *Prefs, value string) bool {
		*field(p) = value == switchOn
		return value == switchOn || value == switchOff
	}}
}

func numberSlot(field func(p *Prefs) *float32) prefSlot {
	return prefSlot{func(p Prefs) any { return *field(&p) }, func(p *Prefs, value string) bool {
		number, err := strconv.ParseFloat(value, 32)
		*field(p) = float32(number)
		return err == nil
	}}
}

// The settings of the Appearance page.
var (
	lookTheme = setting{"theme", "Theme", []choice{
		{themeSystem, "System", iconMark(iconTheme)}, {themeLight, "Light", iconMark(iconSun)}, {themeDark, "Dark", iconMark(iconMoon)},
	}, themeSystem, textSlot(func(p *Prefs) *string { return &p.Theme })}
	lookText = setting{"text_size", "Text size", []choice{
		{textSmall, "Small", letterOf(letterSmall)}, {textDefault, "Default", letterOf(letterUsual)}, {textLarge, "Large", letterOf(letterLarge)},
	}, textDefault, textSlot(func(p *Prefs) *string { return &p.TextSize })}
	lookWrap = setting{"wrap_code", "Long code lines", []choice{
		{switchOff, "Scroll", iconMark(iconScroll)}, {switchOn, "Wrap", iconMark(iconWrap)},
	}, switchOn, switchSlot(func(p *Prefs) *bool { return &p.WrapCode })}
	lookDetail = setting{"detail", "Tool calls", []choice{
		{detailBrief, "Brief", iconMark(iconDetailBrief)}, {detailDefault, "Default", iconMark(iconDetailDefault)},
		{detailVerbose, "Verbose", iconMark(iconDetailVerbose)},
	}, detailDefault, textSlot(func(p *Prefs) *string { return &p.Detail })}
	// lookSettings are the settings in the order the page shows them.
	lookSettings = []setting{lookTheme, lookText, lookWrap, lookDetail}
)

// The settings of the sidebar's view.
var (
	viewGroup = setting{"side_group", "Group by", groupings, groupFolder, textSlot(func(p *Prefs) *string { return &p.SideGroup })}
	viewSort  = setting{"side_sort", "Sort by", sortings, sortRecent, textSlot(func(p *Prefs) *string { return &p.SideSort })}
	viewShow  = setting{"side_show", "Show", showings, showAll, textSlot(func(p *Prefs) *string { return &p.SideShow })}
	viewSize  = setting{"side_size", "Size", sideSizes, sideUsual, textSlot(func(p *Prefs) *string { return &p.SideSize })}
	// viewSettings are the settings in the order the help of gotato config lists them.
	viewSettings = []setting{viewGroup, viewSort, viewShow, viewSize}
)

// windowSettings are the settings of a few values, in the order the help of
// gotato config lists them.
var windowSettings = append([]setting{
	lookTheme, lookText,
	{name: "zoom", choices: zoomChoices(), usual: "1", slot: numberSlot(func(p *Prefs) *float32 { return &p.Zoom })},
	lookDetail, lookWrap,
	{name: "suggest_size", choices: lookWrap.choices, usual: switchOn, slot: switchSlot(func(p *Prefs) *bool { return &p.SuggestSize })},
	{name: "side_fit", choices: lookWrap.choices, usual: switchOff, slot: switchSlot(func(p *Prefs) *bool { return &p.SideFit })},
}, viewSettings...)

// zoomChoices are the zooms as values of a setting.
func zoomChoices() []choice {
	choices := make([]choice, len(zooms))
	for i, z := range zooms {
		choices[i].value = fmt.Sprint(z)
	}
	return choices
}

// settingOf finds a setting by its name.
func settingOf(name string) (setting, bool) {
	i := slices.IndexFunc(windowSettings, func(s setting) bool { return s.name == name })
	if i < 0 {
		return setting{}, false
	}
	return windowSettings[i], true
}

// at is the place of a value among the choices, and -1 for one they lack.
func (s setting) at(value string) int {
	return slices.IndexFunc(s.choices, func(c choice) bool { return c.value == value })
}

// value is what p chooses for the setting: its usual value when p chooses none
// that the window knows.
func (s setting) value(p Prefs) string {
	if kept := fmt.Sprint(s.slot.read(p)); s.at(kept) >= 0 {
		return kept
	}
	return s.usual
}

// set chooses a value in p. It is false, and leaves p as it was, for one that
// the choices lack.
func (s setting) set(p *Prefs, value string) bool {
	next := *p
	// A number is written in more ways than one, so what was read of it is looked for.
	if !s.slot.write(&next, value) || s.at(fmt.Sprint(s.slot.read(next))) < 0 {
		return false
	}
	*p = next
	return true
}

// labelIn is the word for what p chooses.
func (s setting) labelIn(p Prefs) string { return s.choices[s.at(s.value(p))].label }

// values lists the values as the help writes them.
func (s setting) values() string {
	if _, isSwitch := s.slot.read(Prefs{}).(bool); isSwitch {
		return switchOn + " | " + switchOff
	}
	values := make([]string, len(s.choices))
	for i, c := range s.choices {
		values[i] = c.value
	}
	return strings.Join(values, " | ")
}

// choose keeps a value of a setting, which the window follows at once.
func (ps *preferences) choose(s setting, value string) {
	if s.value(ps.Peek()) != value {
		ps.change(func(p *Prefs) { s.set(p, value) })
	}
}

// chosen is the place of the value chosen among those of a setting, as the
// signal of a control, which follows the preference and sets it.
func (ps *preferences) chosen(s setting) *ui.Signal[int] {
	at := func() int { return s.at(s.value(ps.Get())) }
	chosen := ui.NewSignal(ui.Untrack(at))
	ui.Watch(at, func(i, _ int) { chosen.Set(i) })
	ui.Watch(chosen.Get, func(i, _ int) { ps.choose(s, s.choices[i].value) })
	return chosen
}
