package window

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// seenRig is a rig at fixedNow whose window kept track for a year in a file,
// which it names, with two results that are new: "s1" and "s2".
func seenRig(t *testing.T) (*rig, string) {
	t.Helper()
	r, path := sideRig(t)
	r.app.prefs.change(func(p *Prefs) { *p = tracking() })
	r.app.convs.sessions.hear([]contract.SessionInfo{
		{ID: "s1", Title: "One", UpdatedAt: fixedNow, Last: lastRun("completed", time.Hour)},
		{ID: "s2", Title: "Two", UpdatedAt: fixedNow, Last: lastRun("failed", 2*time.Hour)},
	})
	settle(r.tt)
	return r, path
}

// state is the state of the card of a Session.
func (r *rig) state(id string) cardState {
	r.t.Helper()
	s, ok := r.app.convs.session(id)
	if !ok {
		r.t.Fatalf("no Session %s", id)
	}
	return stateOf(s, r.app.prefs.Peek(), r.app.cfg.Now())
}

// A result is looked at as its conversation opens, and stays so in a window
// that starts again. The other one stays new.
func TestAResultIsLookedAtOnceOpened(t *testing.T) {
	r, path := seenRig(t)
	if r.state("s1") != cardDone || r.state("s2") != cardFailed {
		t.Fatalf("the states are %d and %d", r.state("s1"), r.state("s2"))
	}
	r.app.open("s1")
	settle(r.tt)
	if r.state("s1") != cardIdle || r.state("s2") != cardFailed {
		t.Errorf("once opened the states are %d and %d", r.state("s1"), r.state("s2"))
	}
	again := loadPrefs(path)
	for _, s := range r.app.convs.sessions.Peek() {
		if got, want := stateOf(s, again, fixedNow), r.state(s.ID); got != want {
			t.Errorf("a window that starts again gives %s the state %d, want %d", s.ID, got, want)
		}
	}
}

// A result that comes while its conversation shows is looked at, one that
// comes behind Settings is new until the conversation shows again, and the
// same result listed again stays looked at.
func TestAResultThatComesWhileItShows(t *testing.T) {
	r, _ := seenRig(t)
	r.app.open("s1")
	settle(r.tt)
	set := func(ago time.Duration) {
		r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "One", UpdatedAt: fixedNow, Last: lastRun("completed", ago)}})
		settle(r.tt)
	}
	set(30 * time.Minute)
	if r.state("s1") != cardIdle {
		t.Error("a result that came while its conversation showed is new")
	}
	r.app.panes.showPage(r.app.panes.page)
	set(10 * time.Minute)
	if r.state("s1") != cardDone {
		t.Error("a result that came behind Settings counts as looked at")
	}
	r.app.panes.close()
	settle(r.tt)
	if r.state("s1") != cardIdle {
		t.Error("the result is new after its conversation showed again")
	}
	r.app.startNew()
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Running: true}})
	set(10 * time.Minute)
	if r.state("s1") != cardIdle {
		t.Error("the same result, listed again, is new")
	}
}

// A result that comes while the person works in another app is new, though its
// conversation is the open one, until they come back to the window.
func TestAResultThatComesBehindAnotherApp(t *testing.T) {
	r, _ := seenRig(t)
	r.app.open("s1")
	settle(r.tt)
	r.tt.SetWindowActive(false)
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "One", UpdatedAt: fixedNow, Last: lastRun("completed", time.Minute)}})
	settle(r.tt)
	if r.state("s1") != cardDone {
		t.Error("a result that came behind another app counts as looked at")
	}
	r.tt.SetWindowActive(true)
	settle(r.tt)
	if r.state("s1") != cardIdle {
		t.Error("the result is new after the person came back to the window")
	}
}

// A result nobody looked at stops being new as its 7 days end, with nothing
// else going on, and an idle window draws nothing until then.
func TestANewResultGrowsOldByTheClock(t *testing.T) {
	var prefs Prefs
	if !setSetting(&prefs, "side_details", "status") {
		t.Fatal("status only")
	}
	a := cardApp(t, prefs)
	a.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "One", UpdatedAt: fixedNow.Add(-2 * time.Hour), Last: lastRun("completed", 2*time.Hour)}})
	tt := ui.NewTesterWith(onTesterClock(a), sideSnapWidth, sideSnapHeight, ui.TesterOptions{Now: fixedNow})
	tt.SetFocused(false)
	tt.Advance(snapSettle + sceneTurn)
	done := cardSigns[cardDone].name
	if !tt.HasExactText(done) {
		t.Fatalf("the window shows %q", tt.Texts())
	}
	before := tt.Stats()
	tt.Advance(newFor - 3*time.Hour)
	if after := tt.Stats(); after != before || !tt.HasExactText(done) {
		t.Errorf("an idle window drew %d frames before the 7 days ended, and shows %q", after.Frames-before.Frames, tt.Texts())
	}
	tt.Advance(2 * time.Hour)
	if tt.HasExactText(done) || !tt.HasExactText("Last run completed") {
		t.Errorf("after 7 days the window shows %q", tt.Texts())
	}
}

// A folded group shows the mark of a result nobody looked at beside its count,
// until its 7 days end.
func TestAFoldedGroupShowsANewResult(t *testing.T) {
	a := cardApp(t, Prefs{})
	a.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "One", Workspace: "/Users/sam/照片", UpdatedAt: fixedNow.Add(-2 * time.Hour), Last: lastRun("completed", 2*time.Hour)}})
	tt := ui.NewTesterWith(onTesterClock(a), sideSnapWidth, sideSnapHeight, ui.TesterOptions{Now: fixedNow})
	tt.Advance(snapSettle)
	marked := func() bool {
		_, ok := tt.Find(cardSigns[cardDone].name)
		return ok
	}
	if !marked() || tt.HasExactText("1") || tt.HasExactText("One") {
		t.Fatalf("the window shows %q", tt.Texts())
	}
	tt.Advance(newFor)
	if marked() || !tt.HasExactText("1") {
		t.Errorf("after 7 days the window shows %q", tt.Texts())
	}
}

// What the window keeps stays small: a deleted conversation and a result past
// 7 days are forgotten, and a list that did not arrive forgets nothing.
func TestSeenResultsAreForgotten(t *testing.T) {
	r, path := seenRig(t)
	r.app.open("s1")
	settle(r.tt)
	r.app.open("s2")
	settle(r.tt)
	if n := len(loadPrefs(path).Seen); n != 2 {
		t.Fatalf("the file keeps %d results, want 2", n)
	}
	r.app.startNew()
	r.app.convs.sessions.hear(nil)
	settle(r.tt)
	if n := len(loadPrefs(path).Seen); n != 2 {
		t.Errorf("a list that did not arrive leaves %d results", n)
	}
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Last: lastRun("completed", time.Hour)}})
	settle(r.tt)
	if seen := loadPrefs(path).Seen; len(seen) != 1 || seen["s1"].IsZero() {
		t.Errorf("after a deletion the file keeps %v", seen)
	}
	r.app.cfg.Now = func() time.Time { return fixedNow.Add(8 * day) }
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Last: lastRun("completed", time.Hour)}})
	settle(r.tt)
	if seen := loadPrefs(path).Seen; len(seen) != 0 {
		t.Errorf("after 8 days the file keeps %v", seen)
	}
	if r.state("s1") != cardIdle {
		t.Error("a result of 8 days ago is new")
	}
}

// Nothing is written while nothing changed.
func TestSeenResultsWriteOnlyChanges(t *testing.T) {
	r, path := seenRig(t)
	r.app.open("s1")
	settle(r.tt)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Last: lastRun("completed", time.Hour)}})
	settle(r.tt)
	r.app.startNew()
	settle(r.tt)
	r.app.open("s1")
	settle(r.tt)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the file was written again: %v", err)
	}
}

// The first time the window runs, every result that ended before counts as
// looked at, and one that ends after is new. The time is kept once.
func TestResultsBeforeTheFirstRunAreLookedAt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window.json")
	now := fixedNow
	a := New(Config{PrefsPath: path, Now: func() time.Time { return now }})
	a.trackSeen()
	now = fixedNow.Add(time.Hour)
	again := New(Config{PrefsPath: path, Now: func() time.Time { return now }})
	again.trackSeen()
	p := loadPrefs(path)
	if !p.SeenSince.Equal(fixedNow) {
		t.Errorf("the file says the window keeps track since %v", p.SeenSince)
	}
	for ago, want := range map[time.Duration]cardState{time.Minute: cardIdle, -time.Minute: cardDone} {
		if got := stateOf(contract.SessionInfo{ID: "s", Last: lastRun("completed", ago)}, p, now); got != want {
			t.Errorf("a result that ended %v before the first run has the state %d, want %d", ago, got, want)
		}
	}
}
