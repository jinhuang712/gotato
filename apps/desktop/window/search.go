package window

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// searchPause is how long the search waits after the last key before it asks
// the Daemon, so that a word typed fast is asked for once.
const searchPause = 200 * time.Millisecond

// searching is the search of every conversation: whether its view shows in
// the conversation's place, the text it looks for, who said it, what the
// Daemon found, and how the view sorts and filters that. All of it stays
// while a conversation found is open, so that the view shows it again on the
// way back.
type searching struct {
	shown  *ui.Signal[bool]
	text   *ui.Signal[string]
	by     *ui.Signal[string]
	found  *ui.Signal[searchFound]
	filter *ui.Signal[searchFilter]
	// asked counts the searches sent, so that the answer to one the person
	// typed past is dropped, and cancel ends the one in flight.
	asked  int
	cancel context.CancelFunc
	// clock runs the pause, and stop ends the pause that waits.
	clock *ui.Context
	stop  func()
	// field is the field, while the view shows.
	field ui.Element
}

// searchFound is what the Daemon found for a text said by by, or why it
// could not look; the zero one is no search.
type searchFound struct {
	text, by string
	sessions []contract.SessionFound
	failed   string
}

// newSearching returns a search of nothing, with its view closed.
func newSearching() searching {
	return searching{shown: ui.NewSignal(false), text: ui.NewSignal(""), by: ui.NewSignal(""),
		found: ui.NewSignalFunc(searchFound{}, nil), filter: ui.NewSignal(newSearchFilter())}
}

// showsSearch says the search view shows. A binding that calls it follows
// the choice.
func (a *App) showsSearch() bool { return a.search.shown.Get() }

// OpenSearch shows the search view in the conversation's place, with the
// text it held, which it looks for again since conversations change. It is
// what the menu's Search does.
func (a *App) OpenSearch() {
	a.settingsShown.Set(false)
	a.collapseInspection()
	a.closeWorkspace()
	a.search.shown.Set(true)
	if a.search.field.Valid() {
		a.search.field.Focus()
	}
	a.runSearch()
}

// closeSearch closes the search view, and keeps its text.
func (a *App) closeSearch() { a.search.shown.Set(false) }

// searchKeys takes the keys of the search: Shift+Command+F opens it, and
// Escape closes it while it shows.
func (a *App) searchKeys() {
	a.keys["search"].bind(a.OpenSearch)
	ui.Show(a.showsSearch, func() {
		a.keys["escape"].bind(a.closeSearch)
	})
}

// searchTyped asks for the text once the person stops typing, and forgets
// what was found for a field that was emptied.
func (a *App) searchTyped() {
	a.search.wait()
	if strings.TrimSpace(a.search.text.Peek()) == "" {
		a.search.drop()
		a.search.found.Set(searchFound{})
		return
	}
	if a.search.clock != nil {
		a.search.stop = a.search.clock.After(searchPause, a.runSearch)
	}
}

// wait ends the pause that waits to ask.
func (s *searching) wait() {
	if s.stop != nil {
		s.stop()
		s.stop = nil
	}
}

// drop ends the search in flight, whose answer then changes nothing.
func (s *searching) drop() {
	s.asked++
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
}

// runSearch asks the Daemon for the text of the field, said by the one
// chosen. What was found before stays until the answer comes.
func (a *App) runSearch() {
	a.search.wait()
	text, by := strings.TrimSpace(a.search.text.Peek()), a.search.by.Peek()
	if text == "" || a.cfg.Backend == nil {
		return
	}
	a.search.drop()
	asked := a.search.asked
	ctx, cancel := context.WithCancel(a.ctx)
	a.search.cancel = cancel
	go func() {
		result, err := a.cfg.Backend.Search(ctx, contract.SearchQuery{Text: text, By: by})
		a.cfg.Post(func() {
			if asked != a.search.asked {
				return
			}
			a.search.cancel = nil
			cancel()
			found := searchFound{text: text, by: by, sessions: result.Sessions}
			if err != nil {
				found = searchFound{text: text, by: by, failed: reasonOf(err)}
			}
			a.search.found.Set(found)
		})
	}()
}

// openFound opens a conversation the search found, at the message or reply
// item when one is given: the conversation's find field then holds the text,
// looks for each of its words apart as the search did, and goes to that
// item's match once the conversation is read. With no item, the find field
// closes, since what it held was looked for elsewhere.
func (a *App) openFound(id, item string) {
	text := a.search.found.Peek().text
	a.open(id)
	if item == "" {
		a.closeFind()
		return
	}
	a.find.target.Set(findTarget{session: id, item: item})
	a.find.words.Set(true)
	a.find.query.Set(text)
	a.find.at.Set(0)
	a.find.open.Set(true)
}

// openFirst opens what the search found first: the first match of the first
// conversation, or the conversation alone when only its title holds the
// text. While the view still shows what an earlier text found, it looks for
// the text of the field at once and opens nothing.
func (a *App) openFirst() {
	found := a.search.found.Peek()
	if found.text != strings.TrimSpace(a.search.text.Peek()) || found.by != a.search.by.Peek() {
		a.runSearch()
		return
	}
	shown := a.foundShown()
	if len(shown) == 0 {
		return
	}
	item := ""
	if m := shown[0].Matches; len(m) > 0 {
		item = m[0].Item
	}
	a.openFound(shown[0].Session.ID, item)
}

// foundShown is what the view lists: the conversations found that the list
// still holds, each with the list's facts of it, which are newer. A binding
// that calls it follows both.
func (a *App) foundShown() []contract.SessionFound {
	return a.search.filter.Get().apply(a.foundListed(), a.cfg.Now())
}

// foundListed is what the Daemon found that the list still holds, each with
// the list's facts of it, before the view sorts and filters it.
func (a *App) foundListed() []contract.SessionFound {
	found := a.search.found.Get().sessions
	shown := make([]contract.SessionFound, 0, len(found))
	for _, f := range found {
		if s, ok := a.session(f.Session.ID); ok {
			f.Session = s
			shown = append(shown, f)
		}
	}
	return shown
}

// textRun is a run of a text that a search looked in: marked when it is the
// text looked for.
type textRun struct {
	text   string
	marked bool
}

// markedRuns cuts text into runs, marking each place that holds one of
// needles with no regard to case, skipping overlapping words. Lower case
// keeps the number of letters, so a place found in the text in lower case is
// cut from the text by its letters.
func markedRuns(text string, needles ...string) []textRun {
	runes, lower := []rune(text), []rune(strings.ToLower(text))
	places := matchPlaces(lower, needles)
	if len(places) == 0 || len(lower) != len(runes) {
		return []textRun{{text: text}}
	}
	var runs []textRun
	from := 0
	for _, p := range places {
		if p.from > from {
			runs = append(runs, textRun{text: string(runes[from:p.from])})
		}
		runs = append(runs, textRun{text: string(runes[p.from:p.to]), marked: true})
		from = p.to
	}
	if from < len(runes) {
		runs = append(runs, textRun{text: string(runes[from:])})
	}
	return runs
}

// textPlace is a place in a text, from one letter up to another.
type textPlace struct{ from, to int }

// matchPlaces uses the same order as MyGo's TextHighlight in replies.
// Take the first match, longest at the same start, then skip overlaps.
func matchPlaces(lower []rune, needles []string) []textPlace {
	var places []textPlace
	for _, n := range needles {
		if needle := []rune(strings.ToLower(n)); len(needle) > 0 {
			places = appendNeedlePlaces(places, lower, needle)
		}
	}
	slices.SortFunc(places, func(a, b textPlace) int {
		return cmp.Or(cmp.Compare(a.from, b.from), cmp.Compare(b.to, a.to))
	})
	end := 0
	return slices.DeleteFunc(places, func(p textPlace) bool {
		if p.from < end {
			return true
		}
		end = p.to
		return false
	})
}

// appendNeedlePlaces appends every non-overlapping occurrence of needle in
// lower to places.
func appendNeedlePlaces(places []textPlace, lower, needle []rune) []textPlace {
	for i := 0; i+len(needle) <= len(lower); {
		if !slices.Equal(lower[i:i+len(needle)], needle) {
			i++
			continue
		}
		places = append(places, textPlace{i, i + len(needle)})
		i += len(needle)
	}
	return places
}
