package window

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// pinnedList is four conversations of one folder, one in each state of a
// card, and the Prefs that pin them all.
func pinnedList() ([]contract.SessionInfo, Prefs) {
	in := func(id string, ago time.Duration, last *contract.LastRun) contract.SessionInfo {
		return contract.SessionInfo{ID: id, Title: id, Workspace: "/h/x", UpdatedAt: fixedNow.Add(-ago), Last: last}
	}
	list := []contract.SessionInfo{
		in("idle", time.Minute, nil),
		{ID: "runs", Title: "runs", Workspace: "/h/x", UpdatedAt: fixedNow.Add(-2 * time.Minute), Running: true},
		in("done", 3*time.Hour, lastRun("completed", 3*time.Hour)),
		in("failed", 4*time.Hour, lastRun("failed", 4*time.Hour)),
		in("free", 5*time.Hour, nil),
	}
	p := tracking()
	p.Pinned = map[string]time.Time{"idle": fixedNow, "runs": fixedNow, "done": fixedNow, "failed": fixedNow}
	return list, p
}

// pinnedListing is the listing of the Prefs of pinnedList.
func pinnedListing(p Prefs) listing {
	return listing{group: groupFolder, now: fixedNow, home: "/h", seen: p, pinned: p.Pinned, pinnedFolded: p.PinnedFolded}
}

// The pinned conversations stand in a group at the top, each once and with
// the name of its folder: what went wrong first, then what is finished, what
// runs and what says nothing. Their folder shows only the others.
func TestPinnedConversationsSortByWhatTheySay(t *testing.T) {
	list, p := pinnedList()
	if got, want := linesAs(arrange(list, pinnedListing(p))), "[Pinned] failed|x done|x runs|x idle|x [x] free"; got != want {
		t.Errorf("the list is %s, want %s", got, want)
	}
	p.Pinned["free"] = fixedNow
	if got, want := linesAs(arrange(list, pinnedListing(p))), "[Pinned] failed|x done|x runs|x idle|x free|x"; got != want {
		t.Errorf("with every conversation of a folder pinned the list is %s, want %s", got, want)
	}
	p.PinnedFolded = true
	if got, want := linesAs(arrange(list, pinnedListing(p))), "[Pinned +5!!!*]"; got != want {
		t.Errorf("folded, the list is %s, want %s", got, want)
	}
}

// A pinned conversation shows under Pinned whatever the filter hides, and in
// every way to group.
func TestPinnedConversationsShowInEveryView(t *testing.T) {
	list, p := pinnedList()
	p.Pinned = map[string]time.Time{"failed": fixedNow}
	for _, c := range []struct{ group, show, want string }{
		{groupDate, showAll, "[Pinned] failed|x [Today] idle|x runs|x done|x free|x"},
		{groupNone, showAll, "[Pinned] failed|x idle|x runs|x done|x free|x"},
		{groupFolder, showRunning, "[Pinned] failed|x [x] runs (3 not shown)"},
	} {
		l := pinnedListing(p)
		l.group, l.show = c.group, c.show
		if got := linesAs(arrange(list, l)); got != c.want {
			t.Errorf("grouped by %s and showing %s the list is %s, want %s", c.group, c.show, got, c.want)
		}
	}
}

// While the pointer holds the list, the pinned conversations keep the order
// they had: one pinned since goes last, and one that left is gone.
func TestAHeldListKeepsItsOrder(t *testing.T) {
	list, p := pinnedList()
	l := pinnedListing(p)
	l.hold = &heldOrder{pinned: []string{"idle", "gone", "failed"}}
	if got, want := linesAs(arrange(list, l)), "[Pinned] idle|x failed|x done|x runs|x [x] free"; got != want {
		t.Errorf("the held list is %s, want %s", got, want)
	}
	list = []contract.SessionInfo{at("a", "/h/x", day, 2*time.Hour), at("b", "/h/x", day, time.Hour)}
	l = listing{group: groupNone, sort: sortRecent, now: fixedNow, home: "/h"}
	if got, want := linesAs(arrange(list, l)), "b|x a|x"; got != want {
		t.Fatalf("the list is %s, want %s", got, want)
	}
	l.hold = &heldOrder{clock: map[string]time.Time{"a": fixedNow, "b": fixedNow.Add(-time.Hour)}}
	if got, want := linesAs(arrange(list, l)), "a|x b|x"; got != want {
		t.Errorf("held at the times it had, the list is %s, want %s", got, want)
	}
}

// A day older than yesterday is one line until the person unfolds it, and
// any day folds.
func TestADayFoldsToALine(t *testing.T) {
	list := []contract.SessionInfo{at("a", "/h/x", day, time.Hour), at("b", "/h/y", 40*day, 40*day)}
	l := listing{group: groupDate, sort: sortRecent, now: fixedNow, home: "/h"}
	if got, want := linesAs(arrange(list, l)), "[Today] a|x [Older +1]"; got != want {
		t.Errorf("at first the list is %s, want %s", got, want)
	}
	l.days = map[string]bool{"older": false, "today": true}
	if got, want := linesAs(arrange(list, l)), "[Today +1] [Older] b|y"; got != want {
		t.Errorf("with the days turned over the list is %s, want %s", got, want)
	}
}

// The line of a folded group shows up to three conversations of a state as
// a mark each and more as one mark and their number, most urgent first, and
// the idle ones as a number when nothing else goes on.
func TestAFoldedGroupCountsItsStates(t *testing.T) {
	tally := stateTally{cardIdle: 5, cardRunning: 3, cardDone: 4, cardFailed: 1}
	want := []summaryRun{{cardFailed, 1}, {cardDone, 4}, {cardRunning, 3}}
	if got := tally.runs(); !slices.Equal(got, want) {
		t.Errorf("the line shows %v, want %v", got, want)
	}
	for _, c := range []struct {
		run     summaryRun
		marks   int
		counted bool
	}{
		{summaryRun{cardRunning, 3}, 3, false},
		{summaryRun{cardDone, 4}, 1, true},
		{summaryRun{cardIdle, 5}, 0, true},
		{summaryRun{cardIdle, 2}, 0, false},
	} {
		if c.run.marks() != c.marks || c.run.counted() != c.counted {
			t.Errorf("%v draws %d marks, counted %v", c.run, c.run.marks(), c.run.counted())
		}
	}
	if got, want := tally.words(), "1 failed, 4 done, 3 running, 5 idle"; got != want {
		t.Errorf("in words the group is %q, want %q", got, want)
	}
	quiet := stateTally{cardIdle: 2}
	if got := quiet.runs(); !slices.Equal(got, []summaryRun{{cardIdle, 2}}) || quiet.total() != 2 {
		t.Errorf("a quiet group shows %v", got)
	}
}

// Pin in a conversation's menu moves its card to a group at the top, which
// the window keeps, and Unpin sends it back to its folder.
func TestPinAndUnpinMoveACard(t *testing.T) {
	r, path := sideRig(t)
	r.choose("Apple", "Pin")
	settle(r.tt)
	r.wantOrder("with Apple pinned", "Apple", "alpha", "beta", "Zebra", "Old news", "alpha", "Fix login")
	if !r.tt.HasExactText("Pinned") {
		t.Errorf("no group of the pinned shows: %q", r.tt.Texts())
	}
	if _, kept := loadPrefs(path).Pinned["s3"]; !kept {
		t.Errorf("the file keeps the pins %v", loadPrefs(path).Pinned)
	}
	if err := r.tt.Click("Fold Pinned"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	if r.tt.HasExactText("Apple") || !loadPrefs(path).PinnedFolded {
		t.Errorf("the folded group still shows its card: %q", r.tt.Texts())
	}
	r.app.open("s3")
	settle(r.tt)
	if _, ok := r.tt.Find("Apple"); !ok || loadPrefs(path).PinnedFolded {
		t.Errorf("opening a pinned conversation left its group folded: %q", r.tt.Texts())
	}
	r.choose("Apple", "Unpin")
	settle(r.tt)
	r.wantOrder("with Apple unpinned", "beta", "Zebra", "Old news", "alpha", "Fix login", "Apple")
	if n := len(loadPrefs(path).Pinned); n != 0 {
		t.Errorf("the file still keeps %d pins", n)
	}
}

// The card of a conversation says how many of its background tasks the
// Daemon says run, and stops saying so once they ended.
func TestACardSaysTheTasksTheDaemonRuns(t *testing.T) {
	r, _ := sideRig(t)
	if r.tt.HasText("task running") {
		t.Fatalf("a card says a task runs before any does: %q", r.tt.Texts())
	}
	tasks := []contract.TaskInfo{{ID: "t1", Session: "s1", Running: true}, {ID: "t2", Session: "s1"}, {ID: "t3", Session: "s2", Running: true}, {ID: "t4", Session: "s2", Running: true}}
	r.app.tasks.hear(tasks)
	settle(r.tt)
	if !r.tt.HasExactText("1 task running") || !r.tt.HasExactText("2 tasks running") {
		t.Fatalf("the cards do not say the tasks that run: %q", r.tt.Texts())
	}
	r.app.tasks.hear(nil)
	settle(r.tt)
	if r.tt.HasText("task running") || r.tt.HasText("tasks running") {
		t.Errorf("a card says a task runs after all ended: %q", r.tt.Texts())
	}
}

// A conversation that is deleted is pinned no more. One the Daemon no longer
// lists keeps its pin, since the Daemon lists the newest conversations alone.
func TestADeletedConversationLosesItsPin(t *testing.T) {
	r, path := sideRig(t)
	r.app.pin("s3")
	r.app.pin("s1")
	settle(r.tt)
	list := sideList()
	r.app.convs.sessions.hear(slices.DeleteFunc(list, func(s contract.SessionInfo) bool { return s.ID == "s1" }))
	settle(r.tt)
	if n := len(loadPrefs(path).Pinned); n != 2 || r.tt.HasExactText("Fix login") {
		t.Fatalf("a list without s1 left %d pins: %q", n, r.tt.Texts())
	}
	r.choose("Apple", "Delete")
	r.until("the pin of the deleted conversation is gone", func() bool {
		_, kept := r.app.prefs.Peek().Pinned["s3"]
		return !kept
	})
	pins := loadPrefs(path).Pinned
	if _, kept := pins["s1"]; !kept || len(pins) != 1 {
		t.Errorf("after s3 was deleted the file keeps the pins %v", pins)
	}
}

// The pinned cards move as a state changes, but not under the pointer: the
// order holds while it moves over the list, and until it has rested.
func TestThePinnedOrderHoldsUnderThePointer(t *testing.T) {
	r, _ := sideRig(t)
	r.app.prefs.change(func(p *Prefs) {
		*p = tracking()
		p.Pinned = map[string]time.Time{"s1": fixedNow, "s3": fixedNow}
	})
	settle(r.tt)
	r.wantOrder("at first", "Fix login", "alpha", "Apple", "alpha", "beta", "Zebra", "Old news")
	if err := r.tt.Hover("Apple"); err != nil {
		t.Fatal(err)
	}
	list := sideList()
	list[2].Last = lastRun("failed", 0)
	r.app.convs.sessions.hear(list)
	r.tt.Frame()
	r.wantOrder("under the pointer", "Fix login", "alpha", "Apple", "alpha", "beta", "Zebra", "Old news")
	r.tt.Advance(holdRest)
	r.tt.Frame()
	r.wantOrder("once the pointer rested", "Apple", "alpha", "Fix login", "alpha", "beta", "Zebra", "Old news")
}

// A day folds and unfolds by its header, which the window keeps, and opening
// a conversation of a folded day unfolds it.
func TestADayFoldsByItsHeader(t *testing.T) {
	r, path := sideRig(t)
	r.view("Date")
	r.closePanel()
	if r.tt.HasExactText("Old news") {
		t.Fatalf("a day older than yesterday shows its cards at first: %q", r.tt.Texts())
	}
	if err := r.tt.Click("Fold Today"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	if days := loadPrefs(path).Days; !days["today"] || r.tt.HasExactText("Zebra") {
		t.Errorf("Today did not fold: the file keeps %v, the window shows %q", days, r.tt.Texts())
	}
	r.app.open("s4")
	settle(r.tt)
	if days := loadPrefs(path).Days; days["older"] || !r.tt.HasExactText("Old news") {
		t.Errorf("opening a conversation of a folded day left it folded: %v, %q", days, r.tt.Texts())
	}
}

// How tall the list is reckoned to be is how tall it is drawn, at every size
// and in every way to group, with pinned cards and with folded groups: the
// fit rests on it.
func TestTheReckonedHeightIsTheDrawnOne(t *testing.T) {
	for _, size := range sideSizes {
		for _, g := range groupings {
			a := cardApp(t, Prefs{SideSize: size.value, SideGroup: g.value, SideFit: true, Pinned: map[string]time.Time{"a2": fixedNow, "a5": fixedNow}})
			tt := ui.NewTester(a.View, sideSnapWidth, 4000)
			settle(tt)
			in := a.side.fit.last
			if got := a.side.fit.folds(); got.others != foldOf(size.value) || got.pinned != foldOf(size.value) {
				t.Errorf("%s by %s: in a room of %v the cards are drawn at %+v", size.value, g.value, in.room, got)
			}
			reckoned, drawn := in.heights.pinned[0]+in.heights.others[0], a.side.fit.drawn()
			if d := reckoned - drawn; d > fitSlack || d < -fitSlack {
				t.Errorf("%s by %s: the list is reckoned %v tall and drawn %v", size.value, g.value, reckoned, drawn)
			}
		}
	}
}

// In a sidebar too short for its cards, the idle ones lose their lines first,
// and the card that runs keeps its own. With shrink to fit off, every card
// stays at the size chosen.
func TestCardsShrinkToFitTheSidebar(t *testing.T) {
	p := Prefs{SideSize: sideFull, SideFit: true}
	a := cardApp(t, p)
	tt := ui.NewTester(a.View, sideSnapWidth, 4000)
	settle(tt)
	in := a.side.fit.last
	full, quiet := in.heights.others[0], in.heights.others[1]
	if quiet >= full {
		t.Fatalf("with the idle cards folded the list is %v tall, and %v with none", quiet, full)
	}
	// The room the list has is the window's less what stands over and under it.
	chrome := 4000 - in.room
	a = cardApp(t, p)
	tt = ui.NewTester(a.View, sideSnapWidth, chrome+(full+quiet)/2)
	settle(tt)
	if got, want := a.side.fit.folds().others, (cardFold{quiet: sideCompact, busy: sideFull}); got != want {
		t.Errorf("in a room between the two the cards are drawn at %+v, want %+v", got, want)
	}
	if !tt.HasExactText("3 of 5 · 核对金额和日期") {
		t.Errorf("the card that runs lost its steps: %q", tt.Texts())
	}
	if tt.HasText("写了三个版本") {
		t.Errorf("an idle card kept its line: %q", tt.Texts())
	}
	if d := a.side.fit.drawn() - a.side.fit.last.room; d > fitSlack {
		t.Errorf("the fitted list is %v taller than its room", d)
	}
	p.SideFit = false
	a = cardApp(t, p)
	tt = ui.NewTester(a.View, sideSnapWidth, chrome+(full+quiet)/2)
	settle(tt)
	if got := a.side.fit.folds().others; got != foldOf(sideFull) || !tt.HasText("写了三个版本") {
		t.Errorf("with shrink to fit off the cards are drawn at %+v: %q", got, tt.Texts())
	}
}

// The cards that shrank stay small for a while though the window grows no
// taller and the list gets shorter, and then grow back.
func TestShrunkCardsGrowBackAfterAWhile(t *testing.T) {
	p := Prefs{SideSize: sideFull, SideFit: true}
	a := cardApp(t, p)
	tt := ui.NewTester(a.View, sideSnapWidth, 4000)
	settle(tt)
	in := a.side.fit.last
	chrome := 4000 - in.room
	a = cardApp(t, p)
	tt = ui.NewTester(a.View, sideSnapWidth, chrome+(in.heights.others[0]+in.heights.others[1])/2)
	settle(tt)
	if a.side.fit.folds().others == foldOf(sideFull) {
		t.Fatal("the cards did not shrink")
	}
	a.convs.sessions.hear(a.convs.sessions.Peek()[:4])
	settle(tt)
	if a.side.fit.folds().others == foldOf(sideFull) {
		t.Error("the cards grew back at once")
	}
	tt.Advance(fitSettle)
	settle(tt)
	if got := a.side.fit.folds().others; got != foldOf(sideFull) {
		t.Errorf("%v after they shrank, with room again, the cards are drawn at %+v", fitSettle, got)
	}
}

// The view panel turns shrink to fit on and off, which the window keeps.
func TestTheViewPanelTurnsShrinkToFitOnAndOff(t *testing.T) {
	r, path := sideRig(t)
	if loadPrefs(path).SideFit {
		t.Fatal("shrink to fit starts on by default")
	}
	r.view("Shrink to fit")
	if !loadPrefs(path).SideFit {
		t.Error("the switch left shrink to fit off")
	}
	r.view("Shrink to fit")
	if loadPrefs(path).SideFit {
		t.Error("the switch left shrink to fit on")
	}
}
