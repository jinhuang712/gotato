package window

import (
	"image"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// tipRest is how long the pointer rests for a tip to show, and more.
const tipRest = time.Second

// restOn rests the pointer on the element labeled name for as long as a tip takes.
func restOn(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	settle(tt)
	if err := tt.Hover(name); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Advance(tipRest)
	settle(tt)
}

// tipOn is the tip that shows with the pointer on the element labeled name.
func tipOn(t *testing.T, tt *ui.Tester, name string) (words string, at ui.Rect) {
	t.Helper()
	restOn(t, tt, name)
	tip, _ := tt.AccessByRole(ui.RoleTooltip, "")
	return tip.Name, tip.Bounds
}

// The titles of tippedApp: one that a card shows whole, and one that it cuts. oldDate
// is the date on its old card.
const (
	titleWhole = "Session kept"
	titleCut   = "Fix Enter while the input method composes a word"
	oldDate    = "Nov 24, 2026"
)

func tippedApp() *App {
	return sideApp([]contract.SessionInfo{
		{ID: "k1", Title: titleWhole, Workspace: "/Users/sam/kept", UpdatedAt: fixedNow.Add(-time.Hour), CreatedAt: fixedNow.Add(-3 * day)},
		{ID: "k2", Title: titleCut, Workspace: "/Users/sam/dev/gotato", UpdatedAt: fixedNow.Add(-2 * time.Hour), CreatedAt: fixedNow.Add(-3 * day)},
		{ID: "k3", Title: "Split the chat window", Workspace: "/Users/sam/dev/gotato", UpdatedAt: fixedNow.Add(-6 * day), CreatedAt: fixedNow.Add(-9 * day)},
	}, Prefs{Pinned: map[string]time.Time{"k1": fixedNow}})
}

// A tip in the sidebar stands past the sidebar's edge, whatever it is on, so that it
// covers no other conversation, and names a value in the words of the View panel. A
// card tells its title only while the title is cut.
func TestTipsOfTheSidebarStandPastIt(t *testing.T) {
	tt := ui.NewTester(tippedApp().View, snapWidth, snapHeight)
	for on, want := range map[string]string{
		oldDate:                 "Last updated Tue, Nov 24, 2026, 10:00",
		"New conversation here": "New conversation here",
		"gotato":                "~/dev/gotato",
		titleCut:                titleCut,
		titleWhole:              "",
	} {
		says, at := tipOn(t, tt, on)
		if says != want {
			t.Errorf("the tip of %q says %q, want %q", on, says, want)
		}
		if want != "" && at.X < sidebarWidth {
			t.Errorf("the tip of %q is at %v, over the sidebar", on, at)
		}
	}
}

// The tip of a card says what the card leaves out: what its Run does, the last update
// that a running time hides, and in the smallest size every value but one.
func TestTheTipOfACardSaysWhatItLeavesOut(t *testing.T) {
	c := cardSource{
		session: contract.SessionInfo{Title: "One", UpdatedAt: fixedNow.Add(-time.Minute), CreatedAt: fixedNow.Add(-3 * day)},
		state:   cardRunning, live: liveFacts{since: fixedNow.Add(-2 * time.Minute), doing: "Read chat.go", step: "Write the tests", steps: outOf{n: 3, all: 5}},
		now: fixedNow, details: showElapsed | showUpdated | showExchanges, known: true, exchanges: 18,
	}
	const updated, exchanges = "Last updated Mon, Nov 30, 2026, 09:59", "Exchanges 18"
	for size, want := range map[string]string{
		sideMinimal: "One\nRead chat.go\n3 of 5 steps done\n" + updated + "\n" + exchanges,
		sideFull:    "One\nRead chat.go\n" + updated,
	} {
		if got := c.facts(size).unseen("One").String(); got != want {
			t.Errorf("%s: the tip says %q, want %q", size, got, want)
		}
	}
	c.state = cardIdle
	if got := c.facts(sideFull).unseen("").String(); got != "" {
		t.Errorf("a card that shows all has the tip %q", got)
	}
}

// A screen reader reads what a card shows also while the card has no tip.
func TestACardIsDescribedWithNoTip(t *testing.T) {
	tt := ui.NewTester(tippedApp().View, snapWidth, snapHeight)
	settle(tt)
	for _, card := range tt.AccessAll() {
		if card.Role == ui.RoleButton && strings.HasPrefix(card.Name, titleWhole) && strings.Contains(card.Description, "Last updated ") {
			return
		}
	}
	t.Error("the card of a whole title has no description")
}

// A tip in a card of the Overview stands before the Overview, and over its row while
// the card is over the composer.
func TestTipsOfACardStandOffTheOverview(t *testing.T) {
	const row = "summary.md, changed"
	r, _ := filesRig(t, workFiles...)
	r.putFiles(placeSidebar, cardLarge)
	says, tip := tipOn(t, r.tt, row)
	if want := "~/work/report/summary.md"; says != want || tip.X+tip.W > snapWidth {
		t.Errorf("in the Overview the tip says %q at %v, want %q left of %d", says, tip, want, snapWidth)
	}
	r.tt.MoveTo(ui.Point{X: 1, Y: 1})
	r.putFiles(placeComposer, cardLarge)
	_, tip = tipOn(t, r.tt, row)
	if at := boxOf(t, r.tt, row); tip.H == 0 || tip.Y+tip.H > at.Y {
		t.Errorf("over the composer the tip is at %v, and its row at %v", tip, at)
	}
}

// A path in the home directory starts with "~" in the tip of a link, and an address
// stays whole.
func TestTheTipOfALinkShortensItsPath(t *testing.T) {
	for want, r := range map[string]reference{
		"~/a.go":                {file: handed{Attachment: contract.Attachment{Path: "/Users/sam/a.go"}}},
		"~/a.go, line 12":       {file: handed{Attachment: contract.Attachment{Path: "/Users/sam/a.go"}}, lines: lineAt(12)},
		"/Users/samuel/a.go":    {file: handed{Attachment: contract.Attachment{Path: "/Users/samuel/a.go"}}},
		"https://example.com/a": {url: "https://example.com/a"},
	} {
		if got := r.place("/Users/sam"); got != want {
			t.Errorf("the tip says %q, want %q", got, want)
		}
	}
}

// The button of the model tells nothing while it shows all there is, and the
// provider once the footer has no room for it.
func TestTheModelTellsItsProviderWhereItIsHidden(t *testing.T) {
	a := sampleApp()
	a.room.overviewShown.Set(true)
	name := a.picker.modelLabel().name
	for width, told := range map[float32]bool{snapWidth + overviewWidth: false, minWidth: true} {
		tt := ui.NewTester(a.View, width, snapHeight)
		if says, _ := tipOn(t, tt, name); (says != "") != told {
			t.Errorf("in a window %v wide the model tells %q", width, says)
		}
	}
}

// TestSnapshotTips draws a tip of each kind.
func TestSnapshotTips(t *testing.T) {
	shows := func(name, on string, a *App) {
		t.Helper()
		snapEach(t, "tips-"+name, image.Pt(snapWidth+overviewWidth, snapHeight), a.View, func(tt *ui.Tester) { restOn(t, tt, on) })
	}
	for name, on := range map[string]string{"title": titleCut, "date": oldDate, "folder": "gotato", "icon": "Toggle Overview"} {
		shows(name, on, tippedApp())
	}
	for card, chart := range map[string]string{cardCache: "Cache curves", cardSpeed: "Speed curve"} {
		a, _ := usageApp(t)
		a.room.overviewShown.Set(true)
		for _, name := range []string{cardFiles, cardTasks} {
			a.cards.setCard(CardPref{Name: name, Place: placeSidebar, Size: cardSmall})
		}
		a.cards.setCard(CardPref{Name: card, Place: placeSidebar, Size: cardLarge})
		shows(card, chart, a)
	}
	a, _ := usageApp(t)
	a.panes.showInspection(inspectionTarget{card: cardCost})
	shows("why", "Estimated", a)
	r, _ := filesRig(t, workFiles...)
	r.putFiles(placeSidebar, cardLarge)
	shows("file", "summary.md, changed", r.app)
}
