package window

import (
	"context"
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
	a      *App
	shown  *ui.Signal[bool]
	text   *ui.Signal[string]
	by     *ui.Signal[string]
	found  *ui.Signal[searchFound]
	filter *ui.Signal[searchFilter]
	// asking is the search in flight, which ends as the person types on.
	asking asking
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
func newSearching(a *App) searching {
	return searching{a: a, shown: ui.NewSignal(false), text: ui.NewSignal(""), by: ui.NewSignal(""),
		found: ui.NewSignalFunc(searchFound{}, nil), filter: ui.NewSignal(newSearchFilter())}
}

// shows says the search view shows. A binding that calls it follows
// the choice.
func (s *searching) shows() bool { return s.shown.Get() }

// OpenSearch shows the search view in the conversation's place, with the
// text it held, which it looks for again since conversations change. It is
// what the menu's Search does.
func (a *App) OpenSearch() { a.search.open() }

// open shows the search view alone, gives its field the focus, and looks for
// the text it held again.
func (s *searching) open() {
	s.a.panes.showOnly(paneSearch)
	s.shown.Set(true)
	if s.field.Valid() {
		s.field.Focus()
	}
	s.run()
}

// close closes the search view, and keeps its text.
func (s *searching) close() { s.shown.Set(false) }

// keys takes the keys of the search: Shift+Command+F opens it, and
// Escape closes it while it shows.
func (s *searching) keys() {
	s.a.prefs.keys["search"].bind(s.open)
	ui.Show(s.shows, func() {
		s.a.prefs.keys["escape"].bind(s.close)
	})
}

// typed asks for the text once the person stops typing, and forgets
// what was found for a field that was emptied.
func (s *searching) typed() {
	s.cancelPause()
	if strings.TrimSpace(s.text.Peek()) == "" {
		s.asking.drop()
		s.found.Set(searchFound{})
		return
	}
	s.stop = s.clock.After(searchPause, s.run)
}

// cancelPause drops the pause that was to end in a question.
func (s *searching) cancelPause() {
	if s.stop != nil {
		s.stop()
		s.stop = nil
	}
}

// run asks the Daemon for the text of the field, said by the one
// chosen. What was found before stays until the answer comes.
func (s *searching) run() {
	s.cancelPause()
	text, by := strings.TrimSpace(s.text.Peek()), s.by.Peek()
	if text == "" {
		return
	}
	fetch(s.asking.next(s.a.daemon), func(daemon Backend, ctx context.Context) (contract.SearchResult, error) {
		return daemon.Search(ctx, contract.SearchQuery{Text: text, By: by})
	}, func(result contract.SearchResult, err error) {
		found := searchFound{text: text, by: by, sessions: result.Sessions}
		if err != nil {
			found = searchFound{text: text, by: by, failed: reasonOf(err)}
		}
		s.found.Set(found)
	})
}

// openFound opens a conversation the search found, at the message or reply
// item when one is given: the conversation's find field then holds the text,
// looks for each of its words apart as the search did, and goes to that
// item's match once the conversation is read. With no item, the find field
// closes, since what it held was looked for elsewhere.
func (s *searching) openFound(id, item string) {
	a := s.a
	text := s.found.Peek().text
	a.open(id)
	if item == "" {
		a.find.close()
		return
	}
	a.find.showIn(findTarget{session: id, item: item}, text)
}

// openFirst opens what the search found first: the first match of the first
// conversation, or the conversation alone when only its title holds the
// text. While the view still shows what an earlier text found, it looks for
// the text of the field at once and opens nothing.
func (s *searching) openFirst() {
	found := s.found.Peek()
	if found.text != strings.TrimSpace(s.text.Peek()) || found.by != s.by.Peek() {
		s.run()
		return
	}
	shown := s.foundShown()
	if len(shown) == 0 {
		return
	}
	s.openFound(shown[0].Session.ID, firstItem(shown[0]))
}

// firstItem is the message or the reply a conversation found opens at: its
// first match, or "" when only its title holds the text.
func firstItem(found contract.SessionFound) string {
	if len(found.Matches) == 0 {
		return ""
	}
	return found.Matches[0].Item
}

// foundShown is what the view lists: what foundListed gives, filtered and
// sorted as the person chose. A binding that calls it follows both.
func (s *searching) foundShown() []contract.SessionFound {
	return s.filter.Get().apply(s.foundListed(), s.a.now())
}

// foundListed is what the Daemon found that the list still holds, each with
// the list's facts of it, before the view sorts and filters it.
func (s *searching) foundListed() []contract.SessionFound {
	found := s.found.Get().sessions
	shown := make([]contract.SessionFound, 0, len(found))
	for _, f := range found {
		if info, ok := s.a.convs.session(f.Session.ID); ok {
			f.Session = info
			shown = append(shown, f)
		}
	}
	return shown
}
