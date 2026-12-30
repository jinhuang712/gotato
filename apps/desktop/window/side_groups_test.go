package window

import (
	"fmt"
	"strings"
	"testing"
	"time"
	_ "time/tzdata" // the zones of the summer-time cases, on a machine that has none

	"github.com/jinhuang712/gotato/harness/contract"
)

// linesAs writes the lines of a list as words: a header in brackets, with
// the parent folder after its name when it has one, a plus sign and the count
// when folded with the mark of what it says; a row as its ID, with a bar
// and the folder under its title when it takes two lines; and the line of the
// hidden ones in parentheses.
func linesAs(items []sideItem) string {
	var out []string
	for _, it := range items {
		switch it.kind {
		case itemFolder, itemDay, itemPinned:
			head := it.name
			if it.near != "" {
				head += " " + it.near
			}
			if it.folded {
				head += fmt.Sprintf(" +%d", it.tally.total())
				for _, run := range it.tally.runs() {
					head += map[cardState]string{cardRunning: "*", cardDone: "!", cardFailed: "!!"}[run.state]
				}
			}
			out = append(out, "["+head+"]")
		case itemMore:
			out = append(out, fmt.Sprintf("(%d not shown)", it.count))
		default:
			word := it.session
			if it.sub != "" {
				word += "|" + it.sub
			}
			out = append(out, word)
		}
	}
	return strings.Join(out, " ")
}

// listingOf is the listing of Prefs, at fixedNow with /h as the home folder.
func listingOf(p Prefs) listing {
	return listing{prefs: p, places: places{home: "/h"}, now: fixedNow}
}

// at is a Session of the sort tests: made created ago and last changed
// updated ago, as seen from fixedNow.
func at(id, dir string, created, updated time.Duration) contract.SessionInfo {
	return contract.SessionInfo{ID: id, Title: id, Workspace: dir, CreatedAt: fixedNow.Add(-created), UpdatedAt: fixedNow.Add(-updated)}
}

// The Sessions are made into groups by their folder, which follow the sort. The
// group of no folder stays last, also in an order that an older window kept.
func TestSideGroupsByFolder(t *testing.T) {
	list := []contract.SessionInfo{
		at("a", "/h/zeta", 9*day, time.Hour),
		at("b", "/h/alpha", 2*day, 2*time.Hour),
		at("c", "/h/zeta", 1*day, 3*time.Hour),
		at("d", "", 0, 0),
		at("e", "/h/alpha", 8*day, 5*time.Hour),
	}
	for _, c := range []struct {
		name, sort, want string
		order            []string
	}{
		{"recent: the group with the latest activity first", sortRecent, "[zeta] a c [alpha] b e [Conversations] d", nil},
		{"created: the group with the newest conversation first", sortCreated, "[zeta] c a [alpha] b e [Conversations] d", nil},
		{"name: the folders in name order", sortName, "[alpha] b e [zeta] a c [Conversations] d", nil},
		{"dragged: the order given", sortRecent, "[alpha] b e [zeta] a c [Conversations] d", []string{"", "/h/alpha", "/h/zeta"}},
	} {
		got := linesAs(arrange(list, listingOf(Prefs{SideSort: c.sort, SideOrder: c.order})))
		if got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}

// Rows of equal names, folders of one name, an empty list, and no folder.
func TestSideGroupsOfNamesThatMeet(t *testing.T) {
	l := listingOf(Prefs{})
	for _, c := range []struct {
		name string
		list []contract.SessionInfo
		want string
	}{
		{"an empty list has no lines", nil, ""},
		{"a Session with no folder is not in Home", []contract.SessionInfo{at("a", "", day, time.Hour), at("b", "/h", day, 2*time.Hour)}, "[Home] b [Conversations] a"},
		{"a folder named Conversations shows its parent", []contract.SessionInfo{
			at("a", "", day, time.Hour), at("b", "/h/dev/Conversations", day, 2*time.Hour),
		}, "[Conversations dev] b [Conversations] a"},
		{"the home folder is Home", []contract.SessionInfo{at("a", "/h", day, time.Hour)}, "[Home] a"},
		{"equal titles keep the most recent first", []contract.SessionInfo{
			{ID: "old", Title: "Same", Workspace: "/h/x", UpdatedAt: fixedNow.Add(-2 * time.Hour)},
			{ID: "new", Title: "Same", Workspace: "/h/x", UpdatedAt: fixedNow.Add(-time.Hour)},
		}, "[x] new old"},
		{"two folders of one name tell their parents", []contract.SessionInfo{
			at("a", "/h/site", day, time.Hour), at("b", "/h/dev/site", day, 2*time.Hour), at("c", "/h/other", day, 3*time.Hour),
		}, "[site Home] a [site dev] b [other] c"},
		{"a folder under another of the same name", []contract.SessionInfo{
			at("a", "/h/a/x", day, time.Hour), at("b", "/h/b/x", day, 2*time.Hour),
		}, "[x a] a [x b] b"},
	} {
		if got := linesAs(arrange(c.list, l)); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}

// A folded group shows its header alone, with how many it holds, or that one
// of them runs. Folding changes nothing but the group.
func TestSideFoldedGroupsShowTheirCount(t *testing.T) {
	running := at("b", "/h/x", day, 2*time.Hour)
	running.Running = true
	list := []contract.SessionInfo{at("a", "/h/y", day, time.Hour), running, at("c", "/h/x", day, 3*time.Hour)}
	l := listingOf(Prefs{Folded: []string{"/h/x", "/h/y"}})
	if got, want := linesAs(arrange(list, l)), "[y +1] [x +2*]"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	l.prefs.Folded = []string{"/h/x"}
	if got, want := linesAs(arrange(list, l)), "[y] a [x +2*]"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	l.prefs.SideGroup = groupNone
	if got, want := linesAs(arrange(list, l)), "a|y b|x c|x"; got != want {
		t.Errorf("a list with no groups ignores the folds: got %s, want %s", got, want)
	}
}

// Without groups, and under the date headers, a row names its folder. A day
// older than yesterday is folded until the person unfolds it.
func TestSideRowsOfTwoLines(t *testing.T) {
	list := []contract.SessionInfo{at("a", "/h/x", day, time.Hour), at("b", "", 40*day, 30*day), at("c", "/h/y", day, 26*time.Hour)}
	l := listingOf(Prefs{SideGroup: groupDate})
	if got, want := linesAs(arrange(list, l)), "[Today] a|x [Yesterday] c|y [Last 30 days +1]"; got != want {
		t.Errorf("by date: got %s, want %s", got, want)
	}
	l.prefs.SideSort = sortCreated
	if got, want := linesAs(arrange(list, l)), "[Yesterday] a|x c|y [Older +1]"; got != want {
		t.Errorf("by date, newest first: got %s, want %s", got, want)
	}
	l.prefs.SideGroup = groupNone
	for _, it := range arrange(list, l) {
		if it.sub == "" {
			t.Errorf("the row %s names no folder", it.key)
		}
	}
	l.prefs.SideGroup = groupFolder
	for _, it := range arrange(list, l) {
		if it.sub != "" {
			t.Errorf("the row %s names %q under the header of its folder", it.key, it.sub)
		}
	}
}

// The sorts, without groups: by recent activity, by creation, and by title
// without regard to case, the most recent first among equals.
func TestSideSorts(t *testing.T) {
	list := []contract.SessionInfo{
		{ID: "1", Title: "beta", CreatedAt: fixedNow.Add(-3 * day), UpdatedAt: fixedNow.Add(-time.Hour)},
		{ID: "2", Title: "Alpha", CreatedAt: fixedNow.Add(-1 * day), UpdatedAt: fixedNow.Add(-3 * time.Hour)},
		{ID: "3", Title: "alpha", CreatedAt: fixedNow.Add(-2 * day), UpdatedAt: fixedNow.Add(-2 * time.Hour)},
		{ID: "4", Title: "", UpdatedAt: fixedNow.Add(-4 * time.Hour)},
	}
	for sort, want := range map[string]string{
		sortRecent: "1 3 2 4",
		// A Session the Daemon gave no creation time was made when it last changed.
		sortCreated: "4 2 3 1",
		sortName:    "3 2 1 4",
	} {
		var ids []string
		for _, it := range arrange(list, listingOf(Prefs{SideGroup: groupNone, SideSort: sort})) {
			ids = append(ids, it.session)
		}
		// A Session with no title is "New conversation", which sorts after beta.
		if got := strings.Join(ids, " "); got != want {
			t.Errorf("sorted by %s: %s, want %s", sort, got, want)
		}
	}
}

// The filter counts days as the date headers do, never hides the open
// conversation or a running one, and says how many it hid.
func TestSideFilter(t *testing.T) {
	running := at("run", "/h/x", 60*day, 60*day)
	running.Running = true
	list := []contract.SessionInfo{
		at("today", "/h/x", day, time.Hour), at("week", "/h/x", day, 7*day), at("month", "/h/x", day, 30*day),
		at("old", "/h/x", day, 31*day), at("open", "/h/x", day, 90*day), running,
	}
	for _, c := range []struct{ show, want string }{
		{showAll, "today week month old run open"},
		{showRunning, "run open (4 not shown)"},
		{showWeek, "today week run open (2 not shown)"},
		{showMonth, "today week month run open (1 not shown)"},
	} {
		l := listingOf(Prefs{SideGroup: groupNone, SideShow: c.show})
		l.keep = "open"
		got := strings.ReplaceAll(linesAs(arrange(list, l)), "|x", "")
		if got != c.want {
			t.Errorf("show %s: %s, want %s", c.show, got, c.want)
		}
	}
	if got := linesAs(arrange(list[3:4], listingOf(Prefs{SideShow: showRunning}))); got != "(1 not shown)" {
		t.Errorf("a list that hides everything shows only %q", got)
	}
}

// The days around midnight, and around the change of summer time, where a
// day is 23 or 25 hours long: days are the calendar's, not 24 hours.
func TestSideDaysAroundMidnightAndSummerTime(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	local := func(m time.Month, d, h, minute int) time.Time { return time.Date(2026, m, d, h, minute, 0, 0, ny) }
	for _, c := range []struct {
		name   string
		t, now time.Time
		days   int
		bin    dayGroup
	}{
		{"a minute before midnight", local(3, 4, 23, 59), local(3, 5, 0, 1), 1, 1},
		{"the same day, from its first minute to its last", local(3, 5, 0, 0), local(3, 5, 23, 59), 0, 0},
		{"over the night of the spring change, 23 hours", local(3, 8, 0, 30), local(3, 9, 0, 10), 1, 1},
		{"two days over it", local(3, 7, 23, 30), local(3, 9, 0, 10), 2, 2},
		{"over the night of the autumn change, 25 hours", local(11, 1, 0, 30), local(11, 2, 0, 10), 1, 1},
		{"the same day after the autumn change", local(11, 1, 3, 0), local(11, 1, 23, 0), 0, 0},
		{"the edge of the week", local(3, 1, 12, 0), local(3, 8, 12, 0), 7, 2},
		{"past the week", local(3, 1, 12, 0), local(3, 9, 1, 0), 8, 3},
		{"the edge of the month", local(2, 7, 12, 0), local(3, 9, 1, 0), 30, 3},
		{"older", local(2, 6, 12, 0), local(3, 9, 1, 0), 31, 4},
		{"a time of another zone is read in the local one", time.Date(2026, 3, 9, 3, 30, 0, 0, time.UTC), local(3, 9, 0, 10), 1, 1},
		{"a time of a later day", local(3, 10, 6, 0), local(3, 9, 0, 10), -1, 0},
	} {
		if got, bin := daysAgo(c.t, c.now), dayGroupOf(c.t, c.now); got != c.days || bin != c.bin {
			t.Errorf("%s: %d days in bucket %d, want %d in %d", c.name, got, bin, c.days, c.bin)
		}
	}
	if bin := dayGroupOf(time.Time{}, local(3, 9, 0, 10)); bin != dayOlder {
		t.Errorf("a Session with no time is in bucket %d", bin)
	}
}

// The list moves on at the end of the day, which on a day of 23 or 25 hours
// is 23 or 25 hours from its start.
func TestSideUntilMidnight(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		now  time.Time
		want time.Duration
	}{
		{"a minute before", time.Date(2026, 3, 4, 23, 59, 0, 0, ny), time.Minute},
		{"at midnight, a whole day", time.Date(2026, 3, 4, 0, 0, 0, 0, ny), 24 * time.Hour},
		{"the day of the spring change", time.Date(2026, 3, 8, 0, 0, 0, 0, ny), 23 * time.Hour},
		{"after it", time.Date(2026, 3, 8, 12, 0, 0, 0, ny), 12 * time.Hour},
		{"the day of the autumn change", time.Date(2026, 11, 1, 0, 0, 0, 0, ny), 25 * time.Hour},
	} {
		if got := untilMidnight(c.now); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// A folded group says what asks for the person most: a failure they did not
// look at, then such a result, then that a conversation runs. What they looked
// at says nothing.
func TestAFoldedGroupSaysWhatIsNew(t *testing.T) {
	session := func(id string, last *contract.LastRun) contract.SessionInfo {
		return contract.SessionInfo{ID: id, Workspace: "/h/x", UpdatedAt: fixedNow, Last: last}
	}
	runs := contract.SessionInfo{ID: "runs", Workspace: "/h/x", Running: true}
	done, failed := session("done", lastRun("completed", time.Hour)), session("failed", lastRun("failed", time.Hour))
	seen := session("seen", lastRun("failed", 2*time.Hour))
	p := tracking()
	p.Seen = map[string]time.Time{"seen": seen.Last.EndedAt}
	for _, c := range []struct {
		want string
		list []contract.SessionInfo
	}{
		{"[x +1]", []contract.SessionInfo{seen}},
		{"[x +2*]", []contract.SessionInfo{seen, runs}},
		{"[x +2!*]", []contract.SessionInfo{runs, done}},
		{"[x +3!!!*]", []contract.SessionInfo{failed, done, runs}},
	} {
		p.Folded = []string{"/h/x"}
		got := linesAs(arrange(c.list, listingOf(p)))
		if got != c.want {
			t.Errorf("the group is %s, want %s", got, c.want)
		}
	}
}

// The list waits for the next age under an hour, and for midnight only when
// the view counts days.
func TestSideNextChange(t *testing.T) {
	now := time.Date(2026, 3, 4, 23, 50, 0, 0, time.UTC)
	old := []contract.SessionInfo{{ID: "a", UpdatedAt: now.Add(-3 * time.Hour)}}
	fresh := []contract.SessionInfo{{ID: "a", UpdatedAt: now.Add(-30 * time.Second)}}
	byDay := Prefs{SideGroup: groupDate}
	for _, c := range []struct {
		name  string
		list  []contract.SessionInfo
		prefs Prefs
		want  time.Duration
		ok    bool
	}{
		{"the clock becomes a date", old, Prefs{}, 10 * time.Minute, true}, {"past dates stay still", []contract.SessionInfo{{UpdatedAt: now.Add(-day)}}, Prefs{}, 0, false},
		{"midnight", old, byDay, 10 * time.Minute, true},
		{"an age, which comes first", fresh, byDay, 30 * time.Second, true},
		{"an age with no days", fresh, Prefs{}, 30 * time.Second, true},
		{"no list, days", nil, byDay, 10 * time.Minute, true},
		{"no list", nil, Prefs{}, 0, false},
	} {
		got, ok := nextChange(c.list, now, c.prefs)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: %v %v, want %v %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

// A value of the view the window does not know is the usual one, and a folder is
// folded once however often it is said to be.
func TestSideValuesAndFolds(t *testing.T) {
	if got := viewGroup.value(Prefs{SideGroup: "date"}); got != "date" {
		t.Errorf("a known value became %q", got)
	}
	if got := viewGroup.value(Prefs{SideGroup: "rows"}); got != "folder" {
		t.Errorf("an unknown value became %q", got)
	}
	p := Prefs{Folded: []string{"/a", "/b"}}
	unfoldFolder(&p, "/a")
	if strings.Join(p.Folded, " ") != "/b" {
		t.Errorf("unfolding gave %q", p.Folded)
	}
	foldFolder(&p, "/c")
	foldFolder(&p, "/c")
	if strings.Join(p.Folded, " ") != "/b /c" {
		t.Errorf("folding gave %q", p.Folded)
	}
}

// total is how many conversations the tally counts.
func (t stateTally) total() int {
	n := 0
	for _, c := range t {
		n += c
	}
	return n
}
