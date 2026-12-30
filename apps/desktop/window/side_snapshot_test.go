package window

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The size a snapshot of the sidebar is drawn at: the sidebar, the room the
// panel of the view reaches over, and the narrowest conversation beside
// which the sidebar stays.
const (
	sideSnapWidth  = sidebarWidth + 1 + roomConversation
	sideSnapHeight = 640
)

// sideSample is the ten conversations of the design sheet of the sidebar,
// in the folders it names, as the Daemon lists them: the most recent first.
func sideSample() []contract.SessionInfo {
	ago := func(d time.Duration) time.Time { return fixedNow.Add(-d) }
	in := func(dir string) string { return "/Users/sam/" + dir }
	return []contract.SessionInfo{
		{ID: "a1", Title: "整理发票", Workspace: in("发票"), UpdatedAt: ago(0), CreatedAt: ago(30 * day), Running: true},
		{ID: "a2", Title: "修登录页的报错", Workspace: in("my-site"), UpdatedAt: ago(12 * time.Minute), CreatedAt: ago(9 * day)},
		{ID: "a3", Title: "核对五月的对账单", Workspace: in("发票"), UpdatedAt: ago(48 * time.Minute), CreatedAt: ago(20 * day)},
		{ID: "a4", Title: "给奶奶写生日贺卡", UpdatedAt: ago(2 * time.Hour), CreatedAt: ago(2 * time.Hour)},
		{ID: "a5", Title: "升级依赖", Workspace: in("my-site"), UpdatedAt: ago(5 * time.Hour), CreatedAt: ago(40 * day)},
		{ID: "a6", Title: "清理重复的照片", Workspace: in("照片"), UpdatedAt: ago(26 * time.Hour), CreatedAt: ago(26 * time.Hour)},
		{ID: "a7", Title: "按地点给照片分类", Workspace: in("照片"), UpdatedAt: ago(2 * day), CreatedAt: ago(3 * day)},
		{ID: "a8", Title: "做一份报销单模板", Workspace: in("发票"), UpdatedAt: ago(3 * day), CreatedAt: ago(4 * day)},
		{ID: "a9", Title: "周末去哪里玩", UpdatedAt: ago(4 * day), CreatedAt: ago(4 * day)},
		{ID: "a10", Title: "加上深色模式", Workspace: in("my-site"), UpdatedAt: ago(6 * day), CreatedAt: ago(6 * day)},
	}
}

// sideApp is the sample App with the list given, the conversation "a3" open
// and the view of p.
func sideApp(list []contract.SessionInfo, p Prefs) *App {
	a := sampleApp()
	a.convs.sessions.hear(list)
	a.prefs.Set(p)
	a.convs.selected.Set("a3")
	return a
}

// snapSide draws the sidebar of an App, in both appearances, after started
// has done what the snapshot shows.
func snapSide(t *testing.T, name string, a *App, started func(*ui.Tester)) {
	t.Helper()
	snapEach(t, name, image.Pt(sideSnapWidth, sideSnapHeight), a.View, func(tt *ui.Tester) {
		tt.SetScale(snapScale)
		settle(tt)
		started(tt)
		settle(tt)
	})
}

// nothing is what a snapshot does when it shows the sidebar as it opens.
func nothing(*ui.Tester) {}

// The sidebar in the three ways to group, with its panel open, with a
// header under the pointer, with a filter on, and with folders that need
// their parents' names or are long.
func TestSnapshotSidebar(t *testing.T) {
	for _, g := range groupings {
		snapSide(t, "side-"+g.value, sideApp(sideSample(), Prefs{SideGroup: g.value, Folded: []string{"/Users/sam/照片"}}), nothing)
	}
	snapSide(t, "side-panel", sideApp(sideSample(), Prefs{}), func(tt *ui.Tester) {
		if err := tt.Click("View"); err != nil {
			t.Fatal(err)
		}
	})
	// The menu of a row, over the panel it opens from.
	snapSide(t, "side-panel-menu", sideApp(sideSample(), Prefs{SideSort: sortCreated, SideFit: true}), func(tt *ui.Tester) {
		for _, label := range []string{"View", "Sort by"} {
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			settle(tt)
		}
	})
	snapSide(t, "side-panel-details", sideApp(sideSample(), Prefs{}), func(tt *ui.Tester) {
		for _, label := range []string{"View", "Details"} {
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			settle(tt)
		}
	})
	snapSide(t, "side-hover", sideApp(sideSample(), Prefs{Folded: []string{"/Users/sam/照片"}}), func(tt *ui.Tester) {
		if err := tt.Hover("my-site"); err != nil {
			t.Fatal(err)
		}
	})
	snapSide(t, "side-hover-folded", sideApp(sideSample(), Prefs{Folded: []string{"/Users/sam/发票"}}), func(tt *ui.Tester) {
		if err := tt.Hover("发票"); err != nil {
			t.Fatal(err)
		}
	})
	snapSide(t, "side-filter", sideApp(sideSample(), Prefs{SideShow: showRunning}), nothing)
	snapSide(t, "side-filter-panel", sideApp(sideSample(), Prefs{SideShow: showWeek, SideGroup: groupDate}), func(tt *ui.Tester) {
		if err := tt.Click("View"); err != nil {
			t.Fatal(err)
		}
	})
	same := sideSample()[:3:3]
	same = append(same,
		contract.SessionInfo{ID: "b1", Title: "Make the site faster", Workspace: "/Users/sam/dev/my-site", UpdatedAt: fixedNow.Add(-time.Hour)},
		contract.SessionInfo{
			ID: "b2", Title: "A conversation in a folder with a very long name", UpdatedAt: fixedNow.Add(-90 * time.Minute),
			Workspace: "/Users/sam/a-folder-with-a-name-too-long-for-the-sidebar",
		},
		contract.SessionInfo{
			ID: "b3", Title: "In the folder of the same long name", UpdatedAt: fixedNow.Add(-100 * time.Minute),
			Workspace: "/Users/sam/dev/a-folder-with-a-name-too-long-for-the-sidebar",
		})
	snapSide(t, "side-same-names", sideApp(same, Prefs{Folded: []string{"/Users/sam/dev/my-site"}}), nothing)
}
