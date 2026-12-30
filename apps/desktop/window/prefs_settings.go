package window

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// ErrInvalidSetting reports an unknown preference, invalid choice or conflicting shortcut.
var ErrInvalidSetting = errors.New("invalid setting")

// The names of the settings that are no row of windowSettings, beside
// detailsSetting: a card, their order, and the chord of an action.
const (
	cardSetting   = "cards"
	orderSetting  = "order"
	keymapSetting = "keymap"
)

// Settings returns effective window preferences without private conversation state.
func Settings(path string) (map[string]any, error) {
	p, err := readPrefs(path)
	if err != nil {
		return nil, err
	}
	return p.settings(), nil
}

// Configure applies edits and resets in one write. Unrelated preferences and
// conversation state stay intact.
func Configure(path string, edits map[string]string, resets ...string) error {
	return updatePrefs(path, func(p *Prefs) error {
		return applySettings(p, edits, resets)
	})
}

// SettingsHelp lists the names that Configure takes, each with its values, one
// line each. Settings of the same values that follow each other share a line.
func SettingsHelp() string {
	var help strings.Builder
	line := func(names, values string) { fmt.Fprintf(&help, "  %-11s  %s\n", names, values) }
	for i := 0; i < len(windowSettings); {
		names, values := windowSettings[i].name, windowSettings[i].values()
		for i++; i < len(windowSettings) && windowSettings[i].values() == values; i++ {
			names += ", " + windowSettings[i].name
		}
		line(names, values)
	}
	line(detailsSetting, noDetails+", or any of "+allDetails.String())
	line(cardSetting+".NAME", "sidebar.small, sidebar.medium, sidebar.large,")
	line("", "composer.small or composer.large")
	line(cardSetting+"."+orderSetting, "all card names, comma-separated in display order")
	line(keymapSetting+".ACTION", "chord, or an empty string to unbind")
	return help.String()
}

func applySettings(p *Prefs, edits map[string]string, resets []string) error {
	for _, name := range resets {
		if !resetSetting(p, name) {
			return fmt.Errorf("%w: unknown name %q", ErrInvalidSetting, name)
		}
	}
	for name, value := range edits {
		if !setSetting(p, name, value) {
			return fmt.Errorf("%w: %s cannot be %q", ErrInvalidSetting, name, value)
		}
	}
	// [CONTRACT] Check the final bindings together so two keys can trade places.
	if _, err := bindings(p.Keymap); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidSetting, err)
	}
	return nil
}

// settings are the settings in effect, by name.
func (p Prefs) settings() map[string]any {
	values := map[string]any{}
	for _, s := range windowSettings {
		values[s.name] = s.slot.read(p)
		if _, text := values[s.name].(string); text {
			values[s.name] = s.value(p)
		}
	}
	values[detailsSetting] = p.sideDetails().String()
	for id, b := range p.activeKeys() {
		values[keymapSetting+"."+string(id)] = b.name
	}
	var order []string
	for _, c := range p.layout() {
		values[cardSetting+"."+c.Name] = c.Place + "." + c.Size
		order = append(order, c.Name)
	}
	values[cardSetting+"."+orderSetting] = strings.Join(order, ",")
	return values
}

// setSetting gives the setting of a name another value, and is false for a name
// or a value it does not know. A chord is checked with the others.
func setSetting(p *Prefs, name, value string) bool {
	if id, ok := strings.CutPrefix(name, keymapSetting+"."); ok {
		put(&p.Keymap, id, value)
		return true
	}
	if card, ok := strings.CutPrefix(name, cardSetting+"."); ok {
		return setCardSetting(p, card, value)
	}
	if name == detailsSetting {
		return setDetails(p, value)
	}
	s, ok := settingOf(name)
	return ok && s.set(p, value)
}

// resetSetting gives the setting of a name its default back, or all the chords
// or all the cards.
func resetSetting(p *Prefs, name string) bool {
	switch name {
	case keymapSetting:
		p.Keymap = nil
		return true
	case cardSetting:
		p.Cards = nil
		return true
	}
	usual, ok := defaultPrefs().settings()[name]
	if !ok {
		return false
	}
	if id, ok := strings.CutPrefix(name, keymapSetting+"."); ok {
		delete(p.Keymap, id)
		return true
	}
	return setSetting(p, name, fmt.Sprint(usual))
}

func setCardSetting(p *Prefs, name, value string) bool {
	if name == orderSetting {
		return orderCards(p, strings.Split(value, ","))
	}
	place, size, _ := strings.Cut(value, ".")
	if !knownCard(name) || !slices.Contains(cardSizes[place], size) {
		return false
	}
	putCard(p, CardPref{Name: name, Place: place, Size: size})
	return true
}

func orderCards(p *Prefs, order []string) bool {
	if len(order) != len(cardDeck()) {
		return false
	}
	cards := make([]CardPref, 0, len(order))
	for _, name := range order {
		if !knownCard(name) || slices.ContainsFunc(cards, named(name)) {
			return false
		}
		cards = append(cards, p.card(name))
	}
	p.Cards = cards
	return true
}
