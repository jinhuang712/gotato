package window

import (
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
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
	// RulesLeft are the changes of the rules that the Daemon had not taken as
	// the window closed, by Workspace. The map is replaced and never changed.
	RulesLeft map[string]contract.ChangeRules `json:"rules_left,omitempty"`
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

// detailLevel is how much of each tool call a conversation shows: at the
// brief level its tool call recap alone, at the default one the recap and
// the target, at the verbose one the recap with the call unfolded as a code
// editor shows a file. It is the index of its value in details.
type detailLevel int

// The detail levels.
const (
	detailBrief detailLevel = iota
	detailDefault
	detailVerbose
)

// defaultPrefs are the Prefs of a person who chose nothing.
func defaultPrefs() Prefs {
	return Prefs{Theme: themes[0], TextSize: textSizes[1], Detail: details[detailDefault], Zoom: 1, WrapCode: true, SuggestSize: true}
}

// preferences are the Prefs that apply, with the file they are kept in.
type preferences struct {
	*ui.Signal[Prefs]

	// path is the file. Empty keeps the Prefs in memory only.
	path string
	// keys are the shortcuts, by the ID of their action, as the window opened
	// with them.
	keys map[string]binding
}

// newPreferences reads the Prefs of the file at path.
func newPreferences(path string) *preferences {
	p := loadPrefs(path)
	return &preferences{Signal: ui.NewSignalFunc(p, nil), path: path, keys: p.activeKeys()}
}

// keep applies p at once and keeps it.
func (ps *preferences) keep(p Prefs) {
	before := ps.Peek()
	ps.Set(p)
	if ps.path == "" {
		return
	}
	// [LIMITATION] A preference that could not be kept still applies until the window closes.
	_ = updatePrefs(ps.path, func(disk *Prefs) error {
		*disk = merged(before, p, *disk)
		return nil
	})
}

// bodySize is the size of the conversation's text the person chose. A
// binding that calls it follows the choice.
func (ps *preferences) bodySize() float32 {
	switch ps.Get().TextSize {
	case "small":
		return bodySmall
	case "large":
		return bodyLarge
	}
	return sizeBody
}

// detail is the detail level the person chose on the Appearance page.
func (a *App) detail() detailLevel {
	if i := slices.Index(details, a.prefs.Get().Detail); i >= 0 {
		return detailLevel(i)
	}
	return detailDefault
}
