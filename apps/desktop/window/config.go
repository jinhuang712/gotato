package window

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// ErrInvalidSetting reports an unknown preference, invalid choice or conflicting shortcut.
var ErrInvalidSetting = errors.New("invalid setting")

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
		return p.applySettings(edits, resets)
	})
}

func (p *Prefs) applySettings(edits map[string]string, resets []string) error {
	for _, key := range resets {
		if !p.resetSetting(key) {
			return fmt.Errorf("%w: unknown name %q", ErrInvalidSetting, key)
		}
	}
	for key, value := range edits {
		if !p.setSetting(key, value) {
			return fmt.Errorf("%w: %s cannot be %q", ErrInvalidSetting, key, value)
		}
	}
	// [CONTRACT] Check the final bindings together so two keys can trade places.
	if _, err := bindings(p.Keymap); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidSetting, err)
	}
	return nil
}

func (p *Prefs) resetSetting(key string) bool {
	switch key {
	case "keymap":
		p.Keymap = nil
	case "cards":
		p.Cards = nil
	default:
		value, ok := defaultPrefs().settings()[key]
		if !ok {
			return false
		}
		if id, ok := strings.CutPrefix(key, "keymap."); ok {
			delete(p.Keymap, id)
			return true
		}
		return p.setSetting(key, fmt.Sprint(value))
	}
	return true
}

// sideFields pairs a public preference name with its existing window choices.
var sideFields = map[string]viewSetting{
	"side_group": viewGroup, "side_sort": viewSort, "side_show": viewShow, "side_size": viewSize,
}

func (p Prefs) settings() map[string]any {
	values := map[string]any{
		"theme": p.Theme, "text_size": p.TextSize, "detail": p.Detail,
		"wrap_code": p.WrapCode, "zoom": p.Zoom, "suggest_size": p.SuggestSize, "side_fit": p.SideFit,
	}
	for name, view := range sideFields {
		values[name] = view.value(p)
	}
	for id, b := range p.activeKeys() {
		values["keymap."+id] = b.name
	}
	var order []string
	for _, c := range p.layout() {
		values["cards."+c.Name] = c.Place + "." + c.Size
		order = append(order, c.Name)
	}
	values["cards.order"] = strings.Join(order, ",")
	return values
}

func (p *Prefs) setSetting(key, value string) bool {
	if id, ok := strings.CutPrefix(key, "keymap."); ok {
		if p.Keymap == nil {
			p.Keymap = make(map[string]string)
		}
		p.Keymap[id] = value
		return true
	}
	if name, ok := strings.CutPrefix(key, "cards."); ok {
		return p.setCardSetting(name, value)
	}
	if view, ok := sideFields[key]; ok {
		*view.field(p) = known(view.choices, value, "")
		return *view.field(p) != ""
	}
	return p.setAppearance(key, value)
}

func (p *Prefs) setAppearance(key, value string) bool {
	switch key {
	case "theme":
		p.Theme = value
		return slices.Contains(themes, value)
	case "text_size":
		p.TextSize = value
		return slices.Contains(textSizes, value)
	case "detail":
		p.Detail = value
		return slices.Contains(details, value)
	case "zoom":
		z, err := strconv.ParseFloat(value, 32)
		p.Zoom = float32(z)
		return err == nil && slices.Contains(zooms, p.Zoom)
	case "wrap_code", "suggest_size", "side_fit":
		field := map[string]*bool{"wrap_code": &p.WrapCode, "suggest_size": &p.SuggestSize, "side_fit": &p.SideFit}[key]
		*field = value == "true"
		return value == "true" || value == "false"
	}
	return false
}

func (p *Prefs) setCardSetting(name, value string) bool {
	if name == "order" {
		return p.orderCards(strings.Split(value, ","))
	}
	place, size, _ := strings.Cut(value, ".")
	if !slices.Contains(cardNames, name) || !slices.Contains(cardSizes[place], size) {
		return false
	}
	p.Cards = p.layout()
	p.Cards[slices.IndexFunc(p.Cards, named(name))] = CardPref{Name: name, Place: place, Size: size}
	return true
}

func (p *Prefs) orderCards(order []string) bool {
	if len(order) != len(cardNames) {
		return false
	}
	cards := make([]CardPref, 0, len(order))
	for _, name := range order {
		if !slices.Contains(cardNames, name) || slices.ContainsFunc(cards, named(name)) {
			return false
		}
		cards = append(cards, p.card(name))
	}
	p.Cards = cards
	return true
}
