package window

import (
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

// hairlines are how far down the window the lines of the sidebar stand that go
// from 18 points after its left edge to 18 before its right one.
func (r *rig) hairlines() []float32 {
	const inset = 18
	img := r.tt.Image()
	from, to := inset*markScale, (sidebarWidth-inset)*markScale
	var tops []float32
	drawn := false
	for y := headerHeight * markScale; y < img.Rect.Max.Y; y++ {
		ground, ink := img.RGBAAt(from-1, y), img.RGBAAt(from, y)
		line := ink != ground && img.RGBAAt(to, y) == ground
		for x := from; line && x < to; x++ {
			line = img.RGBAAt(x, y) == ink
		}
		if line && !drawn {
			tops = append(tops, float32(y)/markScale)
		}
		drawn = line
	}
	return tops
}

// The lines are drawn in the gaps: under the toolbar, and between the last text
// of a section and the first of the next, also where a card has no header over it.
// None is drawn over an empty list.
func TestSectionLinesStandInTheGaps(t *testing.T) {
	r, _ := sideRig(t)
	r.tt.SetScale(markScale)
	list := append(sideList(), contract.SessionInfo{ID: "free", Title: "Loose end", UpdatedAt: fixedNow.Add(-day)})
	r.app.convs.sessions.hear(list)
	pins := map[string]time.Time{"s3": fixedNow}
	for _, c := range []struct {
		name  string
		prefs Prefs
		// gaps are the texts right over and under each line.
		gaps [][2]string
	}{
		{"by folder", Prefs{Pinned: pins}, [][2]string{{"Search", "Pinned"}, {"Apple", "beta"}, {"Fix login", conversationsGroup}}},
		{"no groups", Prefs{Pinned: pins, SideGroup: groupNone}, [][2]string{{"Search", "Pinned"}, {"Apple", "Zebra"}}},
		{"no groups, Pinned folded", Prefs{Pinned: pins, PinnedFolded: true, SideGroup: groupNone}, [][2]string{{"Search", "Pinned"}, {"Pinned", "Zebra"}}},
		{"no groups, no pins", Prefs{SideGroup: groupNone}, [][2]string{{"Search", "Zebra"}}},
		{"all hidden", Prefs{SideShow: showRunning}, nil},
	} {
		c.prefs.SideSize = sideMinimal
		r.app.prefs.change(func(p *Prefs) { *p = c.prefs })
		settle(r.tt)
		lines := r.hairlines()
		if len(lines) != len(c.gaps) {
			t.Errorf("%s: lines are drawn at %v, want %d", c.name, lines, len(c.gaps))
			continue
		}
		for i, gap := range c.gaps {
			if over, under := r.headAt(gap[0]).Y, r.headAt(gap[1]).Y; lines[i] <= over || lines[i] >= under {
				t.Errorf("%s: a line is drawn at %v, want it between %q at %v and %q at %v", c.name, lines[i], gap[0], over, gap[1], under)
			}
		}
	}
}

// A conversation that goes over the first row of a section takes its line, and
// leaves the rename in that row alone.
func TestAMovedSectionLineKeepsARename(t *testing.T) {
	r, _ := sideRig(t)
	r.app.prefs.change(func(p *Prefs) {
		*p = Prefs{SideGroup: groupNone, Pinned: map[string]time.Time{"s3": fixedNow}}
	})
	settle(r.tt)
	first := renameTarget{id: "s2"}
	r.app.rename.start(first)
	settle(r.tt)
	r.tt.Type("Zebra cross")
	list := slices.Clone(sideList())
	list[1].UpdatedAt = fixedNow
	r.app.convs.sessions.hear(list)
	settle(r.tt)
	if got := sectionStarts(r.app.side.order.list.shown()); !slices.Equal(got, []string{"pinned", "s1"}) {
		t.Fatalf("the sections start at %q", got)
	}
	if now, draft := r.app.rename.target.Peek(), r.app.rename.draft.Peek(); now != first || draft != "Zebra cross" {
		t.Errorf("the rename is of %+v with %q", now, draft)
	}
}
