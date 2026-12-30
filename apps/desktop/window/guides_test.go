package window

import (
	"image"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// offGuide is how far two edges on one guide may stand apart, in points: less
// than a pixel, as a zoomed window rounds each to its own.
const offGuide = 0.75

// inLine fails the test where the text of a window starts elsewhere than at x.
func inLine(t *testing.T, tt *ui.Tester, x float32, texts ...string) {
	t.Helper()
	for _, text := range texts {
		if got := boxOf(t, tt, text).X; got-x > offGuide || x-got > offGuide {
			t.Errorf("%q starts at %v, want %v", text, got, x)
		}
	}
}

// inkedIn reports whether anything is drawn in a part of the window, whose first
// pixel is its ground.
func inkedIn(tt *ui.Tester, part ui.Rect) bool {
	img := tt.Image()
	ground := img.RGBAAt(int(part.X), int(part.Y))
	at := image.Rect(int(part.X), int(part.Y), int(part.X+part.W), int(part.Y+part.H))
	for y := at.Min.Y; y < at.Max.Y; y++ {
		for x := at.Min.X; x < at.Max.X; x++ {
			if img.RGBAAt(x, y) != ground {
				return true
			}
		}
	}
	return false
}

// The icon that heads a column of the models ends or starts where the values
// under it do, in a wide window, in the narrowest and in a zoomed one.
func TestTheHeadsOfTheModelsStandOverTheirColumns(t *testing.T) {
	for _, window := range []struct {
		name  string
		width float32
		zoom  float32
	}{{"wide", snapWidth, 1}, {"narrow", minWidth, 1}, {"at 150%", snapWidth, 1.5}, {"at 200%", snapWidth, 2}} {
		t.Run(window.name, func(t *testing.T) {
			a := modelsApp(sampleHeld)
			p := a.prefs.Peek()
			p.Zoom = window.zoom
			a.prefs.Set(p)
			tt := ui.NewTester(a.View, window.width, modelsSnapHeight*window.zoom)
			settle(tt)
			end := func(text string) float32 { box := boxOf(t, tt, text); return box.X + box.W }
			head := end("Context window")
			for _, value := range []string{"1M", "200k", "128k"} {
				if got := end(value); got-head > offGuide || head-got > offGuide {
					t.Errorf("the window %q ends at %v and its head at %v", value, got, head)
				}
			}
			inLine(t, tt, boxOf(t, tt, "Compacted past").X, "250k", "Nearly full")
		})
	}
}

// startsAt fails the test where the button named label does not draw its icon in a
// column of so many points, then room of gap, and then its text from x on. A
// button is found by its whole row, so the three are read from its pixels.
func (r *rig) startsAt(label string, x, column, gap float32) {
	t, tt := r.t, r.tt
	t.Helper()
	row := boxOf(t, tt, label)
	part := func(from, wide float32) bool { return inkedIn(tt, ui.Rect{X: from, Y: row.Y, W: wide, H: row.H}) }
	if icon, room, text := part(x-gap-column, column), part(x-gap, gap), part(x, gap); !icon || room || !text {
		t.Errorf("%q draws its icon in its column: %v, in the room after it: %v, and its text from %v on: %v", label, icon, room, x, text)
	}
}

// An action of the MCP servers and of the rules has its icon and its text in the
// columns of a heading's, and one among the providers in those of a provider's.
func TestTheActionsOfSettingsStandOnTheGuidesOfTheirPage(t *testing.T) {
	rules := rulesRig(t, keptSample())
	settle(rules.tt)
	guide := boxOf(t, rules.tt, "Every project").X
	inLine(t, rules.tt, guide, "Suggest rules")
	rules.startsAt(rulesAsk, guide, iconSize, gapLoose)
	mcp := mcpRig(t, mcpSample())
	settle(mcp.tt)
	guide = boxOf(t, mcp.tt, "github").X + iconSize + gapLoose
	for _, action := range []string{"Context usage", mcpAsk} {
		mcp.startsAt(action, guide, iconSize, gapLoose)
	}
	models, _ := newModelsRig(t)
	settle(models.tt)
	guide = boxOf(t, models.tt, "OpenAI").X
	for _, action := range []string{"Find another provider", "Something else? Ask the agent"} {
		models.startsAt(action, guide, providerMarkSize, rowGap)
	}
}

// Every row of the sidebar starts its text where New conversation does: the
// titles of conversations and the lines under them, the names of folders and
// Workspaces, Pinned, and Settings.
func TestSidebarTextColumns(t *testing.T) {
	for _, size := range sideSizes {
		a := cardApp(t, Prefs{SideSize: size.value})
		a.pin("a5")
		tt := ui.NewTester(a.View, sideSnapWidth, snapHeight)
		settle(tt)
		guide := boxOf(t, tt, "New conversation").X
		inLine(t, tt, guide, "Search", "升级依赖", "整理发票", "修登录页的报错", "Settings")
		inLine(t, tt, guide, "Pinned", "发票")
		if size.value == sideMinimal {
			inLine(t, tt, guide, "my-site")
		}
	}
	spaces := ui.NewTester(spaceSnapApp(Prefs{}).View, sideSnapWidth, snapHeight)
	settle(spaces)
	inLine(t, spaces, nameStart, "Taxes", "Passport")
}

// A message that waits starts where the one being typed does, in a wide window
// and in the narrowest.
func TestAQueuedMessageStartsWhereTheNextOneDoes(t *testing.T) {
	k := newQueue(t, core.MessageSourceSteer, core.MessageSourceFollowUp)
	for _, width := range []float32{snapWidth, minWidth} {
		k.tt.Resize(width, snapHeight)
		k.rest()
		typed := k.app.draft.field.LayoutBounds()
		inLine(t, k.tt, typed.X+padControl, "text of q1", "text of q2")
	}
}

// The rows of a card start their text where its title does, in both places.
func TestTheRowsOfACardStartWhereItsTitleDoes(t *testing.T) {
	// Over the composer the rows stand in two columns, and the first and the third
	// are in the one under the title.
	files, k := filesRig(t, workFiles[:2]...)
	k.reads("README.md")
	tasks, progress := tasksRig(t, workTasks...), newCardRig(t)
	for _, card := range []struct {
		name, title, size string
		rig               *cardRig
		row               string
	}{
		{cardFiles, filesTitle, cardLarge, files, "invoices.xlsx"},
		{cardFiles, filesTitle, cardLarge, files, "README.md"},
		{cardTasks, tasksTitle, cardLarge, tasks.cardRig, "npm run dev"},
		{cardTasks, tasksTitle, cardMedium, tasks.cardRig, "npm run dev"},
		{cardProgress, progressTitle, cardLarge, progress, "Run the window tests"},
		{cardProgress, progressTitle, cardMedium, progress, "Run the window tests"},
	} {
		for _, place := range cardPlaces {
			if !slices.Contains(cardSizes[place], card.size) {
				continue
			}
			card.rig.putCard(card.name, place, card.size)
			t.Run(card.title+" "+card.size+" "+place, func(t *testing.T) {
				inLine(t, card.rig.tt, boxOf(t, card.rig.tt, card.title).X, card.row)
			})
		}
	}
}

// The expanded files keep one guide of their own, for a file that changed and for
// one that was only read.
func TestTheExpandedFilesKeepTheirGuide(t *testing.T) {
	r, k := filesRig(t, timeline.FileChange{Path: workFolder + "/summary.md", Created: true})
	k.reads("README.md")
	r.app.panes.showInspection(inspectionTarget{card: cardFiles})
	settle(r.tt)
	changed, _ := r.tt.Find("summary.md, " + changeSigns[kindNew].word())
	guide := changed.X + listPad + iconSize + gapTight
	inLine(t, r.tt, guide, "README.md")
	// The header names the open file too, so each is looked at while the other is open.
	k.click("README.md, read")
	inLine(t, r.tt, guide, "summary.md")
}
