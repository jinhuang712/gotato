package harness

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// searchFor asks the Daemon for text, said by anyone.
func (r *rig) searchFor(text string) contract.SearchResult {
	r.t.Helper()
	return r.searchBy(text, "", http.StatusOK)
}

// searchBy asks the Daemon for text said by by, and fails unless it answers
// with status.
func (r *rig) searchBy(text, by string, status int) contract.SearchResult {
	r.t.Helper()
	var result contract.SearchResult
	query := url.Values{"q": {text}, "by": {by}}
	if got := r.do(http.MethodGet, contract.RouteSearch+"?"+query.Encode(), nil, &result); got != status {
		r.t.Fatalf("search by %q = %d, want %d", by, got, status)
	}
	return result
}

// ask prompts a Session and waits until its Run n ended.
func (r *rig) ask(id, text string, n int) {
	r.t.Helper()
	if status, body := r.prompt(id, contract.Prompt{Text: text}); status != http.StatusAccepted {
		r.t.Fatalf("prompt = %d %s", status, body)
	}
	testkit.Eventually(r.t, "the run", func() bool { return r.runsEnded(id, core.RunStatusCompleted) == n })
	testkit.Eventually(r.t, "not running", func() bool { return !r.session(id).Running })
}

// itemIDs are the IDs the timeline gives the items of a Session.
func (r *rig) itemIDs(id string) map[string]timeline.ItemKind {
	r.t.Helper()
	events, err := r.h.runner.Events(context.Background(), id)
	if err != nil {
		r.t.Fatal(err)
	}
	state := timeline.New()
	for _, e := range events {
		state.Apply(e)
	}
	ids := map[string]timeline.ItemKind{}
	for _, it := range state.Items() {
		ids[it.ID] = it.Kind
	}
	return ids
}

// A search finds what the person and the Agent said, with no regard to
// case, names the items that hold it as a Client numbers them, and leaves
// out what a tool returned.
func TestASearchFindsWhatThePersonAndTheAgentSaid(t *testing.T) {
	t.Parallel()
	call := models.ToolCall{ID: "c1", ToolID: "read", Arguments: []byte(`{}`)}
	model := testkit.NewFakeModel(testkit.ToolCalls(call), testkit.Text("The refund of May is late. I checked the bank file."))
	r := newRig(t, model, func(cfg *testConfig) {
		cfg.Tools = []models.Tool{testkit.NewFakeTool("read", "a refund line in the tool output")}
	})
	s := r.create(t.TempDir())
	r.ask(s.ID, "Where is my Refund?", 1)

	result := r.searchFor("REFUND")
	if len(result.Sessions) != 1 {
		t.Fatalf("found %d sessions, want 1: %+v", len(result.Sessions), result)
	}
	found := result.Sessions[0]
	if found.Session.ID != s.ID || found.Count != 2 || len(found.Matches) != 2 {
		t.Fatalf("found %+v, want the session with 2 matches", found)
	}
	ids := r.itemIDs(s.ID)
	want := []struct {
		kind timeline.ItemKind
		text string
	}{{timeline.ItemUser, "Where is my Refund?"}, {timeline.ItemReply, "The refund of May is late."}}
	for i, m := range found.Matches {
		if ids[m.Item] != want[i].kind || m.Text != want[i].text || (m.By == contract.SaidByPerson) != (i == 0) {
			t.Errorf("match %d = %+v (%s), want %q of a %s item", i, m, ids[m.Item], want[i].text, want[i].kind)
		}
	}
	for by, item := range map[string]int{contract.SaidByPerson: 0, contract.SaidByAgent: 1} {
		got := r.searchBy("refund", by, http.StatusOK).Sessions
		if len(got) != 1 || got[0].Count != 1 || len(got[0].Matches) != 1 || got[0].Matches[0].Item != found.Matches[item].Item {
			t.Errorf("a search of what %s said found %+v", by, got)
		}
	}
	r.searchBy("refund", "tool", http.StatusBadRequest)
	if got := r.searchFor("tool output"); len(got.Sessions) != 0 {
		t.Errorf("a tool's output was found: %+v", got)
	}
	if got := r.searchFor("  "); len(got.Sessions) != 0 {
		t.Errorf("an empty search found %+v", got)
	}
}

// A Session whose title alone holds the text is found with no match, and
// one updated since the last search is read again.
func TestASearchFindsTitlesAndWhatIsNew(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("Booked."), testkit.Text("The airline sends the refund in 7 days.")), nil)
	s := r.create(t.TempDir())
	if status := r.rename(s.ID, "Flight refund"); status != http.StatusNoContent {
		t.Fatalf("rename = %d", status)
	}
	r.ask(s.ID, "Book the flight", 1)
	found := r.searchFor("refund").Sessions
	if len(found) != 1 || found[0].Count != 0 || len(found[0].Matches) != 0 || found[0].Session.Title != "Flight refund" {
		t.Fatalf("found %+v, want the session by its title alone", found)
	}
	if found := r.searchBy("refund", contract.SaidByAgent, http.StatusOK).Sessions; len(found) != 0 {
		t.Errorf("a search of what the Agent said found a title: %+v", found)
	}
	r.ask(s.ID, "And the refund?", 2)
	found = r.searchFor("refund").Sessions
	if len(found) != 1 || found[0].Count != 2 {
		t.Fatalf("found %+v, want 2 matches once the session was updated", found)
	}
}

// A search finds the conversation as it stands, and not the version a
// person went back from.
func TestASearchFindsTheVersionThatStands(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("one"), testkit.Text("two"), testkit.Text("three")), nil)
	s := r.create(t.TempDir())
	r.completes(s.ID, contract.Prompt{Text: "first"}, 1)
	r.completes(s.ID, contract.Prompt{Text: "the refund"}, 2)
	r.completes(s.ID, contract.Prompt{Text: "the invoice", Before: r.messageID(s.ID, "the refund")}, 3)
	if found := r.searchFor("refund").Sessions; len(found) != 0 {
		t.Errorf("the version gone back from was found: %+v", found)
	}
	if found := r.searchFor("invoice").Sessions; len(found) != 1 {
		t.Errorf("the version that stands was not found: %+v", found)
	}
}

// A search looks in the conversations of the list alone: not in a helper,
// whose text would take the place of a conversation the list holds.
func TestASearchLooksInNoHelper(t *testing.T) {
	t.Parallel()
	helper := spawnOf(t, "sp", contract.SpawnArgs{Prompt: "find the refund"})
	r := newRig(t, testkit.NewFakeModel(testkit.ToolCalls(helper), testkit.Text("The refund is late."), testkit.Text("It is late.")), nil)
	s := r.create(t.TempDir())
	r.ask(s.ID, "Where is the money?", 1)
	if got := len(r.listAll().Sessions); got != 2 {
		t.Fatalf("%d sessions with the helper, want 2", got)
	}
	if found := r.searchFor("refund").Sessions; len(found) != 0 {
		t.Errorf("the text of a helper was found: %+v", found)
	}
	if found := r.searchFor("money").Sessions; len(found) != 1 || found[0].Session.ID != s.ID {
		t.Errorf("found %+v, want the conversation", found)
	}
}

// A search the Client gave up on keeps the text it read, and forgets none of
// the Sessions it did not reach.
func TestASearchGivenUpOnKeepsWhatItRead(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	c := searchCache{texts: map[string]sessionText{"old": {updated: at}}}
	ctx, cancel := context.WithCancel(context.Background())
	read := func(_ context.Context, info contract.SessionInfo) (sessionText, error) {
		if info.ID == "b" {
			cancel()
			return sessionText{}, errors.New("canceled")
		}
		return sessionText{updated: info.UpdatedAt}, nil
	}
	got := c.read(ctx, []contract.SessionInfo{{ID: "a", UpdatedAt: at}, {ID: "b", UpdatedAt: at}}, read)
	if _, ok := got["a"]; !ok || len(got) != 1 {
		t.Errorf("read %v, want a alone", got)
	}
	if _, ok := c.texts["old"]; !ok {
		t.Errorf("the cache forgot a Session the search did not reach: %v", c.texts)
	}
	if _, ok := c.texts["a"]; !ok {
		t.Errorf("the cache did not keep what the search read: %v", c.texts)
	}
}

// The sentence of a match is the one that holds it, as one plain line, and
// a long one is cut around the match.
func TestTheSentenceOfAMatch(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, text, find, want string
	}{
		{"chinese", "我查了账单。5 月 12 日有一笔退款还没到账！另外两笔都对上了。", "退款", "5 月 12 日有一笔退款还没到账！"},
		{"a file name", "I edited login.ts and the refund works now. Next is the test.", "refund", "I edited login.ts and the refund works now."},
		{"markdown", "Done:\n- **The refund** is in `May.pdf`\n- Two more", "refund", "The refund is in May.pdf"},
		{"lines", "First line\n\n## Refund status\nok", "refund", "Refund status"},
		{"punctuation token", "check foo?bar in logs", "foo?bar", "check foo?bar in logs"},
		{"chinese cross sentence", "你好。世界再见", "你好。世界", "你好。世界再见"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := sessionText{items: []itemText{{id: "i", text: c.text}}}
			found, _ := s.find(contract.SearchQuery{Text: c.find}, "")
			if len(found.Matches) != 1 || found.Matches[0].Text != c.want {
				t.Errorf("matches = %+v, want %q", found.Matches, c.want)
			}
		})
	}
	long := sessionText{items: []itemText{{id: "i", text: "Start " + strings.Repeat("word ", 60) + "the refund is here " + strings.Repeat("more ", 60) + "end."}}}
	found, _ := long.find(contract.SearchQuery{Text: "refund"}, "")
	cut := found.Matches[0].Text
	if !strings.HasPrefix(cut, "…") || !strings.HasSuffix(cut, "…") || !strings.Contains(cut, " the refund is here ") || utf8.RuneCountInString(cut) > sentenceRunes+2 {
		t.Errorf("a long sentence was cut to %q", cut)
	}
}

// A search of several words finds a Session whose title and what the one
// asked for said hold every word between them, wherever each stands, and
// leaves out one that misses a word.
func TestASearchOfSeveralWords(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("The refund of May is late. I checked the bank file.")), nil)
	s := r.create(t.TempDir())
	if status := r.rename(s.ID, "Flight booking"); status != http.StatusNoContent {
		t.Fatalf("rename = %d", status)
	}
	r.ask(s.ID, "Where is my Refund?", 1)
	cases := []struct {
		name, text, by string
		count          int
		matches        []string
	}{
		{"one sentence", "refund MAY refund", "", 3, []string{"Where is my Refund?", "The refund of May is late."}},
		{"two messages", "where bank", "", 2, []string{"Where is my Refund?", "I checked the bank file."}},
		{"title and message", "flight bank", "", 1, []string{"I checked the bank file."}},
		{"by the person", "where refund", contract.SaidByPerson, 2, []string{"Where is my Refund?"}},
		{"by the Agent", "bank refund", contract.SaidByAgent, 2, []string{"The refund of May is late."}},
		{"a word missed", "refund invoice", "", -1, nil},
		{"said by the other", "where bank", contract.SaidByPerson, -1, nil},
		{"a title for no one asked", "flight bank", contract.SaidByAgent, -1, nil},
		{"spaces alone", " \t ", "", -1, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := r.searchBy(c.text, c.by, http.StatusOK).Sessions
			if c.count < 0 {
				if len(got) != 0 {
					t.Errorf("found %+v, want nothing", got)
				}
				return
			}
			if len(got) != 1 || got[0].Count != c.count || len(got[0].Matches) != len(c.matches) {
				t.Fatalf("found %+v, want %d matches in %q", got, c.count, c.matches)
			}
			for i, m := range got[0].Matches {
				if m.Text != c.matches[i] {
					t.Errorf("match %d = %q, want %q", i, m.Text, c.matches[i])
				}
			}
		})
	}
}

// The sentence of a match of several words is the one that holds the most
// of them, the first of those that hold as many, given once.
func TestTheSentenceOfSeveralWords(t *testing.T) {
	t.Parallel()
	cases := []struct{ text, find, want string }{
		{"May is here. The refund of May is late. Refund soon.", "refund may", "The refund of May is late."},
		{"Refund in May. The May refund is late.", "may refund", "Refund in May."},
		{"Nothing yet. The refund is late.", "may refund", "The refund is late."},
	}
	for _, c := range cases {
		s := sessionText{items: []itemText{{id: "i", text: c.text}}}
		found, _ := s.find(contract.SearchQuery{Text: c.find}, "")
		if len(found.Matches) != 1 || found.Matches[0].Text != c.want {
			t.Errorf("%q in %q matched %+v, want %q", c.find, c.text, found.Matches, c.want)
		}
	}
}

// Config.Search replaces the in-memory scan when provided, while keeping query
// validation and error mapping in the harness.
func TestCustomSearchAdapter(t *testing.T) {
	t.Parallel()
	var seen contract.SearchQuery
	r := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), func(cfg *testConfig) {
		cfg.Search = func(_ context.Context, q contract.SearchQuery) (contract.SearchResult, error) {
			seen = q
			if q.Text == "fail" {
				return contract.SearchResult{}, models.ErrorOf(models.CodeStoreFailure, "index unavailable")
			}
			return contract.SearchResult{
				Sessions: []contract.SessionFound{{
					Session: contract.SessionInfo{ID: "s-db", Title: "From DB"},
					Count:   1,
				}},
			}, nil
		}
	})
	got := r.searchBy("invoice", contract.SaidByPerson, http.StatusOK)
	if seen.Text != "invoice" || seen.By != contract.SaidByPerson {
		t.Fatalf("seen query = %+v, want invoice/person", seen)
	}
	if len(got.Sessions) != 1 || got.Sessions[0].Session.ID != "s-db" {
		t.Fatalf("result = %+v, want s-db", got)
	}
	r.searchBy("fail", "", http.StatusServiceUnavailable)
	r.searchBy("invoice", "invalid", http.StatusBadRequest)
}

// Canceling on a cold (nil) searchCache must not panic, and common single-rune
// matches in a long repetitive text must run in linear time.
func TestColdSearchCancelAndLinearLongMatch(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	var cold searchCache
	ctx, cancel := context.WithCancel(context.Background())
	reads := 0
	got := cold.read(ctx, []contract.SessionInfo{{ID: "a", UpdatedAt: at}, {ID: "b", UpdatedAt: at}, {ID: "c", UpdatedAt: at}}, func(_ context.Context, info contract.SessionInfo) (sessionText, error) {
		reads++
		if info.ID == "b" {
			cancel()
			return sessionText{}, errors.New("canceled")
		}
		return sessionText{updated: info.UpdatedAt}, nil
	})
	if reads != 2 || len(got) != 1 || len(cold.texts) != 1 {
		t.Fatalf("cold cancel: reads=%d got=%d cached=%d, want 2, 1, 1", reads, len(got), len(cold.texts))
	}

	// Linear matching on 100k repetitions of a single-char match.
	big := strings.Repeat("a ", 50_000) + "target."
	start := time.Now()
	s := sessionText{items: []itemText{{id: "i", text: big}}}
	found, ok := s.find(contract.SearchQuery{Text: "a target"}, "")
	if !ok || len(found.Matches) != 1 {
		t.Fatalf("big search = %+v, %t", found, ok)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("big search took %v (quadratic regression)", elapsed)
	}
}
