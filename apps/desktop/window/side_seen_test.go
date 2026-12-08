package window

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

// seenRig is a rig at fixedNow whose window kept track for a year in a file,
// which it names, with two results that are new: "s1" and "s2".
func seenRig(t *testing.T) (*rig, string) {
	t.Helper()
	r, path := sideRig(t)
	p := tracking()
	r.app.setPrefs(p)
	r.app.sessions.Set([]contract.SessionInfo{
		{ID: "s1", Title: "One", UpdatedAt: fixedNow, Last: lastRun("completed", time.Hour)},
		{ID: "s2", Title: "Two", UpdatedAt: fixedNow, Last: lastRun("failed", 2*time.Hour)},
	})
	settle(r.tt)
	return r, path
}

// state is the state of the card of a Session.
func (r *rig) state(id string) cardState {
	r.t.Helper()
	s, ok := r.app.session(id)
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
	for _, s := range r.app.sessions.Peek() {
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
		r.app.sessions.Set([]contract.SessionInfo{{ID: "s1", Title: "One", UpdatedAt: fixedNow, Last: lastRun("completed", ago)}})
		settle(r.tt)
	}
	set(30 * time.Minute)
	if r.state("s1") != cardIdle {
		t.Error("a result that came while its conversation showed is new")
	}
	r.app.settingsShown.Set(true)
	set(10 * time.Minute)
	if r.state("s1") != cardDone {
		t.Error("a result that came behind Settings counts as looked at")
	}
	r.app.settingsShown.Set(false)
	settle(r.tt)
	if r.state("s1") != cardIdle {
		t.Error("the result is new after its conversation showed again")
	}
	r.app.startNew()
	r.app.sessions.Set([]contract.SessionInfo{{ID: "s1", Running: true}})
	set(10 * time.Minute)
	if r.state("s1") != cardIdle {
		t.Error("the same result, listed again, is new")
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
	r.app.sessions.Set(nil)
	settle(r.tt)
	if n := len(loadPrefs(path).Seen); n != 2 {
		t.Errorf("a list that did not arrive leaves %d results", n)
	}
	r.app.sessions.Set([]contract.SessionInfo{{ID: "s1", Last: lastRun("completed", time.Hour)}})
	settle(r.tt)
	if seen := loadPrefs(path).Seen; len(seen) != 1 || seen["s1"].IsZero() {
		t.Errorf("after a deletion the file keeps %v", seen)
	}
	r.app.cfg.Now = func() time.Time { return fixedNow.Add(8 * day) }
	r.app.sessions.Set([]contract.SessionInfo{{ID: "s1", Last: lastRun("completed", time.Hour)}})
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
	r.app.sessions.Set([]contract.SessionInfo{{ID: "s1", Last: lastRun("completed", time.Hour)}})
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
