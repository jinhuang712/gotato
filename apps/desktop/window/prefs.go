package window

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// Prefs are how the person likes the window to look and what it suggests. They
// are kept as JSON in the file Config.PrefsPath names.
type Prefs struct {
	// Theme is "system", "light" or "dark".
	Theme string `json:"theme"`
	// TextSize is "small", "default" or "large": the size of the
	// conversation's text and code, not of the controls.
	TextSize string `json:"text_size"`
	// WrapCode wraps the long lines of a code block rather than scrolling
	// them sideways. It is on until the person turns it off.
	WrapCode bool `json:"wrap_code"`
	// SuggestSize lets the window suggest a size past which conversations are
	// compacted. It is on until the person turns it off.
	SuggestSize bool `json:"suggest_size"`
	// SizesPutAway are the models whose suggestion the person put away.
	SizesPutAway []string `json:"sizes_put_away,omitempty"`
	// Cards are the cards the person moved or gave another size.
	Cards []CardPref `json:"cards,omitempty"`
	// SideGroup, SideSort and SideShow are how the sidebar groups, orders
	// and filters the conversations: a value of groupings, sortings and
	// showings. One that is empty or unknown is the first of its list.
	SideGroup string `json:"side_group"`
	SideSort  string `json:"side_sort"`
	SideShow  string `json:"side_show"`
	// Folded are the folders whose group the sidebar shows folded.
	Folded []string `json:"folded,omitempty"`
}

// The values of Prefs.Theme and Prefs.TextSize, in the order the Appearance
// page offers them.
var (
	themes    = []string{"system", "light", "dark"}
	textSizes = []string{"small", "default", "large"}
)

// The sizes of the conversation's text for each of textSizes, in points.
const (
	bodySmall = 14
	bodyLarge = 17
)

// defaultPrefs are the Prefs of a person who chose nothing.
func defaultPrefs() Prefs {
	return Prefs{Theme: themes[0], TextSize: textSizes[1], WrapCode: true, SuggestSize: true}
}

// loadPrefs reads the Prefs kept at path. A path that is empty, missing,
// unreadable or not JSON gives the defaults, and a value it does not know
// gives that one's default.
func loadPrefs(path string) Prefs {
	p := defaultPrefs()
	if path == "" {
		return p
	}
	data, err := os.ReadFile(path)
	// [FAILURE-CLASS] a missing or unreadable file is the defaults, never an error on screen.
	if err != nil {
		return p
	}
	var read struct {
		Theme    string `json:"theme"`
		TextSize string `json:"text_size"`
		// WrapCode and SuggestSize are nil in a file that does not name them.
		WrapCode     *bool      `json:"wrap_code"`
		SuggestSize  *bool      `json:"suggest_size"`
		SizesPutAway []string   `json:"sizes_put_away"`
		Cards        []CardPref `json:"cards"`
		SideGroup    string     `json:"side_group"`
		SideSort     string     `json:"side_sort"`
		SideShow     string     `json:"side_show"`
		Folded       []string   `json:"folded"`
	}
	// [FAILURE-CLASS] a broken file is the defaults, never an error on screen.
	if err := json.Unmarshal(data, &read); err != nil {
		return p
	}
	if slices.Contains(themes, read.Theme) {
		p.Theme = read.Theme
	}
	if slices.Contains(textSizes, read.TextSize) {
		p.TextSize = read.TextSize
	}
	if read.WrapCode != nil {
		p.WrapCode = *read.WrapCode
	}
	if read.SuggestSize != nil {
		p.SuggestSize = *read.SuggestSize
	}
	p.SizesPutAway = read.SizesPutAway
	p.Cards = knownCards(read.Cards)
	p.SideGroup = known(groupings, read.SideGroup, "")
	p.SideSort = known(sortings, read.SideSort, "")
	p.SideShow = known(showings, read.SideShow, "")
	p.Folded = read.Folded
	return p
}

// savePrefs keeps p at path: it writes a temporary file beside it and
// renames it over the old one, so the file is never half written. An empty
// path keeps nothing.
func savePrefs(path string, p Prefs) error {
	if path == "" {
		return nil
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return fmt.Errorf("encode the preferences: %w", err)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, prefsDirMode); err != nil {
		return fmt.Errorf("make the preferences' folder: %w", err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("write the preferences: %w", err)
	}
	_, err = tmp.Write(append(data, '\n'))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	// [DATA-LOSS] a failed write leaves the old file whole and no temporary file behind.
	if err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("write the preferences: %w", err)
	}
	return nil
}

// prefsDirMode is the mode of a folder made to keep the preferences in.
const prefsDirMode = 0o755

// setPrefs applies p at once and keeps it.
func (a *App) setPrefs(p Prefs) {
	a.prefs.Set(p)
	// [LIMITATION] a preference that could not be kept still applies until the window closes.
	_ = savePrefs(a.cfg.PrefsPath, p)
}

// bodySize is the size of the conversation's text the person chose. A
// binding that calls it follows the choice.
func (a *App) bodySize() float32 {
	switch a.prefs.Get().TextSize {
	case "small":
		return bodySmall
	case "large":
		return bodyLarge
	}
	return sizeBody
}
