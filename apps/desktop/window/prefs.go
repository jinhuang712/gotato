package window

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Prefs are how the person likes the window to look and what it suggests. They
// are kept as JSON in the file Config.PrefsPath names.
type Prefs struct {
	// Keymap holds shortcut overrides by action. An empty chord unbinds the action.
	Keymap map[string]string `json:"keymap,omitempty"`
	// Theme is "system", "light" or "dark".
	Theme string `json:"theme"`
	// TextSize is "small", "default" or "large": the size of the
	// conversation's text and code, not of the controls.
	TextSize string `json:"text_size"`
	// Zoom is how much larger than its size the whole window is drawn, one
	// of zooms: 1 is its size.
	Zoom float32 `json:"zoom"`
	// Detail is "brief", "default" or "verbose": how much of each tool call
	// a conversation shows.
	Detail string `json:"detail"`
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
	// and filters the conversations, and SideSize how much a card says: a value
	// of groupings, sortings, showings and sideSizes. One that is empty or
	// unknown is the usual one of its viewSetting.
	SideGroup string `json:"side_group"`
	SideSort  string `json:"side_sort"`
	SideShow  string `json:"side_show"`
	SideSize  string `json:"side_size"`
	// SideOrder are the folders in the order the person dragged their groups
	// to. The group of any other comes after these. The slice is replaced and
	// never changed.
	SideOrder []string `json:"side_order,omitempty"`
	// Folded are the folders whose group the sidebar shows folded.
	Folded []string `json:"folded,omitempty"`
	// Days are the date groups the person folded or unfolded, by their ID
	// (dayIDs): any other is open for today and yesterday and folded when
	// older. The map is replaced and never changed.
	Days map[string]bool `json:"days,omitempty"`
	// Pinned is when the person pinned each conversation of the group at the
	// top of the sidebar, by Session, and PinnedFolded whether that group is
	// folded. The map is replaced and never changed.
	Pinned       map[string]time.Time `json:"pinned,omitempty"`
	PinnedFolded bool                 `json:"pinned_folded,omitempty"`
	// SideFit lets the sidebar's cards shrink below SideSize while the
	// conversations do not fit without scrolling. It is off until the person
	// turns it on.
	SideFit bool `json:"side_fit"`
	// SeenSince is when the window first kept track of the results the person
	// looked at, and Seen when each of them ended, by Session. The map is
	// replaced and never changed.
	SeenSince time.Time            `json:"seen_since,omitzero"`
	Seen      map[string]time.Time `json:"seen,omitempty"`
}

// The values of Prefs.Theme, Prefs.TextSize and Prefs.Detail, in the order
// the Appearance page offers them. A value of details is a detailLevel.
var (
	themes    = []string{"system", "light", "dark"}
	textSizes = []string{"small", "default", "large"}
	details   = []string{"brief", "default", "verbose"}
)

// The sizes of the conversation's text for each of textSizes, in points.
const (
	bodySmall = 14
	bodyLarge = 17
)

// defaultPrefs are the Prefs of a person who chose nothing.
func defaultPrefs() Prefs {
	return Prefs{Theme: themes[0], TextSize: textSizes[1], Detail: details[detailDefault], Zoom: 1, WrapCode: true, SuggestSize: true}
}

// loadPrefs reads the Prefs kept at path. A path that is empty, missing,
// unreadable or not JSON gives the defaults, and a value it does not know
// gives that one's default.
func loadPrefs(path string) Prefs {
	p, err := readPrefs(path)
	// [FAILURE-CLASS] The window can still open with unreadable preferences.
	if err != nil {
		return defaultPrefs()
	}
	return p
}

func readPrefs(path string) (Prefs, error) {
	p := defaultPrefs()
	if path == "" {
		return p, nil
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	var read keptPrefs
	if err := json.Unmarshal(data, &read); err != nil {
		return p, fmt.Errorf("read %s: %w", path, err)
	}
	return read.known(p), nil
}

// keptPrefs is Prefs as a file holds them.
type keptPrefs struct {
	Prefs
	// WrapCode, SuggestSize and SideFit are nil in a file that does not name
	// them.
	WrapCode    *bool `json:"wrap_code"`
	SuggestSize *bool `json:"suggest_size"`
	SideFit     *bool `json:"side_fit"`
}

// known is what the file holds, with the value of usual for each one that the
// file does not name or the window does not know.
func (k keptPrefs) known(usual Prefs) Prefs {
	p := k.Prefs
	if !slices.Contains(themes, p.Theme) {
		p.Theme = usual.Theme
	}
	if !slices.Contains(textSizes, p.TextSize) {
		p.TextSize = usual.TextSize
	}
	if !slices.Contains(details, p.Detail) {
		p.Detail = usual.Detail
	}
	if !slices.Contains(zooms, p.Zoom) {
		p.Zoom = usual.Zoom
	}
	p.WrapCode, p.SuggestSize, p.SideFit = usual.WrapCode, usual.SuggestSize, usual.SideFit
	if k.SideFit != nil {
		p.SideFit = *k.SideFit
	}
	if k.WrapCode != nil {
		p.WrapCode = *k.WrapCode
	}
	if k.SuggestSize != nil {
		p.SuggestSize = *k.SuggestSize
	}
	p.Cards = knownCards(p.Cards)
	for _, v := range viewSettings {
		*v.field(&p) = known(v.choices, *v.field(&p), "")
	}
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
const (
	prefsDirMode  = 0o755
	prefsLockMode = 0o600
)

// updatePrefs serializes the read, edit and rename across the window and
// the command. Lock a stable file since rename replaces the preferences.
func updatePrefs(path string, edit func(*Prefs) error) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, prefsDirMode); err != nil {
		return err
	}
	f, err := os.OpenFile(path+".lock", os.O_RDWR|os.O_CREATE, prefsLockMode)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	// [CONCURRENCY] Two clients can otherwise each replace the other's edit.
	if err := lockPrefs(f); err != nil {
		return err
	}
	p, err := readPrefs(path)
	if err != nil {
		return err
	}
	if err := edit(&p); err != nil {
		return err
	}
	return savePrefs(path, p)
}

// setPrefs applies p at once and keeps it.
func (a *App) setPrefs(p Prefs) {
	before := a.prefs.Peek()
	a.prefs.Set(p)
	if a.cfg.PrefsPath == "" {
		return
	}
	// [LIMITATION] A preference that could not be kept still applies until the window closes.
	_ = updatePrefs(a.cfg.PrefsPath, func(disk *Prefs) error {
		// [DATA-LOSS] A running window can predate a command-line edit.
		p.Keymap = disk.Keymap
		p.Theme = edited(before.Theme, p.Theme, disk.Theme)
		p.TextSize = edited(before.TextSize, p.TextSize, disk.TextSize)
		p.Detail = edited(before.Detail, p.Detail, disk.Detail)
		p.Zoom = edited(before.Zoom, p.Zoom, disk.Zoom)
		p.WrapCode = edited(before.WrapCode, p.WrapCode, disk.WrapCode)
		p.SuggestSize = edited(before.SuggestSize, p.SuggestSize, disk.SuggestSize)
		p.SideFit = edited(before.SideFit, p.SideFit, disk.SideFit)
		for _, v := range viewSettings {
			*v.field(&p) = edited(*v.field(&before), *v.field(&p), *v.field(disk))
		}
		p.Cards = mergedCards(before, p, *disk)
		*disk = p
		return nil
	})
}

// mergedCards preserves another client's card edits and order when the
// window changed only a card's size or placement.
func mergedCards(before, after, disk Prefs) []CardPref {
	if slices.Equal(before.Cards, after.Cards) {
		return disk.Cards
	}
	if slices.Equal(before.Cards, disk.Cards) {
		return after.Cards
	}
	order := after.layout()
	if slices.EqualFunc(before.layout(), order, func(a, b CardPref) bool { return a.Name == b.Name }) {
		order = disk.layout()
	}
	for i, c := range order {
		order[i] = edited(before.card(c.Name), after.card(c.Name), disk.card(c.Name))
	}
	return order
}

func edited[T comparable](before, after, disk T) T {
	if before == after {
		return disk
	}
	return after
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
