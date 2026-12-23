package window

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// A group with no rows has no heading, and the first heading has no room over
// it.
func TestGroupLines(t *testing.T) {
	got := groupLines([]rowGroup[string]{{name: "None"}, {"First", 5, []string{"a", "b"}}, {"Second", 1, []string{"a"}}}, func(row string) string { return row })
	want := []groupLine[string]{
		{key: "First", head: true, name: "First", count: 5}, {key: "First-a", member: "a"}, {key: "First-b", member: "b"},
		{key: "Second", head: true, over: groupsApart, name: "Second", count: 1}, {key: "Second-a", member: "a"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the lines are %+v, want %+v", got, want)
	}
}

// longPage is a title longer than a line of the page.
func longPage(page int) string {
	return fmt.Sprintf("Page %d%s", page, strings.Repeat(" of the long handbook", 5))
}

// longSources has the conversation of a rig fetch so many pages, each
// with a title longer than a line, and opens the page of the sources.
func longSources(t *testing.T, pages int) *cardRig {
	t.Helper()
	r, k := filesRig(t)
	for i := range pages {
		k.changeCall(contract.ToolWebFetch, contract.WebFetchArgs{URL: fmt.Sprintf("https://docs.example.com/%d", i)}, map[string]string{contract.MetaTitle: longPage(i)})
	}
	k.rest()
	r.app.panes.showInspection(inspectionTarget{card: cardSources})
	settle(r.tt)
	return r
}

// A long title gives way to the host of its page, which ends where the count
// of the group does.
func TestALongTitleKeepsTheHost(t *testing.T) {
	r := longSources(t, 1)
	count, host := r.mustFind("1"), r.mustFind("docs.example.com")
	if count.X+count.W != host.X+host.W {
		t.Errorf("the host %v does not end where the count %v does", host, count)
	}
	row := r.mustFind(longPage(0) + ", web pages")
	if row.H != pageRow || host.X+host.W > row.X+row.W {
		t.Errorf("the row %v is not %v high or does not hold the host %v", row, pageRow, host)
	}
}

// A long page makes the rows in view and scrolls to the others.
func TestALongPageScrolls(t *testing.T) {
	const pages = 200
	r := longSources(t, pages)
	made := func() (n int) {
		for _, text := range r.tt.Texts() {
			if text == "docs.example.com" {
				n++
			}
		}
		return n
	}
	if n := made(); n == 0 || n > pages/4 {
		t.Errorf("the page made %d rows of %d", n, pages)
	}
	first := longPage(0) + ", web pages"
	if _, ok := r.tt.Find(first); ok {
		t.Fatal("the last row is made before the page scrolls")
	}
	r.tt.Scroll(r.mustFind("docs.example.com").Center(), 0, pages*pageRow)
	settle(r.tt)
	r.mustFind(first)
}
