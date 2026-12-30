package window

import (
	"image/color"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

// sectionTiles are how far down the window the pairs of tiles in the middle of the
// sidebar stand, by their middles.
func (r *rig) sectionTiles() []float32 {
	r.t.Helper()
	const tilesWidth = 2*tileSide + tileGap
	const left = (sidebarWidth - tilesWidth) / 2.0
	img := r.tt.Image()
	at := func(x, y float32) color.RGBA { return img.RGBAAt(int(x*markScale), int(y*markScale)) }
	// tile reports whether a tile of its size and no more stands with its top left corner at x and y.
	tile := func(x, y float32) bool {
		const half = tileSide / 2.0
		ground, ink := at(x+half, y-half), at(x+half, y+half)
		return ink != ground && at(x+half, y+tileSide+half) == ground && at(x+half, y+tileSide-half/2) == ink
	}
	var tops []float32
	for y := float32(headerHeight); y < float32(img.Rect.Max.Y)/markScale-2*tileSide; y += 1.0 / markScale {
		first, second := tile(left, y), tile(left+tileSide+tileGap, y)
		beside := at(left-tileGap, y+tileSide/2.0) == at(left+tilesWidth+tileGap, y+tileSide/2.0) && at(left-tileGap, y+tileSide/2.0) == at(left+tileSide/2.0, y-tileSide/2.0)
		if first && second && beside && (len(tops) == 0 || y > tops[len(tops)-1]+tileSide) {
			tops = append(tops, y+tileSide/2.0)
		}
	}
	return tops
}

// The tiles are drawn in the gaps: under the toolbar, and between the last text of
// a section and the first of the next, also where a card has no header over it.
// They stand halfway, and none is drawn over an empty list.
func TestSectionTilesStandInTheGaps(t *testing.T) {
	r, _ := sideRig(t)
	r.tt.SetScale(markScale)
	list := append(sideList(), contract.SessionInfo{ID: "free", Title: "Loose end", UpdatedAt: fixedNow.Add(-day)})
	r.app.convs.sessions.hear(list)
	pins := map[string]time.Time{"s3": fixedNow}
	for _, c := range []struct {
		name  string
		prefs Prefs
		// gaps are the texts right over and under each pair.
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
		tiles := r.sectionTiles()
		if len(tiles) != len(c.gaps) {
			t.Errorf("%s: tiles are drawn at %v, want %d pairs", c.name, tiles, len(c.gaps))
			continue
		}
		for i, gap := range c.gaps {
			// A card has more room around its title than a header has around its name.
			const slack = rowPadY
			if middle := (r.headAt(gap[0]).Y + r.headAt(gap[1]).Y) / 2; tiles[i] < middle-slack || tiles[i] > middle+slack {
				t.Errorf("%s: a pair is drawn at %v, want it halfway between %q and %q at %v", c.name, tiles[i], gap[0], gap[1], middle)
			}
		}
	}
}

// The room over a line depends on the line before it: a section stands off most, a
// group after conversations less, and folded groups follow each other closely.
func TestRoomOverTheLines(t *testing.T) {
	head := func(kind itemKind, key string) sideItem {
		return sideItem{kind: kind, key: key, path: key}
	}
	row := sideItem{kind: itemRow, key: "row"}
	got := lineGaps([]sideItem{
		head(itemWorkspace, "taxes"), head(itemWorkspace, "garden"), row,
		head(itemWorkspace, "boat"), head(itemFolder, "alpha"), {kind: itemMore, key: "more"},
	})
	want := map[string]lineGap{"taxes": {firstRoom, true}, "boat": {groupRoom, false}, "alpha": {sectionRoom, true}}
	if !maps.Equal(got, want) {
		t.Errorf("the room over the lines is %v, want %v", got, want)
	}
	if got := lineGaps(nil); len(got) != 0 {
		t.Errorf("an empty list has room over %v", got)
	}
}

// A conversation that goes over the first row of a section takes its tiles, and
// leaves the rename in that row alone.
func TestAMovedSectionStartKeepsARename(t *testing.T) {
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
