package window

import (
	"fmt"
	"image"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// ago is a moment the sample tasks are told at, so much before the clock.
func ago(d time.Duration) time.Time { return fixedNow.Add(-d) }

// workTasks are the tasks of the conversation "s1" in a sample: two run, one
// failed and one is done. The log of the failed one is a script, and one more
// task belongs to another conversation.
var workTasks = []contract.TaskInfo{
	{ID: "t1", Session: "s1", Command: "npm run dev", Log: "/tmp/t1.log", Running: true, StartedAt: ago(724 * time.Second)},
	{ID: "t2", Session: "s1", Command: "python3 export.py --all", Log: "/tmp/t2.log", Running: true, StartedAt: ago(221 * time.Second)},
	{ID: "t3", Session: "s1", Command: "npm test", Log: "/tmp/run.sh", StartedAt: ago(15 * time.Minute), EndedAt: ago(15*time.Minute - 130*time.Second), ExitCode: 1},
	{ID: "t4", Session: "s1", Command: "rsync -a photos backup", Log: "/tmp/t4.log", StartedAt: ago(40 * time.Minute), EndedAt: ago(40*time.Minute - 38*time.Second)},
	{ID: "x1", Session: "s2", Command: "make other", Log: "/tmp/x1.log", Running: true, StartedAt: ago(time.Hour)},
}

// runningTasks are n tasks that run, the first of them the one that started
// first.
func runningTasks(n int) []contract.TaskInfo {
	var out []contract.TaskInfo
	for i := range n {
		out = append(out, contract.TaskInfo{ID: fmt.Sprint("r", i), Session: "s1", Command: fmt.Sprint("run ", i), Running: true, StartedAt: ago(time.Duration(n-i) * time.Minute)})
	}
	return out
}

// tasksView is the conversation with the sidebar open, in which the window can
// open a path, and the paths it was asked to open.
type tasksView struct {
	*cardRig
	opened []string
}

// tasksRig is the conversation with the sidebar open, the Daemon listing the
// given tasks. The other cards are small and over the composer.
func tasksRig(t *testing.T, tasks ...contract.TaskInfo) *tasksView {
	t.Helper()
	r := &tasksView{cardRig: newCardRig(t)}
	r.app.cfg.OpenPath = func(path string) { r.opened = append(r.opened, path) }
	for _, name := range []string{cardContext, cardProgress, cardChanged} {
		r.app.setCard(CardPref{Name: name, Place: placeComposer, Size: cardSmall})
	}
	r.app.tasks.Set(tasks)
	settle(r.tt)
	return r
}

// putTasks gives the card of the tasks a place and a size.
func (r *cardRig) putTasks(place, size string) {
	r.app.setCard(CardPref{Name: cardTasks, Place: place, Size: size})
	settle(r.tt)
}

// tasksHeight is the height of the card of the tasks that shows rows of the
// given height under its title.
func tasksHeight(rows float32) float32 {
	return 2 + 2*cardPadY + cardHead + filesOver + rows - filesTrim
}

// The card comes with the first task of the conversation, and not with one of
// another conversation.
func TestTasksCardComesWithATask(t *testing.T) {
	r := tasksRig(t, workTasks[4])
	if _, ok := r.tt.Find("Background card"); ok {
		t.Error("the card shows with a task of another conversation")
	}
	r.app.tasks.Set(workTasks)
	settle(r.tt)
	if box, ok := r.tt.Find("Background card"); !ok || r.shows("make other") {
		t.Errorf("the card shows %v: %v, and another conversation's task: %v", box, ok, r.shows("make other"))
	}
	if got, want := r.app.prefs.Peek().card(cardTasks), (CardPref{cardTasks, placeSidebar, cardLarge}); got != want {
		t.Errorf("the card is %+v until the person moves it, want %+v", got, want)
	}
	if got := r.app.tasksHere.Peek(); len(got) != 4 {
		t.Errorf("the conversation has %d tasks, want 4", len(got))
	}
}

// The card counts the tasks small, lists those that run medium, and lists every
// task large, in both places.
func TestTasksCardSizes(t *testing.T) {
	r := tasksRig(t, workTasks...)
	for _, place := range cardPlaces {
		for _, size := range cardSizes[place] {
			r.putTasks(place, size)
			for text, want := range map[string]bool{
				tasksTitle:                true,
				"4":                       size == cardLarge || (size == cardSmall && place == placeSidebar),
				"npm run dev":             size != cardSmall,
				"python3 export.py --all": size != cardSmall,
				"12m 04s":                 size != cardSmall,
				"npm test":                size == cardLarge,
				"rsync -a photos backup":  size == cardLarge,
				"2m 10s":                  size == cardLarge,
				"38s":                     size == cardLarge,
			} {
				if got := r.shows(text); got != want {
					t.Errorf("%s, %s: %q shows: %v, want %v: %q", place, size, text, got, want, r.tt.Texts())
				}
			}
		}
	}
}

// The medium card lists the task that ended last when none runs.
func TestTasksCardMediumWithNoneRunning(t *testing.T) {
	r := tasksRig(t, workTasks[2], workTasks[3])
	r.putTasks(placeSidebar, cardMedium)
	if !r.shows("npm test") || r.shows("rsync -a photos backup") {
		t.Errorf("the medium card shows %q", r.tt.Texts())
	}
	if got, want := r.cardBox("Background card").H, tasksHeight(cardRow); got != want {
		t.Errorf("the card is %v high, want %v", got, want)
	}
}

// The card is as high as its rows: the medium one lists the tasks that run, at
// most three, and the large one every task, 6 in view in the sidebar, and in two
// columns over the composer.
func TestTasksCardHeight(t *testing.T) {
	for n, lines := range map[int]float32{1: 1, 3: 3, 5: 3} {
		r := tasksRig(t, runningTasks(n)...)
		r.putTasks(placeSidebar, cardMedium)
		if got, want := r.cardBox("Background card").H, tasksHeight(lines*cardRow); got != want {
			t.Errorf("medium, %d running: the card is %v high, want %v", n, got, want)
		}
	}
	for _, c := range []struct {
		place       string
		tasks, rows float32
	}{{placeSidebar, 4, 4}, {placeSidebar, 8, filesShown}, {placeComposer, 4, 2}, {placeComposer, 8, 3}} {
		r := tasksRig(t, runningTasks(int(c.tasks))...)
		r.putTasks(c.place, cardLarge)
		if got, want := r.cardBox("Background card").H, tasksHeight(c.rows*fileRow); got != want {
			t.Errorf("large, %s, %v tasks: the card is %v high, want %v", c.place, c.tasks, got, want)
		}
	}
}

// The small card over the composer is as wide as what it says.
func TestTasksCardLine(t *testing.T) {
	const tasks = 13
	var done []contract.TaskInfo
	for i := range tasks {
		done = append(done, contract.TaskInfo{ID: fmt.Sprint("d", i), Session: "s1", Command: fmt.Sprint("job ", i), StartedAt: ago(time.Minute), EndedAt: ago(time.Minute)})
	}
	r := tasksRig(t, done...)
	r.putTasks(placeComposer, cardSmall)
	card := r.cardBox("Background card")
	last, ok := r.tt.Find(strconv.Itoa(tasks))
	if spare := card.X + card.W - last.X - last.W; !ok || card.H != controlHeight || spare < smallPad || spare > smallPad+3 {
		t.Errorf("the card %v has %v after its count %v, want about %v", card, spare, last, smallPad)
	}
}

// A click on the card opens the states in words, and every task.
func TestTasksCardDetails(t *testing.T) {
	r := tasksRig(t, workTasks...)
	r.putTasks(placeSidebar, cardSmall)
	if err := r.tt.Click("Background card"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	for _, want := range []string{"2 running, 1 done, 1 failed", "npm run dev", "npm test", "rsync -a photos backup"} {
		if !r.shows(want) {
			t.Errorf("the details do not say %q: %q", want, r.tt.Texts())
		}
	}
}

// A click on a task opens its log, which is no click on the card. A path that is
// no log is not opened.
func TestAClickOnATask(t *testing.T) {
	r := tasksRig(t, workTasks...)
	for _, label := range []string{"npm run dev, running", "npm test, failed", "rsync -a photos backup, done"} {
		if err := r.tt.Click(label); err != nil {
			t.Fatalf("%v: %q", err, r.tt.Texts())
		}
		settle(r.tt)
	}
	if want := []string{"/tmp/t1.log", "/tmp/t4.log"}; !reflect.DeepEqual(r.opened, want) {
		t.Errorf("opened %q, want %q", r.opened, want)
	}
	if r.shows("2 running, 1 done, 1 failed") {
		t.Error("the details opened")
	}
}

// A window that cannot open a path opens none, and a task has no click then.
func TestATaskWithNoWayToOpenItsLog(t *testing.T) {
	r := tasksRig(t, workTasks...)
	r.app.cfg.OpenPath = nil
	r.app.tasks.Set(nil)
	settle(r.tt)
	r.app.tasks.Set(workTasks)
	settle(r.tt)
	if err := r.tt.Click("npm run dev, running"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	if r.shows("2 running, 1 done, 1 failed") {
		t.Error("the details opened")
	}
}

// Stop on a task that runs stops it at the Daemon, and neither opens its log
// nor the card's details.
func TestStopOnATask(t *testing.T) {
	r := newRig(t)
	// [CONCURRENCY] the App's first load of the tasks may still be reading them.
	r.daemon.mu.Lock()
	r.daemon.tasks = []contract.TaskInfo{{ID: "t1", Session: "s1", Command: "sleep 60", Log: "/tmp/t1.log", Running: true, StartedAt: time.Now().Add(-time.Minute)}}
	r.daemon.mu.Unlock()
	r.app.cfg.OpenPath = func(p string) { t.Errorf("%s was opened", p) }
	r.app.reloadTasks()
	r.until("the tasks load", func() bool { return len(r.app.tasks.Peek()) == 1 })
	r.openPriced()
	r.app.overviewShown.Set(true)
	r.app.setCard(CardPref{Name: cardTasks, Place: placeSidebar, Size: cardLarge})
	settle(r.tt)
	row, ok := r.tt.Find("sleep 60, running")
	if !ok {
		t.Fatalf("no row of the task: %q", r.tt.Texts())
	}
	r.tt.MoveTo(row.Center())
	r.tt.Frame()
	if err := r.tt.Click("Stop"); err != nil {
		t.Fatalf("%v: %q", err, r.tt.Texts())
	}
	r.until("the stop reaches the Daemon", func() bool {
		return r.daemon.count(func() int { return len(r.daemon.stopped) }) == 1
	})
	if r.daemon.stopped[0] != "t1" || r.shows("1 running") {
		t.Errorf("stopped %q, and the details show: %v", r.daemon.stopped, r.shows("1 running"))
	}
}

// A task that ended has no Stop.
func TestAnEndedTaskHasNoStop(t *testing.T) {
	r := tasksRig(t, workTasks[2])
	if r.shows("Stop") {
		t.Error("a task that ended has Stop")
	}
	r.app.tasks.Set(workTasks[:1])
	settle(r.tt)
	if !r.shows("Stop") {
		t.Error("a task that runs has no Stop")
	}
}

// The menu of a task offers its log, its command and Stop while it runs, and
// then what the card's own menu does.
func TestTheMenuOfATask(t *testing.T) {
	r := tasksRig(t, workTasks...)
	for _, c := range []struct {
		label     string
		log, stop bool
		copied    string
	}{
		{"npm run dev, running", true, true, "npm run dev"},
		{"npm test, failed", false, false, "npm test"},
		{"rsync -a photos backup, done", true, false, "rsync -a photos backup"},
	} {
		if err := r.tt.RightClick(c.label); err != nil {
			t.Fatal(err)
		}
		settle(r.tt)
		// The two tasks that run have a Stop each, which the menu of one adds to:
		// its label, which names the row with its letter, and its text.
		stops := 2
		if c.stop {
			stops += 2
		}
		if !r.shows("Copy command") || !r.shows("Medium") || !r.shows("Move over the composer") || r.shows("Open the log") != c.log || r.count("Stop") != stops {
			t.Errorf("the menu of %s offers %q", c.label, r.tt.Texts())
		}
		if err := r.tt.Click("Copy command"); err != nil {
			t.Fatal(err)
		}
		settle(r.tt)
		if got := r.tt.Clipboard(); got != c.copied {
			t.Errorf("the clipboard of %s holds %q, want %q", c.label, got, c.copied)
		}
	}
}

// The time of a task that runs counts on each second, and that of one that
// ended is how long it took.
func TestTheTimeOfATaskCountsOn(t *testing.T) {
	r := tasksRig(t, workTasks...)
	var offset time.Duration
	r.app.cfg.Now = func() time.Time { return fixedNow.Add(offset) }
	offset = 5 * time.Second
	r.tt.Advance(1100 * time.Millisecond)
	r.tt.Frame()
	for _, want := range []string{"12m 09s", "3m 46s", "2m 10s", "38s"} {
		if !r.shows(want) {
			t.Errorf("the time %q does not show: %q", want, r.tt.Texts())
		}
	}
}

// count counts how many times a text shows.
func (r *cardRig) count(text string) int {
	n := 0
	for _, shown := range r.tt.Texts() {
		if shown == text {
			n++
		}
	}
	return n
}

// A task that took less than a second took 0s.
func TestATaskThatTookNoTime(t *testing.T) {
	r := tasksRig(t, contract.TaskInfo{ID: "q", Session: "s1", Command: "true", StartedAt: ago(time.Minute), EndedAt: ago(time.Minute).Add(300 * time.Millisecond)})
	if !r.shows("0s") {
		t.Errorf("the time of a quick task does not show: %q", r.tt.Texts())
	}
}

// The pointer on a task keeps the card from being filled around it.
func TestThePointerOnATask(t *testing.T) {
	r := tasksRig(t, workTasks...)
	row, _ := r.tt.Find("npm test, failed")
	r.tt.MoveTo(row.Center())
	r.tt.Frame()
	if got := r.app.onRow.Peek(); got != "task-t3" {
		t.Errorf("the pointer is on %q, want task-t3", got)
	}
	r.tt.MoveTo(overTalk)
	r.tt.Frame()
	if got := r.app.onRow.Peek(); got != "" {
		t.Errorf("the pointer is on %q, want none", got)
	}
}

// A card is dragged by a task in it, which does not open.
func TestDragTheCardByATask(t *testing.T) {
	r := tasksRig(t, workTasks...)
	row, _ := r.tt.Find("npm test, failed")
	from := ui.Point{X: row.X + row.W/2, Y: row.Y + row.H/2}
	r.tt.Press(from, 0)
	for _, at := range []ui.Point{{X: from.X - cardFar, Y: from.Y}, overTalk, {X: overTalk.X, Y: overTalk.Y + 1}} {
		r.tt.MoveTo(at)
		settle(r.tt)
	}
	r.tt.Release(overTalk)
	settle(r.tt)
	if got, want := r.app.prefs.Peek().card(cardTasks), (CardPref{cardTasks, placeComposer, cardLarge}); got != want || len(r.opened) != 0 {
		t.Errorf("the card is %+v, want %+v, and %q were opened", got, want, r.opened)
	}
}

func TestSnapshotTasksCard(t *testing.T) {
	for _, place := range cardPlaces {
		for _, size := range cardSizes[place] {
			r := tasksRig(t, workTasks...)
			r.putTasks(place, size)
			at := image.Pt(snapWidth+overviewWidth, snapHeight)
			snap(t, "tasks-"+place+"-"+size, at.X, at.Y, r.app.View)
			snapEach(t, "tasks-"+place+"-"+size+"-open", at, r.app.View, func(tt *ui.Tester) {
				card := edgeOf(t, tt, "Background card")
				title := ui.Point{X: card.X + cardPadX, Y: card.Y + cardPadY}
				tt.Press(title, 0)
				tt.Release(title)
			})
		}
	}
	// The pointer on a task that runs shows its Stop.
	r := tasksRig(t, workTasks...)
	r.putTasks(placeSidebar, cardLarge)
	snapEach(t, "tasks-sidebar-large-hover", image.Pt(snapWidth+overviewWidth, snapHeight), r.app.View, func(tt *ui.Tester) {
		row, _ := tt.Find("npm run dev, running")
		tt.MoveTo(row.Center())
	})
}

// A task's name is cut with an ellipsis when the row is short of room, and never
// to nothing, at every size and in both places.
func TestATaskNameNeverShrinksToNothing(t *testing.T) {
	long := strings.Repeat("rsync --archive --verbose ", 6)
	r := tasksRig(t, contract.TaskInfo{ID: "l1", Session: "s1", Command: long, Running: true, StartedAt: ago(724 * time.Hour)})
	for _, place := range cardPlaces {
		for _, size := range []string{cardMedium, cardLarge} {
			if !slices.Contains(cardSizes[place], size) {
				continue
			}
			r.putTasks(place, size)
			box, ok := r.tt.Find(long)
			if !ok || box.W < textWidth("rsync", sizeUI) {
				t.Errorf("%s, %s: the name is %v wide (shown: %v), want room for its start", place, size, box.W, ok)
			}
		}
	}
}
