package window

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// narrowestWindow is the narrowest the window gets, in points.
const narrowestWindow = 640

// Every greeting fits on its line in the narrowest window with the sidebar
// open.
func TestAGreetingFitsTheNarrowestWindow(t *testing.T) {
	newRig(t)
	for _, line := range greetings {
		if got := ui.ShapeText(line, greetingStyle, 0).Width; got > narrowestWindow-sidebarWidth-2*dockPad {
			t.Errorf("%q is %v points wide", line, got)
		}
	}
}

// Each greeting comes once before any comes again.
func TestTheGreetingsComeRound(t *testing.T) {
	var d deck
	for range 2 {
		var round []string
		for range greetings {
			round = append(round, d.draw())
		}
		slices.Sort(round)
		if got := len(slices.Compact(round)); got != len(greetings) {
			t.Fatalf("a round showed %d of %d greetings", got, len(greetings))
		}
	}
}

// A new conversation opens with another greeting, which stays while the
// person types, and while Settings shows in its place.
func TestANewConversationOpensWithAnotherGreeting(t *testing.T) {
	k := newTalk(t)
	greeting := func() string {
		t.Helper()
		k.rest()
		for _, text := range k.tt.Texts() {
			if slices.Contains(greetings, text) {
				return text
			}
		}
		t.Fatalf("no greeting: %q", k.tt.Texts())
		return ""
	}
	k.app.startNew()
	first := greeting()
	k.tt.Type("a task")
	k.app.panes.settingsShown.Set(true)
	k.rest()
	k.app.panes.settingsShown.Set(false)
	if got := greeting(); got != first {
		t.Errorf("the greeting went from %q to %q", first, got)
	}
	k.app.startNew()
	second := greeting()
	k.app.open("s1")
	k.rest()
	k.app.startNew()
	if third := greeting(); second == first || third == second || third == first {
		t.Errorf("three new conversations open with %q, %q and %q", first, second, third)
	}
}

// A greeting is typed letter by letter, and no letter moves as the next ones
// come.
func TestAGreetingIsTyped(t *testing.T) {
	k := newTalk(t)
	k.rest()
	k.app.greetings.left = []int{0}
	k.app.startNew()
	k.tt.Frame()
	line := greetings[0]
	whole, ok := k.tt.Find(line)
	if !ok {
		t.Fatalf("no %q: %q", line, k.tt.Texts())
	}
	var want, got []string
	for n := 1; n < len(line); n++ {
		want = append(want, line[:n])
	}
	for range int((foldTime + time.Duration(len(line)+1)*letterTime) / frameStep) {
		k.tt.Frame()
		for _, part := range slices.Backward(want) {
			if box, ok := k.tt.Find(part); ok {
				if box.X != whole.X {
					t.Fatalf("%q starts at %v, not at %v", part, box.X, whole.X)
				}
				got = append(got, part)
				break
			}
		}
	}
	if got = slices.Compact(got); !slices.Equal(got, want) {
		t.Errorf("the greeting came as %q", got)
	}
}
