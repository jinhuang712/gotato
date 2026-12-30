package window

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// headAt is the middle of the line of the sidebar that shows a text.
func (r *rig) headAt(text string) ui.Point {
	r.t.Helper()
	box, ok := r.tt.Find(text)
	if !ok {
		r.t.Fatalf("the sidebar shows no %q: %q", text, r.tt.Texts())
	}
	return box.Center()
}

// hold presses the header named name and moves it a little, so that it is up.
func (r *rig) hold(name string) ui.Point {
	r.t.Helper()
	at := r.headAt(name)
	r.tt.MoveTo(at)
	r.tt.Press(at, 0)
	at.Y += cardFar
	r.tt.MoveTo(at)
	settle(r.tt)
	return at
}

// carryTo moves what the pointer holds to a point, on its way a few points at a
// time as a hand does, and returns the orders the sidebar showed.
func (r *rig) carryTo(from, to ui.Point, shown func() []string) [][]string {
	orders := [][]string{shown()}
	const steps = 60
	for i := 1; i <= steps; i++ {
		way := float32(i) / steps
		r.tt.MoveTo(ui.Point{X: mix(from.X, to.X, way), Y: mix(from.Y, to.Y, way)})
		settle(r.tt)
		if now := shown(); !slices.Equal(now, orders[len(orders)-1]) {
			orders = append(orders, now)
		}
	}
	return orders
}

// A gap inside the first group keeps a dragged folder first, including
// when the pointer returns from below the last row.
func TestDraggingAcrossARowGapKeepsTheFolderInPlace(t *testing.T) {
	r, _ := sideRig(t)
	settle(r.tt)
	gap := r.headAt("beta")
	gap.Y += headHeight/2 + float32(sideRowGap)/2
	below := r.headAt("Apple")
	below.Y += cardLeast
	r.hold("beta")
	r.tt.MoveTo(gap)
	settle(r.tt)
	r.wantOrder("over the gap", "beta", "Zebra", "Old news", "alpha", "Fix login", "Apple")
	r.tt.MoveTo(below)
	settle(r.tt)
	r.wantOrder("below the list", "alpha", "Fix login", "Apple", "beta", "Zebra", "Old news")
	r.tt.MoveTo(gap)
	settle(r.tt)
	r.tt.Release(gap)
	settle(r.tt)
	r.wantOrder("back at the gap", "beta", "Zebra", "Old news", "alpha", "Fix login", "Apple")
}

// When the other cards shrink first, a drag still counts the full height
// of the pinned cards above the folders.
func TestFolderDragMeasuresPinnedCards(t *testing.T) {
	a := cardApp(t, Prefs{SideFit: true, Pinned: map[string]time.Time{"a2": fixedNow, "a4": fixedNow, "a9": fixedNow}})
	side := drawSide(t, a, sideSnapHeight)
	box, _ := side.list()
	order := &a.side.order
	groups, _ := order.spans("")
	first := groups[0]
	drawn := order.heads[first.dir].LayoutBounds().Y - box.Y
	if d := first.from - drawn; d > fitSlack || d < -fitSlack {
		t.Errorf("first folder starts at %v during drag, drawn at %v", first.from, drawn)
	}
}

// A folder dragged by its header stays where it is let go, whatever happens in
// it later, and its group is not folded by the drag. Reset order gives the
// order back to the sort.
func TestAFolderIsDraggedByItsHeader(t *testing.T) {
	r, path := sideRig(t)
	settle(r.tt)
	r.wantOrder("before", "beta", "Zebra", "Old news", "alpha", "Fix login", "Apple")
	from := r.hold("beta")
	end := r.headAt("Apple")
	orders := r.carryTo(from, end, r.order)
	if len(orders) != 2 {
		t.Errorf("the list changed its order %d times on the way: %q", len(orders)-1, orders)
	}
	if len(loadPrefs(path).SideOrder) != 0 {
		t.Error("the order is kept before the drop")
	}
	r.tt.Release(end)
	settle(r.tt)
	r.wantOrder("dropped", "alpha", "Fix login", "Apple", "beta", "Zebra", "Old news")
	if got := loadPrefs(path).SideOrder; !slices.Equal(got, []string{alphaDir, betaDir}) {
		t.Errorf("the file keeps %q", got)
	}

	list := append(sideList(), contract.SessionInfo{ID: "s5", Title: "Yesterday", Workspace: "/work/new", UpdatedAt: fixedNow})
	list[0].UpdatedAt = fixedNow
	r.app.convs.sessions.hear(list)
	settle(r.tt)
	r.wantOrder("after a change in beta and a new folder", "alpha", "Fix login", "Apple", "beta", "Zebra", "Old news", "Yesterday")

	r.choose("alpha", "Reset order")
	settle(r.tt)
	r.wantOrder("reset", "beta", "Zebra", "Old news", "Yesterday", "alpha", "Fix login", "Apple")
	if got := loadPrefs(path).SideOrder; len(got) != 0 {
		t.Errorf("the file still keeps %q", got)
	}
	if err := r.tt.RightClick("alpha"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	if r.shows("Reset order") {
		t.Error("the menu offers to reset an order nobody gave")
	}
}

// Workspaces are dragged among Workspaces and folders among folders.
func TestAWorkspaceStaysOverTheFolders(t *testing.T) {
	r := spaceSide(t)
	from := r.hold("Taxes")
	end := r.headAt("Fix login")
	r.carryTo(from, end, r.sideOrder)
	r.tt.Release(end)
	settle(r.tt)
	r.wantSide("Taxes to the end", "Boat", "Garden", "Taxes", "Sort the receipts", "Find the forms", "beta", "Zebra", "Old news", "alpha", "Fix login")
	if r.app.panes.shown() == paneWorkspace {
		t.Error("the drag opened the Workspace")
	}
	from = r.hold("alpha")
	end = r.headAt("Boat")
	r.carryTo(from, end, r.sideOrder)
	r.tt.Release(end)
	settle(r.tt)
	r.wantSide("alpha to the top", "Boat", "Garden", "Taxes", "Sort the receipts", "Find the forms", "alpha", "Fix login", "beta", "Zebra", "Old news")
}

// Conversations stays under the folders: it is not picked up, and a folder let go
// below it goes over it.
func TestConversationsStaysUnderTheFolders(t *testing.T) {
	r, path := sideRig(t)
	r.app.convs.sessions.hear(append(sideList(), contract.SessionInfo{ID: "free", Title: "Loose end", UpdatedAt: fixedNow}))
	settle(r.tt)
	top := r.headAt("beta")
	r.carryTo(r.hold(conversationsGroup), top, r.order)
	if r.app.side.order.up.Peek() != nil {
		t.Error("Conversations was picked up")
	}
	r.tt.Release(top)
	settle(r.tt)
	r.wantOrder("after a drag of Conversations", "beta", "Zebra", "Old news", "alpha", "Fix login", "Apple")

	end := r.headAt("Loose end")
	end.Y += 2 * cardLeast
	r.carryTo(r.hold("beta"), end, r.order)
	r.tt.Release(end)
	settle(r.tt)
	r.wantOrder("beta let go below Conversations", "alpha", "Fix login", "Apple", "beta", "Zebra", "Old news")
	if loose, last := r.headAt(conversationsGroup).Y, r.headAt("Old news").Y; loose < last {
		t.Errorf("Conversations stands at %v, over the last folder's card at %v", loose, last)
	}
	if got := loadPrefs(path).SideOrder; !slices.Equal(got, []string{alphaDir, betaDir}) {
		t.Errorf("the file keeps %q", got)
	}
}

// Escape takes a drag back, and a header let go beside the list goes where the
// list showed it.
func TestHowADragOfAFolderEnds(t *testing.T) {
	r, path := sideRig(t)
	settle(r.tt)
	r.carryTo(r.hold("beta"), r.headAt("Apple"), r.order)
	r.wantOrder("on the way", "alpha", "Fix login", "Apple", "beta", "Zebra", "Old news")
	r.tt.Key(0, ui.KeyEscape)
	r.tt.Release(r.headAt("Apple"))
	settle(r.tt)
	r.wantOrder("after Escape", "beta", "Zebra", "Old news", "alpha", "Fix login", "Apple")
	if got := loadPrefs(path).SideOrder; len(got) != 0 {
		t.Errorf("Escape kept %q", got)
	}

	under := r.headAt("Apple")
	r.carryTo(r.hold("beta"), under, r.order)
	beside := ui.Point{X: 600, Y: under.Y}
	r.tt.MoveTo(beside)
	settle(r.tt)
	r.tt.Release(beside)
	settle(r.tt)
	r.wantOrder("let go beside the list", "alpha", "Fix login", "Apple", "beta", "Zebra", "Old news")
	if a := r.app; a.side.order.up.Peek() != nil || a.side.order.tried.Peek() != nil {
		t.Error("the drag has not ended")
	}
}

// With more folders than fit, the list scrolls while a group is held at its
// foot, and the group goes under those that came into view. The one that was
// let go stands in the list again.
func TestADraggedFolderScrollsTheList(t *testing.T) {
	r, path := sideRig(t)
	var list []contract.SessionInfo
	const folders = 30
	for i := range folders {
		list = append(list, contract.SessionInfo{
			ID: fmt.Sprintf("s%d", i), Title: fmt.Sprintf("Task %d", i), Workspace: fmt.Sprintf("/work/f%02d", i),
			UpdatedAt: fixedNow.Add(-time.Duration(i) * time.Minute),
		})
	}
	r.app.convs.sessions.hear(list)
	settle(r.tt)
	from := r.hold("f00")
	foot := ui.Point{X: from.X, Y: r.headAt("Settings").Y - 2*headHeight}
	r.carryTo(from, foot, r.tt.Texts)
	const moment = 100 * time.Millisecond
	for waited := time.Duration(0); waited < 10*time.Second && !r.shows("Task 29"); waited += moment {
		r.tt.Advance(moment)
	}
	if !r.shows("Task 29") {
		t.Fatalf("the list never came to its end: %q", r.tt.Texts())
	}
	r.tt.Advance(time.Second)
	r.tt.MoveTo(ui.Point{X: foot.X, Y: foot.Y + 1})
	r.tt.Release(foot)
	settle(r.tt)
	order := loadPrefs(path).SideOrder
	if at := slices.Index(order, "/work/f00"); len(order) != folders || at < folders-3 {
		t.Errorf("the folder went to place %d of %q", at, order)
	}
	shown := countText(r.tt.Texts(), "Task 0")
	if shown > 1 || r.app.side.order.up.Peek() != nil {
		t.Errorf("the group still shows on the pointer: %d times", shown)
	}
}

// The folders the list does not show keep their places as the others move.
func TestReordered(t *testing.T) {
	for _, c := range []struct{ before, shown, want []string }{
		{nil, []string{"b", "a"}, []string{"b", "a"}},
		{[]string{"a", "x", "b"}, []string{"b", "a"}, []string{"b", "x", "a"}},
		{[]string{"a", "x"}, []string{"c", "a"}, []string{"c", "x", "a"}},
	} {
		if got := reordered(c.before, c.shown); !reflect.DeepEqual(got, c.want) {
			t.Errorf("reordered(%q, %q) = %q, want %q", c.before, c.shown, got, c.want)
		}
	}
}

// The header under the pointer, over the group it left faint where it goes.
func TestSnapshotDraggedFolder(t *testing.T) {
	snapSide(t, "side-drag", sideApp(sideSample(), Prefs{}), func(tt *ui.Tester) {
		r := &rig{t: t, tt: tt}
		from := r.hold("my-site")
		to := r.headAt("清理重复的照片")
		r.carryTo(from, ui.Point{X: to.X + 20, Y: to.Y + 24}, tt.Texts)
	})
}
