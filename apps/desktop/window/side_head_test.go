package window

import (
	"image"
	"image/color"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The columns of every header in a sidebar of its usual width, in points: the
// middle of its mark, whose place its chevron takes, the start of its name, and
// the middle of its plus.
const (
	markMiddle = 25.5
	nameStart  = 41
	plusMiddle = 211
	// columnSlack is how far the ink of an icon may be off the middle of its box.
	columnSlack = 1
	// headsTall is a window every line of the header tests fits in.
	headsTall = 1400
)

const (
	keptDir  = "/Users/sam/kept"
	soloName = "one-more-folder-with-a-name-too-long-for-the-sidebar"
	soloDir  = "/Users/sam/" + soloName
	longDir  = "/Users/sam/a-folder-with-a-name-too-long-for-the-sidebar"
	twinDir  = "/Users/sam/dev/a-folder-with-a-name-too-long-for-the-sidebar"
	boatyard = "A Workspace with a name too long for the sidebar"
)

// headRig is a rig with a header of every kind: Pinned, named Workspaces,
// folders, two of them of one long name with their parents Home and dev, and
// Conversations.
func headRig(t *testing.T) *rig {
	t.Helper()
	r := spaceSide(t)
	spaces := spaceSpaces()
	spaces[0].Name = boatyard
	r.app.spaces.list.hear(contract.WorkspaceList{Workspaces: spaces})
	list := spaceSessions()
	for id, dir := range map[string]string{"free": "", "kept": keptDir, "solo": soloDir, "long": longDir, "twin": twinDir} {
		list = append(list, contract.SessionInfo{ID: id, Title: "Session " + id, Workspace: dir, UpdatedAt: fixedNow.Add(-time.Hour)})
	}
	r.app.convs.sessions.hear(list)
	r.app.pin("kept")
	r.tt.SetScale(markScale)
	r.tt.Resize(sideSnapWidth, headsTall)
	settle(r.tt)
	return r
}

// foldAll folds every group in the fixture.
func (r *rig) foldAll() {
	r.app.prefs.change(func(p *Prefs) {
		p.PinnedFolded = true
		p.Folded = []string{taxesDir, gardenDir, boatDir, alphaDir, betaDir, keptDir, soloDir, longDir, twinDir, ""}
	})
	settle(r.tt)
}

// onHead is a point of the header named name, x points into the window.
func (r *rig) onHead(name string, x float32) ui.Point {
	return ui.Point{X: x, Y: r.headAt(name).Y}
}

// onLine reports whether a part of the window stands on the line at y.
func onLine(it ui.AccessInfo, y float32) bool { return it.Bounds.Y < y && y < it.Bounds.Y+it.Bounds.H }

// plusOn is the plus of the header named name.
func (r *rig) plusOn(name string) ui.Rect {
	r.t.Helper()
	y := r.headAt(name).Y
	for _, it := range r.tt.AccessAll() {
		if it.Name == "New conversation here" && onLine(it, y) {
			return it.Bounds
		}
	}
	r.t.Fatalf("the header %q has no plus", name)
	return ui.Rect{}
}

// clicksAt clicks a point and lets the window come to rest.
func (r *rig) clicksAt(at ui.Point) {
	r.tt.ClickAt(at)
	settle(r.tt)
}

func offBy(got, want float32) bool { return got < want-columnSlack || got > want+columnSlack }

// Every header has its mark and its name in the same columns, whether its group is
// open or folded. Under the pointer the chevron takes the place of the mark: it
// points down on an open group and to the right on a folded one. A day has no mark.
func TestHeadersShareTheirColumns(t *testing.T) {
	r := headRig(t)
	s := &markScene{t: t, a: r.app, tt: r.tt}
	check := func(name string, marked, folded bool) {
		t.Helper()
		box := boxOf(t, r.tt, name)
		if box.X != nameStart {
			t.Errorf("%s, folded %v: the name starts at %v, want %v", name, folded, box.X, nameStart)
		}
		inColumn := func() ui.Rect {
			settle(r.tt)
			return s.inkIn(sidePad+rowPad-1, box.Center().Y-headHeight/2+1, nameStart-1, box.Center().Y+headHeight/2-1)
		}
		r.tt.MoveTo(ui.Point{X: 1, Y: 1})
		if mark := inColumn(); marked != (mark.W > 0) || marked && (offBy(mark.Center().X, markMiddle) || mark.W < headIcon/2) {
			t.Errorf("%s, folded %v: the mark is drawn at %v", name, folded, mark)
		}
		r.tt.MoveTo(box.Center())
		chevron := inColumn()
		pointsDown := chevron.W > chevron.H
		if offBy(chevron.Center().X, markMiddle) || pointsDown == folded || max(chevron.W, chevron.H) > chevronSize {
			t.Errorf("%s, folded %v: the chevron is drawn at %v", name, folded, chevron)
		}
	}
	for _, folded := range []bool{false, true} {
		r.app.prefs.change(func(p *Prefs) { p.SideGroup = groupFolder })
		settle(r.tt)
		if folded {
			r.foldAll()
		}
		for _, name := range []string{"Pinned", "Taxes", "Garden", boatyard, "alpha", "beta", conversationsGroup} {
			check(name, true, folded)
		}
		r.app.prefs.change(func(p *Prefs) { p.SideGroup = groupDate; p.Days = map[string]bool{"today": folded, "older": folded} })
		settle(r.tt)
		check("Pinned", true, folded)
		check("Today", false, folded)
		check("Older", false, folded)
	}
}

// The chevron shows for the keyboard on the button that folds, and goes with it. A
// click leaves the mark in its place once the pointer is gone.
func TestTheChevronFollowsTheKeyboard(t *testing.T) {
	r := headRig(t)
	s := &markScene{t: t, a: r.app, tt: r.tt}
	away := ui.Point{X: 1, Y: 1}
	for name, fold := range map[string]string{"Pinned": "Fold Pinned", "Taxes": "Fold Taxes", "alpha": "alpha"} {
		y := r.headAt(name).Y
		inColumn := func() ui.Rect {
			r.tt.MoveTo(away)
			settle(r.tt)
			return s.inkIn(markMiddle-headIcon/2, y-headIcon/2, markMiddle+headIcon/2, y+headIcon/2)
		}
		mark := inColumn()
		for range 2 {
			r.clicksAt(r.onHead(name, markMiddle))
		}
		if got := inColumn(); got != mark {
			t.Errorf("%s: after two clicks the column shows %v, want the mark at %v", name, got, mark)
		}
		if err := r.tt.Focus(fold); err != nil {
			t.Fatal(err)
		}
		if got := inColumn(); got.W <= got.H || got.W > chevronSize {
			t.Errorf("%s: with the keyboard on it the column shows %v, want the chevron", name, got)
		}
		// The tooltip of a card near the header would cover it.
		if err := r.tt.Focus("Settings"); err != nil {
			t.Fatal(err)
		}
		if got := inColumn(); got != mark {
			t.Errorf("%s: after the keyboard left the column shows %v, want the mark at %v", name, got, mark)
		}
	}
}

// Folded headers follow each other at the height shrink to fit reckons with.
func TestHeadersKeepTheirHeight(t *testing.T) {
	r := headRig(t)
	r.foldAll()
	const pitch = headHeight + headTop + sideRowGap
	heads := []string{"Pinned", "Taxes", boatyard, "Garden"}
	for i, want := range []float32{sectionRoom + pitch, pitch, pitch} {
		if got := r.headAt(heads[i+1]).Y - r.headAt(heads[i]).Y; got != want {
			t.Errorf("%s stands %v points under %s, want %v", heads[i+1], got, heads[i], want)
		}
	}
}

// strongest is the pixel of a box of a frame that differs most from its top left
// corner.
func strongest(img *image.RGBA, box ui.Rect, scale float32) color.RGBA {
	at := func(x, y float32) color.RGBA { return img.RGBAAt(int(x*scale), int(y*scale)) }
	ground := at(box.X, box.Y)
	best, far := ground, 0
	for y := box.Y; y < box.Y+box.H; y += 1 / scale {
		for x := box.X; x < box.X+box.W; x += 1 / scale {
			ink := at(x, y)
			if d := max(int(ink.G), int(ground.G)) - min(int(ink.G), int(ground.G)); d > far {
				best, far = ink, d
			}
		}
	}
	return best
}

// The names and the counts of all groups are drawn in the second ink in both
// appearances, and the name of the Workspace whose view shows in the first.
func TestHeaderInks(t *testing.T) {
	const scale, slack = 4, 10
	r := headRig(t)
	r.foldAll()
	r.clicks("Taxes")
	r.tt.MoveTo(ui.Point{X: 1, Y: 1})
	r.tt.Resize(sideSnapWidth, sideSnapHeight)
	r.tt.SetScale(scale)
	for _, dark := range []bool{false, true} {
		r.tt.SetDark(dark)
		settle(r.tt)
		frame := r.tt.Image()
		side := func(c style.Color) style.Color {
			light, night, _ := c.Pair()
			if dark {
				return night
			}
			return light
		}
		check := func(text string, ink, ground style.Color) {
			t.Helper()
			want, got := side(ink).Over(ground), strongest(frame, boxOf(t, r.tt, text), scale)
			if d := int(got.G) - int(want.G); d < -slack || d > slack {
				t.Errorf("dark %v: %q is drawn in %v, want %v", dark, text, got, want)
			}
		}
		chrome := side(colors.chrome)
		for _, text := range []string{"Pinned", "Garden", "alpha", conversationsGroup, "2"} {
			check(text, colors.text2, chrome)
		}
		check("Taxes", colors.text, side(colors.fill2).Over(chrome))
	}
	for state := cardRunning; state < cardStates; state++ {
		if got := (summaryRun{state, markLimit + 1}).countInk(); got != cardSigns[state].ink {
			t.Errorf("the number of %s is drawn in %v, want the ink of its mark", cardSigns[state].name, got)
		}
	}
}

// The column of the mark folds every group. After it the header of a Workspace opens
// its view and folds nothing, and any other header folds its group.
func TestWhereAHeaderFolds(t *testing.T) {
	r := headRig(t)
	folded := func(dir string) bool { return slices.Contains(r.app.prefs.Peek().Folded, dir) }
	r.clicksAt(r.onHead("Taxes", markMiddle))
	if !folded(taxesDir) || r.app.panes.shown() == paneWorkspace {
		t.Errorf("the chevron of a Workspace folded it: %v, and showed %v", folded(taxesDir), r.app.panes.shown())
	}
	r.clicksAt(r.onHead("Taxes", nameStart+1))
	if !folded(taxesDir) || !r.showsSpace("taxes") {
		t.Errorf("the name of a Workspace left it folded: %v, and opened %+v", folded(taxesDir), r.app.panes.now.Peek().space)
	}
	for i, x := range []float32{sidePad + 1, markMiddle, nameStart + 1, plusMiddle - plusSize} {
		want := i%2 == 0
		for name, dir := range map[string]string{"alpha": alphaDir, conversationsGroup: ""} {
			if r.clicksAt(r.onHead(name, x)); folded(dir) != want {
				t.Errorf("a click on %s at %v left it folded: %v", name, x, !want)
			}
		}
		if r.clicksAt(r.onHead("Pinned", x)); r.app.prefs.Peek().PinnedFolded != want {
			t.Errorf("a click on Pinned at %v left it folded: %v", x, !want)
		}
	}
	r.app.prefs.change(func(p *Prefs) { p.SideGroup = groupDate })
	settle(r.tt)
	if r.clicksAt(r.onHead("Today", markMiddle)); !r.app.prefs.Peek().Days["today"] {
		t.Error("the chevron of a day did not fold it")
	}
}

// The keyboard folds a Workspace on its chevron, and opens it on the rest of the
// header. It folds any other group on its header.
func TestHeadersByTheKeyboard(t *testing.T) {
	r := headRig(t)
	press := func(key ui.Key) {
		r.tt.Key(0, key)
		settle(r.tt)
	}
	focus := func(on string) {
		t.Helper()
		if err := r.tt.Focus(on); err != nil {
			t.Fatal(err)
		}
	}
	focus("Fold Taxes")
	press(ui.KeyEnter)
	if got := r.app.prefs.Peek().Folded; !slices.Equal(got, []string{taxesDir}) {
		t.Errorf("Enter on the chevron folded %q", got)
	}
	press(ui.KeySpace)
	if got := r.app.prefs.Peek().Folded; len(got) != 0 || r.app.panes.shown() == paneWorkspace {
		t.Errorf("Space on the chevron left %q folded and showed %v", got, r.app.panes.shown())
	}
	focus("alpha")
	press(ui.KeyEnter)
	focus("Garden")
	press(ui.KeyEnter)
	if !slices.Equal(r.app.prefs.Peek().Folded, []string{alphaDir}) || !r.showsSpace("garden") {
		t.Errorf("Enter on two headers folded %q and opened %+v", r.app.prefs.Peek().Folded, r.app.panes.now.Peek().space)
	}
}

// A header keeps the keyboard as its group folds and opens, so that a second
// press turns it back, and as what goes on in the folded group changes.
func TestAHeaderKeepsTheKeyboardAsItFolds(t *testing.T) {
	r := headRig(t)
	turns := func(open, folded string) {
		t.Helper()
		if err := r.tt.Focus(open); err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{folded, open, folded} {
			r.tt.Key(0, ui.KeyEnter)
			settle(r.tt)
			if !r.tt.Focused(want) {
				t.Fatalf("Enter on %q left the keyboard off %q", open, want)
			}
		}
	}
	turns("Fold Pinned", "Unfold Pinned")
	turns("Fold Taxes", "Unfold Taxes")
	turns("alpha", "alpha")
	list := slices.Clone(r.app.convs.sessions.Peek())
	for i := range list {
		list[i].Running = list[i].Workspace == alphaDir
	}
	r.app.convs.sessions.hear(list)
	settle(r.tt)
	if !r.tt.Focused("alpha") {
		t.Error("a Run in the folded group took the keyboard from its header")
	}
	r.app.prefs.change(func(p *Prefs) { p.SideGroup = groupDate })
	settle(r.tt)
	turns("Fold Today", "Unfold Today")
}

// The chevron of a Workspace opens the menu of its header, as the rest of the
// header does.
func TestTheChevronHasTheMenuOfItsHeader(t *testing.T) {
	r := headRig(t)
	r.tt.RightClickAt(r.onHead("Garden", markMiddle))
	settle(r.tt)
	r.pick("Open")
	settle(r.tt)
	if !r.showsSpace("garden") || len(r.app.prefs.Peek().Folded) != 0 {
		t.Errorf("Open in the menu showed %+v and folded %q", r.app.panes.now.Peek().space, r.app.prefs.Peek().Folded)
	}
}

// A screen reader is told whether the group of a header is open, by the button
// that folds it.
func TestHeadersSayWhetherTheyAreOpen(t *testing.T) {
	r := headRig(t)
	for _, folded := range []bool{false, true} {
		if folded {
			r.foldAll()
		}
		names := []string{"Fold Taxes", "Fold Pinned"}
		if folded {
			names = []string{"Unfold Taxes", "Unfold Pinned"}
		}
		for _, name := range names {
			if it, ok := r.tt.AccessByRole(ui.RoleButton, name); !ok || it.Expanded == folded {
				t.Errorf("folded %v: the button %q is there: %v, and says it is open: %v", folded, name, ok, it.Expanded)
			}
		}
		y := r.headAt("alpha").Y
		open := slices.ContainsFunc(r.tt.AccessAll(), func(it ui.AccessInfo) bool {
			return it.Role == ui.RoleButton && it.Expanded && onLine(it, y)
		})
		if open == folded {
			t.Errorf("folded %v: the header of a folder says it is open: %v", folded, open)
		}
	}
}

// A long name ends before the plus, as does the name of the parent after it, on
// an open group and on a folded one. The plus starts a conversation there
// without folding the group or opening its Workspace.
func TestLongNamesLeaveRoomForThePlus(t *testing.T) {
	r := headRig(t)
	for _, folded := range []bool{false, true} {
		if folded {
			r.foldAll()
		}
		for name, dir := range map[string]string{boatyard: boatDir, soloName: soloDir, "Home": longDir, "dev": twinDir} {
			r.tt.MoveTo(r.headAt(name))
			settle(r.tt)
			plus := r.plusOn(name)
			if box := boxOf(t, r.tt, name); plus.Center().X != plusMiddle || box.W <= 0 || box.X+box.W > plus.X {
				t.Errorf("folded %v: %q is at %v and its plus at %v", folded, name, box, plus)
			}
			before := slices.Clone(r.app.prefs.Peek().Folded)
			r.clicksAt(plus.Center())
			if got := r.app.workspace.Peek(); got != dir || r.app.panes.shown() == paneWorkspace {
				t.Errorf("folded %v: the plus of %q started a conversation in %q and shows %v", folded, name, got, r.app.panes.shown())
			}
			if after := r.app.prefs.Peek().Folded; !slices.Equal(after, before) {
				t.Errorf("the plus of %q changed the folded groups from %q to %q", name, before, after)
			}
		}
	}
}

// The marks of a folded group give their whole place to the plus while the
// pointer is on the header.
func TestTheMarksOfAFoldedGroupYieldToThePlus(t *testing.T) {
	r := headRig(t)
	list := r.app.convs.sessions.Peek()
	for i := range list {
		list[i].Running = list[i].Workspace == taxesDir
	}
	r.app.convs.sessions.hear(slices.Clone(list))
	r.foldAll()
	s := &markScene{t: t, a: r.app, tt: r.tt}
	at := r.headAt("Taxes")
	marks := func() ui.Rect {
		return s.inkIn(plusMiddle-2*plusSize, at.Y-plusSize/2, plusMiddle-plusSize/2, at.Y+plusSize/2)
	}
	r.tt.MoveTo(ui.Point{X: 1, Y: 1})
	settle(r.tt)
	if marks().W == 0 {
		t.Fatal("a folded group with two Runs shows no mark")
	}
	r.tt.MoveTo(at)
	settle(r.tt)
	if left := marks(); left.W != 0 {
		t.Errorf("under the pointer the marks still show at %v", left)
	}
}

// The fold button owns the leading column for the full height of the header.
// Tab follows the visible order from the arrow to the name and then the plus.
func TestWorkspaceHeaderTargets(t *testing.T) {
	r := headRig(t)
	if err := r.tt.Focus("Fold Taxes"); err != nil {
		t.Fatal(err)
	}
	for _, next := range []string{"Taxes", "New conversation here"} {
		r.tt.Key(0, ui.KeyTab)
		settle(r.tt)
		if !r.tt.Focused(next) {
			t.Errorf("Tab did not reach %q", next)
		}
	}
	fold := r.named("Fold Taxes")
	name := r.named("Workspace Taxes")
	if !apart(fold.Bounds, name.Bounds) || fold.Bounds.H != headHeight || fold.Bounds.X != sidePad {
		t.Errorf("workspace disclosure at %v, name at %v", fold.Bounds, name.Bounds)
	}
	r.clicksAt(ui.Point{X: markMiddle, Y: name.Bounds.Y + 1})
	if !slices.Contains(r.app.prefs.Peek().Folded, taxesDir) || r.showsSpace("taxes") {
		t.Error("the top edge of the fold column did not fold the workspace")
	}
}
