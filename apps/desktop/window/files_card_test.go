package window

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// workFolder is the folder the sample of changed files is in.
const workFolder = "/Users/sam/work"

// workFiles are the files of a small task: new, changed and deleted, by a tool
// and by a command.
var workFiles = []timeline.FileChange{
	{Path: workFolder + "/invoices.xlsx", Created: true},
	{Path: workFolder + "/report/summary.md", Added: 24, Removed: 3},
	{Path: workFolder + "/report/vendors.csv"},
	{Path: workFolder + "/tools/match.py", Added: 86, Created: true},
	{Path: workFolder + "/old.xlsx", Deleted: true},
}

// changes has the Agent change files: those with lines with a tool, and the
// others with a command.
func (k *talk) changes(files ...timeline.FileChange) {
	k.t.Helper()
	for _, f := range files {
		tool := contract.ToolEdit
		meta := map[string]string{
			contract.MetaPath: f.Path, contract.MetaCreated: strconv.FormatBool(f.Created),
			contract.MetaAdded: strconv.Itoa(f.Added), contract.MetaRemoved: strconv.Itoa(f.Removed),
		}
		if f.Added+f.Removed == 0 {
			named, err := json.Marshal([]contract.ChangedFile{{Path: f.Path, Created: f.Created, Deleted: f.Deleted}})
			if err != nil {
				k.t.Fatal(err)
			}
			tool, meta = contract.ToolBash, map[string]string{contract.MetaExitCode: "0", contract.MetaChanged: string(named)}
		}
		k.changeCall(tool, map[string]string{"path": f.Path, "command": "work"}, meta)
	}
	k.rest()
}

// reads has the Agent read files of the folder, by their names.
func (k *talk) reads(names ...string) {
	k.t.Helper()
	for _, name := range names {
		path := workFolder + "/" + name
		k.changeCall(contract.ToolRead, contract.ReadArgs{Path: path}, map[string]string{contract.MetaPath: path})
	}
	k.rest()
}

func (k *talk) changeCall(tool string, args any, meta map[string]string) {
	k.t.Helper()
	k.calls++
	id := models.ToolCallID(fmt.Sprint("call-", k.calls))
	c := call(k.t, string(id), tool, args)
	k.feed(core.ReplyEnded{Header: k.head(), Message: models.Message{ID: models.MessageID("r-" + id), Role: models.RoleAssistant, ToolCalls: []models.ToolCall{c}}})
	k.feed(core.ToolStarted{Header: k.head(), CallID: id})
	result := models.ToolResult{CallID: id, Status: models.ToolResultStatusOK, Metadata: meta}
	k.feed(core.ToolResultCommitted{Header: k.head(), CallID: id, Status: result.Status, Message: models.Message{Role: models.RoleToolResult, ToolResult: &result}})
}

// filesRig is a conversation with the sidebar open, in which the Agent changed
// files. The other cards are small and over the composer.
func filesRig(t *testing.T, files ...timeline.FileChange) (*cardRig, *talk) {
	t.Helper()
	k := newTalk(t)
	k.app.prefs.path = filepath.Join(t.TempDir(), "window.json")
	k.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task", Workspace: workFolder}})
	k.tt.Resize(snapWidth+overviewWidth, snapHeight)
	for _, name := range []string{cardContext, cardProgress} {
		k.app.cards.setCard(CardPref{Name: name, Place: placeComposer, Size: cardSmall})
	}
	k.app.room.overviewShown.Set(true)
	k.asks("Sort the invoices")
	k.changes(files...)
	return &cardRig{t, k.app, k.tt}, k
}

// putFiles gives the card of the files a place and a size.
func (r *cardRig) putFiles(place, size string) {
	r.app.cards.setCard(CardPref{Name: cardFiles, Place: place, Size: size})
	settle(r.tt)
}

// The card comes with the first changed file. It counts the files of each
// kind, shows their lines from the medium size on in the sidebar, and names
// each file when large.
func TestFilesCardSizes(t *testing.T) {
	r, k := filesRig(t)
	if _, ok := r.tt.Find("Files card"); ok {
		t.Error("the card shows before a file changed")
	}
	k.changes(workFiles...)
	for _, place := range cardPlaces {
		for _, size := range cardSizes[place] {
			r.putFiles(place, size)
			for text, want := range map[string]bool{
				filesTitle:    true,
				"5":           size != cardSmall || place == placeSidebar,
				"+110":        size != cardSmall,
				"\u22123":     size != cardSmall,
				"+86":         size != cardSmall,
				"summary.md":  size == cardLarge,
				"work/report": size == cardLarge,
			} {
				if got := r.shows(text); got != want {
					t.Errorf("%s, %s: %q shows: %v, want %v: %q", place, size, text, got, want, r.tt.Texts())
				}
			}
		}
	}
}

// The small card over the composer is as wide as what it says.
func TestFilesCardLine(t *testing.T) {
	const files = 13
	var changed []timeline.FileChange
	for i := range files {
		changed = append(changed, timeline.FileChange{Path: fmt.Sprintf("%s/%d.md", workFolder, i)})
	}
	r, _ := filesRig(t, changed...)
	r.putFiles(placeComposer, cardSmall)
	card := r.cardBox("Files card")
	last, ok := r.tt.Find(strconv.Itoa(files))
	if spare := card.X + card.W - last.X - last.W; !ok || card.H != controlHeight || spare < smallPad || spare > smallPad+3 {
		t.Errorf("the card %v has %v after its count %v, want about %v", card, spare, last, smallPad)
	}
}

// The files stand in two columns over the composer and in one in the sidebar,
// and the card is as high as they are.
func TestFilesCardColumns(t *testing.T) {
	r, _ := filesRig(t, workFiles...)
	for place, c := range map[string]struct{ columns, rows float32 }{placeSidebar: {1, 5}, placeComposer: {2, 3}} {
		r.putFiles(place, cardLarge)
		first, _ := r.tt.Find("invoices.xlsx, new")
		second, _ := r.tt.Find("summary.md, changed")
		if beside := first.Y == second.Y; beside != (c.columns == 2) {
			t.Errorf("%s: the first two files stand at %v and %v", place, first, second)
		}
		if got, want := r.cardBox("Files card").H, 2+2*cardPadY+cardHead+listOver+c.rows*listRow-listTrim; got != want {
			t.Errorf("%s: the card is %v high, want %v", place, got, want)
		}
	}
}

// The total ends where the card's text does, also while no line was removed.
func TestFilesCardTotal(t *testing.T) {
	r, _ := filesRig(t, workFiles[3], workFiles[3])
	for _, size := range []string{cardMedium, cardLarge} {
		r.putFiles(placeSidebar, size)
		card := r.cardBox("Files card")
		total, ok := r.tt.Find("+172")
		if spare := card.X + card.W - total.X - total.W; !ok || spare < cardPadX || spare > cardPadX+2 {
			t.Errorf("%s: the card %v has %v after its total %v, want about %v", size, card, spare, total, cardPadX)
		}
	}
}

// A click on a file opens what the system can show and reveals any other, and
// does nothing for one that is gone. None of them opens the details.
func TestAClickOnAChangedFile(t *testing.T) {
	r, _ := filesRig(t, append(slices.Clone(workFiles), timeline.FileChange{Path: workFolder + "/chart.png", Created: true})...)
	var opened, revealed []string
	r.app.opener.open = func(p string) { opened = append(opened, p) }
	r.app.opener.reveal = func(p string) { revealed = append(revealed, p) }
	for _, label := range []string{"chart.png, new", "match.py, new", "old.xlsx, deleted"} {
		if err := r.tt.Click(label); err != nil {
			t.Fatalf("%v: %q", err, r.tt.Texts())
		}
		settle(r.tt)
	}
	if want := []string{workFolder + "/chart.png"}; !reflect.DeepEqual(opened, want) {
		t.Errorf("opened %q, want %q", opened, want)
	}
	if want := []string{workFolder + "/tools/match.py"}; !reflect.DeepEqual(revealed, want) {
		t.Errorf("revealed %q, want %q", revealed, want)
	}
	if r.shows("3 new, 2 changed, 1 deleted") {
		t.Error("the details opened")
	}
}

// The card is not filled around the file under the pointer, and is again as
// the pointer or the file leaves.
func TestThePointerOnAChangedFile(t *testing.T) {
	r, _ := filesRig(t, workFiles...)
	over := func(label string) {
		box, _ := r.tt.Find(label)
		r.tt.MoveTo(ui.Point{X: box.X + box.W/2, Y: box.Y + box.H/2})
		r.tt.Frame()
	}
	for _, c := range []struct {
		act  func()
		want string
	}{
		{func() { over("match.py, new") }, workFiles[3].Path},
		{func() { over("old.xlsx, deleted") }, workFiles[4].Path},
		{func() { r.tt.MoveTo(overTalk); r.tt.Frame() }, ""},
		{func() { over("match.py, new"); r.putFiles(placeSidebar, cardSmall) }, ""},
	} {
		c.act()
		if got := r.app.cards.onRow.Peek(); got != c.want {
			t.Errorf("the pointer is on %q, want %q", got, c.want)
		}
	}
}

// A click on the card opens the kinds of change in words, and every file.
func TestFilesCardDetails(t *testing.T) {
	r, _ := filesRig(t, workFiles...)
	r.putFiles(placeSidebar, cardSmall)
	if err := r.tt.Click("Files card"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	for _, want := range []string{"Collapse to card", "2 new, 2 changed, 1 deleted", "summary.md", "old.xlsx"} {
		if !r.shows(want) {
			t.Errorf("the details do not say %q: %q", want, r.tt.Texts())
		}
	}
}

// A card is dragged by a file in it, which does not open.
func TestDragTheCardByAFile(t *testing.T) {
	r, _ := filesRig(t, workFiles...)
	r.app.opener.reveal = func(p string) { t.Errorf("%s was revealed", p) }
	file, _ := r.tt.Find("match.py, new")
	from := ui.Point{X: file.X + file.W/2, Y: file.Y + file.H/2}
	r.tt.Press(from, 0)
	for _, at := range []ui.Point{{X: from.X - cardFar, Y: from.Y}, overTalk, {X: overTalk.X, Y: overTalk.Y + 1}} {
		r.tt.MoveTo(at)
		settle(r.tt)
	}
	r.tt.Release(overTalk)
	settle(r.tt)
	if got, want := r.app.prefs.Peek().card(cardFiles), (CardPref{cardFiles, placeComposer, cardLarge}); got != want {
		t.Errorf("the card is %+v, want %+v", got, want)
	}
}

// The menu of a file offers its path and what the card's own menu does, and
// Finder only while the file is there.
func TestTheMenuOfAChangedFile(t *testing.T) {
	r, _ := filesRig(t, workFiles...)
	r.app.opener.reveal = func(string) {}
	for label, there := range map[string]bool{"match.py, new": true, "old.xlsx, deleted": false} {
		if err := r.tt.RightClick(label); err != nil {
			t.Fatal(err)
		}
		settle(r.tt)
		if !r.shows("View diff") || !r.shows("Copy path") || !r.shows("Medium") || !r.shows("Move over the composer") || r.shows("Reveal in Finder") != there {
			t.Errorf("the menu of %s offers %q", label, r.tt.Texts())
		}
		r.tt.Key(0, ui.KeyEscape)
		settle(r.tt)
	}
}

// A folder is written from the name of the conversation's own on, and whole
// outside it.
func TestFolderOf(t *testing.T) {
	r, _ := filesRig(t)
	r.app.cfg.Home = "/Users/sam"
	for path, want := range map[string]string{
		workFolder + "/a.md":             "work",
		workFolder + "/report/q3/a.md":   "work/report/q3",
		"/Users/sam/workshop/a.md":       "~/workshop",
		"/tmp/a.md":                      "/tmp",
		"/Users/sam/Library/Caches/a.md": "~/Library/Caches",
	} {
		if got := r.app.files.folderOf(path); got != want {
			t.Errorf("the folder of %s reads %q, want %q", path, got, want)
		}
	}
}

// numbered are so many files of a folder, "1.go" on.
func numbered(folder string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("%s/%d.go", folder, i+1)
	}
	return out
}

// The card comes with the first file read, and a file that is changed too
// counts once, as changed.
func TestAFileReadAndChangedCountsOnce(t *testing.T) {
	r, k := filesRig(t)
	k.reads("chat.go", "README.md")
	r.putFiles(placeSidebar, cardSmall)
	if got, want := r.cardTexts("Files card"), []string{filesTitle, "2", "2"}; !slices.Equal(got, want) {
		t.Errorf("the card of two files read says %q, want %q", got, want)
	}
	k.changes(timeline.FileChange{Path: workFolder + "/chat.go", Added: 8, Removed: 2})
	if got, want := r.cardTexts("Files card"), []string{filesTitle, "2", "1", "1"}; !slices.Equal(got, want) {
		t.Errorf("the card of one file changed and one read says %q, want %q", got, want)
	}
	r.putFiles(placeSidebar, cardLarge)
	if changed, read := r.mustFind("chat.go, changed"), r.mustFind("README.md, documents"); changed.Y >= read.Y || r.shows("chat.go, code") {
		t.Errorf("the changed file stands at %v and the read one at %v: %q", changed, read, r.tt.Texts())
	}
}

// The medium card has a row for the files read, after those of the changes and
// with no lines.
func TestTheMediumCardListsReadsLast(t *testing.T) {
	r, k := filesRig(t, workFiles...)
	k.reads("a.md", "b.md", "c.md", "d.md", "e.md", "f.md", "g.md")
	r.putFiles(placeSidebar, cardMedium)
	if got, want := r.cardTexts("Files card"), []string{filesTitle, "12", "2", "2", "1", "7", "+110", "+86", "+24", "", "", "\u22123", "", "\u22123", "", ""}; !slices.Equal(got, want) {
		t.Errorf("the card says %q, want %q", got, want)
	}
}

// A small card with more kinds than it has room for shows the three largest,
// inside its edge.
func TestFourKindsOfTwoDigitsFitTheSmallCard(t *testing.T) {
	r, k := filesRig(t)
	var files []timeline.FileChange
	for i, n := range [kindOnlyRead]int{kindNew: 12, kindChanged: 11, kindDeleted: 13} {
		kind := changeKind(i)
		for _, name := range numbered(changeSigns[kind].word(), n) {
			files = append(files, timeline.FileChange{Path: workFolder + "/" + name, Created: kind == kindNew, Deleted: kind == kindDeleted})
		}
	}
	k.changes(files...)
	k.reads(numbered("read", 14)...)
	r.putFiles(placeSidebar, cardSmall)
	if got, want := r.cardTexts("Files card"), []string{filesTitle, "50", "12", "13", "14"}; !slices.Equal(got, want) {
		t.Errorf("the small card says %q, want %q", got, want)
	}
	card, last := r.cardBox("Files card"), r.mustFind("14")
	if right := card.X + card.W - 1 - cardPadX; last.X+last.W > right {
		t.Errorf("the last count ends at %v, past the card's inside at %v", last.X+last.W, right)
	}
}

// The large card shows a few of the files, and the others scroll.
func TestTheLargeCardShowsAFewFiles(t *testing.T) {
	r := usedRig(t, cardFiles)
	if !r.inView("chat.go, changed", "ideas.md, documents", listShown) || r.inView("chat.go, changed", "main.go, code", listShown) {
		t.Errorf("the large card does not show %d files", listShown)
	}
}

func TestSnapshotFilesCard(t *testing.T) {
	for _, place := range cardPlaces {
		for _, size := range cardSizes[place] {
			r, k := filesRig(t, workFiles...)
			k.reads("README.md", "invoice.csv", "chart.png", "tools/match_test.py", "report/draft.md")
			r.putFiles(place, size)
			snapCard(t, r.app, "files-"+place+"-"+size, "Files card")
		}
	}
}

// A list with fewer files than columns leaves no column empty: one file over the
// composer takes the whole width of the card, so that its lines end where the
// lines in the card's title do.
func TestALoneFileTakesTheWholeWidth(t *testing.T) {
	r, _ := filesRig(t, workFiles[1])
	r.putFiles(placeComposer, cardLarge)
	card, cell := r.cardBox("Files card"), r.mustFind("summary.md, changed")
	if inner := card.W - 2 - 2*cardPadX; cell.W < inner {
		t.Errorf("the row is %v wide in a card with %v inside, want all of it", cell.W, inner)
	}
}
