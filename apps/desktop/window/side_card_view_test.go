package window

import (
	"image/color"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// cardSample is the conversations of the approved sheet of the cards: one that
// runs, one done, one failed, and idle ones, of which "a3" is the open one.
func cardSample() []contract.SessionInfo {
	list := sideSample()
	replies := map[string]string{
		"a3": "对账单和发票差 120 元，是 5 月 18 日那笔退款。", "a8": "模板放在桌面，名字是 **报销单.xlsx**。", "a10": "深色模式跟着系统走，设置里也能改。",
		"a2": "修好了：会话过期后没有清掉旧的 `token`。\n\n加了一个测试，全部通过。现在可以发布了。", "a4": "写了三个版本，第二个最像你平时说话。", "a9": "推荐去海边，周六多云，不晒。",
	}
	for i, s := range list {
		status := "canceled"
		switch s.ID {
		case "a1":
			continue
		case "a2":
			status = "completed"
		case "a5":
			status = "failed"
		}
		list[i].Last = &contract.LastRun{Status: status, EndedAt: s.UpdatedAt, Reply: replies[s.ID], Error: "model_failure"}
	}
	return list
}

// cardApp is the sample App with cardSample, whose running conversation does
// what the sheet says.
func cardApp(t *testing.T, p Prefs) *App {
	t.Helper()
	p.SeenSince, p.Folded = tracking().SeenSince, []string{"/Users/sam/照片"}
	a := sideApp(cardSample(), p)
	cv := newConversation("a1", func() {})
	events := invoiceEvents(t)
	for _, e := range events[:readingAt(events)] {
		cv.live.Peek().Apply(e)
	}
	a.convs.byID["a1"] = cv
	return a
}

// The cards in every size, under folders and under dates, and one of them
// under the pointer, with the focus, open while it runs, and renamed.
func TestSnapshotCards(t *testing.T) {
	for _, size := range sideSizes {
		for _, g := range groupings {
			snapSide(t, "conv-"+size.value+"-"+g.value, cardApp(t, Prefs{SideSize: size.value, SideGroup: g.value}), nothing)
		}
		renamed := cardApp(t, Prefs{SideSize: size.value})
		snapSide(t, "conv-"+size.value+"-rename", renamed, func(*ui.Tester) { renamed.rename.start(renameTarget{id: "a2"}) })
	}
	pins := map[string]time.Time{"a1": fixedNow, "a2": fixedNow, "a5": fixedNow, "a9": fixedNow}
	for _, size := range sideSizes {
		snapSide(t, "conv-"+size.value+"-pinned", cardApp(t, Prefs{SideSize: size.value, Pinned: pins}), nothing)
	}
	snapSide(t, "conv-pinned-folded", cardApp(t, Prefs{SideSize: sideFull, Pinned: pins, PinnedFolded: true}), nothing)
	snapSide(t, "conv-fit", cardApp(t, Prefs{SideSize: sideFull, SideFit: true}), nothing)
	snapSide(t, "conv-fit-pinned", cardApp(t, Prefs{SideSize: sideFull, SideFit: true, Pinned: pins}), nothing)
	snapSide(t, "conv-fit-panel", cardApp(t, Prefs{SideSize: sideFull, SideFit: true}), func(tt *ui.Tester) {
		if err := tt.Click("View"); err != nil {
			t.Fatal(err)
		}
	})
	snapSide(t, "conv-date-unfolded", cardApp(t, Prefs{SideSize: sideFull, SideGroup: groupDate, Days: map[string]bool{"week": false}}), nothing)
	snapSide(t, "conv-hover", cardApp(t, Prefs{}), func(tt *ui.Tester) {
		if err := tt.Hover("修登录页的报错"); err != nil {
			t.Fatal(err)
		}
	})
	a := cardApp(t, Prefs{})
	a.convs.selected.Set("a1")
	snapSide(t, "conv-open-running", a, nothing)
	// Each folder is folded, and the failure is in one of its own.
	folded := cardApp(t, Prefs{})
	list := folded.convs.sessions.Peek()
	for i, s := range list {
		if s.ID == "a5" {
			list[i].Workspace = "/Users/sam/照片"
		}
	}
	for _, s := range list {
		if dir := s.Workspace; !slices.Contains(folded.prefs.Peek().Folded, dir) {
			folded.side.toggleFold(dir)
		}
	}
	folded.convs.selected.Set("")
	snapSide(t, "conv-folded", folded, nothing)
	snapSide(t, "conv-panel", cardApp(t, Prefs{}), func(tt *ui.Tester) {
		if err := tt.Click("View"); err != nil {
			t.Fatal(err)
		}
	})
}

// rename starts to rename the conversation of a title by its menu.
func rename(t *testing.T, tt *ui.Tester, title string) {
	t.Helper()
	if err := tt.RightClick(title); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("Rename"); err != nil {
		t.Fatal(err)
	}
}

// A title stands at one place whatever its card's state, in line with the name
// of its folder, and the cards under it stay where they are as it is renamed.
func TestCardTitlesLineUp(t *testing.T) {
	for _, size := range sideSizes {
		a := cardApp(t, Prefs{SideSize: size.value})
		tt := ui.NewTester(a.View, sideSnapWidth, sideSnapHeight)
		settle(tt)
		find := func(text string) ui.Rect {
			r, ok := tt.Find(text)
			if !ok {
				t.Fatalf("%s: no %q in %q", size.value, text, tt.Texts())
			}
			return r
		}
		x := find("发票").X
		for _, title := range []string{"整理发票", "做一份报销单模板", "修登录页的报错", "升级依赖"} {
			if got := find(title).X; got != x {
				t.Errorf("%s: %s stands at %v, the folder's name at %v", size.value, title, got, x)
			}
		}
		y := find("升级依赖").Y
		rename(t, tt, "修登录页的报错")
		settle(tt)
		if got := find("升级依赖").Y; got != y {
			t.Errorf("%s: a rename moved the card under it from %v to %v", size.value, y, got)
		}
	}
}

// The mark says the state in a word to a person who does not see it, and the
// word is part of what a screen reader reads of the card.
func TestCardStateIsSaid(t *testing.T) {
	a := cardApp(t, Prefs{SideSize: sideMinimal})
	tt := ui.NewTester(a.View, sideSnapWidth, sideSnapHeight)
	settle(tt)
	for _, name := range []string{"Running 整理发票 2 min", "Done 修登录页的报错 09:48", "Failed 升级依赖 05:00", "Stopped 做一份报销单模板 Nov 27"} {
		if _, ok := tt.AccessByRole(ui.RoleButton, name); !ok {
			t.Errorf("no card reads %q; the buttons are %v", name, buttonNames(tt))
		}
	}
}

// buttonNames are the names a screen reader reads of the buttons.
func buttonNames(tt *ui.Tester) []string {
	var names []string
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RoleButton {
			names = append(names, n.Name)
		}
	}
	return names
}

// A card over the visible part that grows as its Run ends does not move what
// shows, and a card that changes keeps the keyboard's focus.
func TestCardsChangeInPlace(t *testing.T) {
	list := make([]contract.SessionInfo, 60)
	for i := range list {
		list[i] = contract.SessionInfo{ID: "id" + strconv.Itoa(i), Title: "Talk " + strconv.Itoa(i), UpdatedAt: fixedNow.Add(-time.Duration(i) * time.Minute)}
	}
	a := sideApp(list, tracking())
	tt := ui.NewTester(a.View, sideSnapWidth, sideSnapHeight)
	settle(tt)
	set := func(i int, last *contract.LastRun) {
		next := append([]contract.SessionInfo{}, a.convs.sessions.Peek()...)
		next[i].Last = last
		a.convs.sessions.hear(next)
		settle(tt)
	}
	tt.Scroll(ui.Point{X: sidebarWidth / 2, Y: sideSnapHeight / 2}, 0, 1200)
	settle(tt)
	before, ok := tt.Find("Talk 25")
	if !ok {
		t.Fatalf("the list did not scroll: %q", tt.Texts())
	}
	if err := tt.Focus("Talk 25"); err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{2, 12} {
		set(i, lastRun("completed", time.Minute))
	}
	if after, _ := tt.Find("Talk 25"); after.Y != before.Y {
		t.Errorf("cards over the visible part moved it from %v to %v", before.Y, after.Y)
	}
	set(25, lastRun("completed", time.Minute))
	if !tt.Focused("Talk 25") {
		t.Error("the card lost the focus as its state changed")
	}
}

// The ground of a card fades as its state changes, and changes at once for a
// person who asks for less motion.
func TestCardGroundFades(t *testing.T) {
	for _, less := range []bool{false, true} {
		a := sideApp([]contract.SessionInfo{{ID: "s", Title: "Talk", UpdatedAt: fixedNow}}, tracking())
		tt := ui.NewTester(a.View, sideSnapWidth, sideSnapHeight)
		tt.SetReduceMotion(less)
		settle(tt)
		title, _ := tt.Find("Talk")
		at := func() color.RGBA { return tt.Image().RGBAAt(int(title.X)-rowIndent-2, int(title.Y+title.H/2)) }
		idle := at()
		a.convs.sessions.hear([]contract.SessionInfo{{ID: "s", Title: "Talk", UpdatedAt: fixedNow, Last: lastRun("completed", time.Minute)}})
		tt.Frame()
		tt.Frame()
		first := at()
		settle(tt)
		done := at()
		if done == idle {
			t.Fatal("a card that is done has no ground")
		}
		if (first == done) != less {
			t.Errorf("with less motion %v, the ground goes from %v over %v to %v", less, idle, first, done)
		}
	}
}

// The age of a Run moves on with the clock through one timer, with the Run
// the only thing that has an age under an hour.
func TestARunsAgeFollowsTheClock(t *testing.T) {
	a := cardApp(t, Prefs{SideSize: sideMinimal})
	list := a.convs.sessions.Peek()[:1]
	a.convs.sessions.hear(list)
	tt := ui.NewTesterWith(onTesterClock(a), sideSnapWidth, sideSnapHeight, ui.TesterOptions{Now: fixedNow})
	tt.Advance(time.Second)
	if !tt.HasExactText("2 min") {
		t.Fatalf("the window shows %q", tt.Texts())
	}
	tt.Advance(3 * time.Minute)
	if !tt.HasExactText("5 min") {
		t.Errorf("3 minutes later the window shows %q", tt.Texts())
	}
}
