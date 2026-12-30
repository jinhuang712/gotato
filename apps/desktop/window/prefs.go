package window

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// Prefs are how the person likes the window to look and what it suggests. They
// are kept as JSON in the file Config.PrefsPath names. A method reads them, and
// what edits them is a function of the pointer that preferences.change gives.
type Prefs struct {
	// Keymap holds shortcut overrides by action. An empty chord unbinds the action.
	Keymap map[string]string `json:"keymap,omitempty"`
	// Theme is a value of lookTheme.
	Theme string `json:"theme"`
	// TextSize is a value of lookText: the size of the conversation's text and
	// code, not of the controls.
	TextSize string `json:"text_size"`
	// Zoom is how much larger than its size the whole window is drawn, one
	// of zooms: 1 is its size.
	Zoom float32 `json:"zoom"`
	// Detail is a value of lookDetail: how much of each tool call a conversation
	// shows.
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
	// and filters the conversations, and SideSize how much a card says: each a
	// value of its setting, viewGroup and those after it. One that is empty is
	// the usual one.
	SideGroup string `json:"side_group"`
	SideSort  string `json:"side_sort"`
	SideShow  string `json:"side_show"`
	SideSize  string `json:"side_size"`
	// SideDetails are the details that a card shows, by their names in the order of
	// cardDetails with a comma between them, or noDetails. Empty is the usual ones.
	SideDetails string `json:"side_details"`
	// SideOrder are the folders in the order the person dragged their groups
	// to. The group of any other comes after these.
	SideOrder []string `json:"side_order,omitempty"`
	// Folded are the folders whose group the sidebar shows folded.
	Folded []string `json:"folded,omitempty"`
	// Days are the date groups the person folded or unfolded, by their ID
	// (dayRows): any other is open for today and yesterday and folded when
	// older.
	Days map[string]bool `json:"days,omitempty"`
	// Pinned is when the person pinned each conversation of the group at the
	// top of the sidebar, by Session, and PinnedFolded whether that group is
	// folded.
	Pinned       map[string]time.Time `json:"pinned,omitempty"`
	PinnedFolded bool                 `json:"pinned_folded,omitempty"`
	// SideFit lets the sidebar's cards shrink below SideSize while the
	// conversations do not fit without scrolling. It is off until the person
	// turns it on.
	SideFit bool `json:"side_fit"`
	// SeenSince is when the window first kept track of the results the person
	// looked at, and Seen when each result they looked at ended, by Session.
	SeenSince time.Time            `json:"seen_since,omitzero"`
	Seen      map[string]time.Time `json:"seen,omitempty"`
	// RulesLeft are the changes of the rules that the Daemon had not taken as
	// the window closed, by Workspace.
	RulesLeft map[string]contract.ChangeRules `json:"rules_left,omitempty"`
}

// The values of Prefs.Detail: how much of each tool call a conversation shows. A
// brief call shows its tool call recap alone, and by default the recap and the
// target. A verbose one shows the recap with the call unfolded, as a code editor
// shows a file.
const (
	detailBrief   = "brief"
	detailDefault = "default"
	detailVerbose = "verbose"
)

// The values of Prefs.Theme, where the system's is the one its appearance has,
// and of Prefs.TextSize.
const (
	themeSystem = "system"
	themeLight  = "light"
	themeDark   = "dark"

	textSmall   = "small"
	textDefault = "default"
	textLarge   = "large"
)

// The sizes of the conversation's text beside sizeBody, in points.
const (
	sizeBodySmall = 14
	sizeBodyLarge = 17
)

// bodySizes are the sizes of the conversation's text by the values of lookText.
var bodySizes = map[string]float32{textSmall: sizeBodySmall, textDefault: sizeBody, textLarge: sizeBodyLarge}

// defaultPrefs are the Prefs of a person who chose nothing.
func defaultPrefs() Prefs {
	return Prefs{Theme: lookTheme.usual, TextSize: lookText.usual, Detail: lookDetail.usual, Zoom: 1, WrapCode: true, SuggestSize: true}
}

// known is p with the default of each value that the window does not know.
func (p Prefs) known() Prefs {
	usual := defaultPrefs()
	for _, s := range windowSettings {
		if !s.set(&p, fmt.Sprint(s.slot.read(p))) {
			s.slot.write(&p, fmt.Sprint(s.slot.read(usual)))
		}
	}
	if !setDetails(&p, p.SideDetails) {
		p.SideDetails = usual.SideDetails
	}
	p.Cards = knownCards(p.Cards)
	return p
}

// clone is a copy that shares nothing with p.
func (p Prefs) clone() Prefs {
	p.SizesPutAway, p.Cards = slices.Clone(p.SizesPutAway), slices.Clone(p.Cards)
	p.SideOrder, p.Folded = slices.Clone(p.SideOrder), slices.Clone(p.Folded)
	p.Keymap, p.Days = maps.Clone(p.Keymap), maps.Clone(p.Days)
	p.Pinned, p.Seen, p.RulesLeft = maps.Clone(p.Pinned), maps.Clone(p.Seen), maps.Clone(p.RulesLeft)
	return p
}

// put sets a key of a map of Prefs, which is nil while it holds none.
func put[K comparable, V any](m *map[K]V, key K, value V) {
	if *m == nil {
		*m = map[K]V{}
	}
	(*m)[key] = value
}

// preferences are the Prefs that apply, with the file they are kept in. change
// alone writes them.
type preferences struct {
	*ui.Signal[Prefs]

	// path is the file. Empty keeps the Prefs in memory only.
	path string
	// keys are the shortcuts, by their action, as the window opened with them.
	keys map[shortcutID]binding
	// loadProblem describes a corrupt or unreadable prefs file discovered on startup.
	loadProblem string
	// corrupt marks an unreadable startup file so updates stay in memory without
	// repeatedly failing to write or overwriting the user's file.
	corrupt bool
	// onError surfaces write failures without overwriting unreadable files.
	onError func(string)
}

// newPreferences reads the Prefs of the file at path.
func newPreferences(path string) *preferences {
	p, err := readPrefs(path)
	loadProblem, corrupt := "", false
	if err != nil {
		// [FAILURE-CLASS] The window still opens with defaults while preserving the unreadable file.
		p = defaultPrefs()
		corrupt = true
		loadProblem = problemOf("Window settings could not be read; using defaults without changing the file", err)
	}
	return &preferences{Signal: ui.NewSignalFunc(p, nil), path: path, keys: p.activeKeys(), loadProblem: loadProblem, corrupt: corrupt}
}

// change makes an edit of the Prefs, in the window at once and in the file. The
// two may differ, since the command line and another window write the file too,
// so edit runs on each: it says what is to be, as "this folder is folded", and
// never what to turn over. What it does not name stays as each of them has it.
func (ps *preferences) change(edit func(p *Prefs)) {
	p := ps.Peek().clone()
	edit(&p)
	ps.Set(p)
	if ps.path == "" || ps.corrupt {
		return
	}
	// [LIMITATION] A preference that could not be kept still applies until the window closes.
	if err := updatePrefs(ps.path, func(kept *Prefs) error {
		edit(kept)
		return nil
	}); err != nil && ps.onError != nil {
		ps.onError(problemOf("Window settings could not be saved", err))
	}
}

// bodySize is the size of the conversation's text the person chose. A
// binding that calls it follows the choice.
func (ps *preferences) bodySize() float32 { return bodySizes[lookText.value(ps.Get())] }

// detail is how much of a tool call the person chose to see. A binding that
// calls it follows the choice.
func (a *App) detail() string { return lookDetail.value(a.prefs.Get()) }
