package window

import (
	"errors"
	"fmt"
	"image"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// pageTasks are the tasks of the prototype: two run and four ended.
var pageTasks = []contract.TaskInfo{
	{ID: "tests", Session: "s1", Command: "uv run pytest", PID: 14832, Running: true, StartedAt: ago(155 * time.Second)},
	{ID: "dev", Session: "s1", Command: "npm run dev", PID: 14901, Running: true, StartedAt: ago(88 * time.Second)},
	{ID: "lint", Session: "s1", Command: "uv run ruff check src", StartedAt: ago(4 * time.Minute), EndedAt: ago(4*time.Minute - 6*time.Second), ExitCode: 1},
	{ID: "build", Session: "s1", Command: "npm run build", StartedAt: ago(8 * time.Minute), EndedAt: ago(8*time.Minute - 74*time.Second)},
	{ID: "preview", Session: "s1", Command: "npm run preview", StartedAt: ago(12 * time.Minute), EndedAt: ago(12*time.Minute - 89*time.Second), ExitCode: 143},
	{ID: "draft", Session: "s1", Command: "uv run pytest tests/editor/test_draft.py", StartedAt: ago(15 * time.Minute), EndedAt: ago(15*time.Minute - 30*time.Second)},
}

// pagePurposes are what the model said its tasks are for.
var pagePurposes = map[string]string{
	"tests": "Run all tests", "dev": "Start dev server", "lint": "Lint source files", "build": "Build web app", "preview": "Preview build", "draft": "Test draft recovery",
}

// testRun is what pytest prints, with its colors.
var testRun = "platform darwin -- Python 3.12.8, pytest 8.3.5\nrootdir: /work/notebook\nconfigfile: pyproject.toml\ncollected 272 items\n\n" + testLines(
	"api/test_auth", "api/test_drafts", "api/test_search", "api/test_sessions", "core/test_clock", "core/test_config", "core/test_events", "core/test_history",
	"core/test_sync", "db/test_migrations", "db/test_queries", "db/test_store", "editor/test_cursor", "editor/test_ime", "editor/test_paste")

func testLines(names ...string) string {
	var b strings.Builder
	for i, name := range names {
		fmt.Fprintf(&b, "%-30s \x1b[32m%-20s\x1b[0m [%3d%%]\n", "tests/"+name+".py", strings.Repeat(".", 6+i*5%11), 4+4*i)
	}
	return b.String()
}

// pageOutputs are what the tasks wrote.
var pageOutputs = map[string]string{
	"tests": testRun, "dev": "ready in 312 ms\r\n\x1b]0;dev\x07Updated /src/Draft.tsx\n\n",
	"lint":  "src/store.py:3:8: F401\n  |\n3 | from pathlib import Path\n\nhelp: Remove unused import: `pathlib.Path`\n\n\x1b[31mFound 1 error.\x1b[0m\n[*] 1 fixable with the `--fix` option.\n",
	"build": "transforming...\r438 modules transformed\n", "preview": "Local preview on port 4173\n", "draft": "24 passed\n",
}

// pageView is a conversation with the page of its background tasks open.
type pageView struct {
	*talk

	tasks []contract.TaskInfo
}

// newPageView opens the page over the tasks, each with its purpose and output.
func newPageView(t *testing.T, tasks ...contract.TaskInfo) *pageView {
	t.Helper()
	p := &pageView{talk: newTalk(t), tasks: tasks}
	p.app.cfg.Now = func() time.Time { return fixedNow }
	p.tt.Resize(1300, 900)
	p.asks("Go on")
	p.alone()
	for _, task := range tasks {
		p.starts(task, pagePurposes[task.ID])
		p.daemon.logs.set(task.ID, pageOutputs[task.ID], !task.Running)
	}
	p.lists()
	p.app.panes.showInspection(inspectionTarget{card: cardTasks})
	settle(p.tt)
	return p
}

// lists has the Daemon list the tasks as they stand.
func (p *pageView) lists() {
	p.daemon.mu.Lock()
	p.daemon.tasks = p.tasks
	p.daemon.mu.Unlock()
	p.app.tasks.hear(append([]contract.TaskInfo(nil), p.tasks...))
	settle(p.tt)
}

// starts has the Agent start a task with a call of bash.
func (p *pageView) starts(task contract.TaskInfo, purpose string) {
	args := contract.BashArgs{ToolCallRecap: purpose, Command: task.Command, Background: true}
	p.changeCall(contract.ToolBash, args, map[string]string{contract.MetaTaskID: task.ID})
}

// ends has the Daemon say that a task ended with a code.
func (p *pageView) ends(id string, code int) {
	p.daemon.logs.mu.Lock()
	p.daemon.logs.logs[id].ended = true
	p.daemon.logs.mu.Unlock()
	for i := range p.tasks {
		if p.tasks[i].ID == id {
			p.tasks[i].Running, p.tasks[i].EndedAt, p.tasks[i].ExitCode = false, fixedNow, code
		}
	}
	p.lists()
}

// waits runs the window until a text shows.
func (p *pageView) waits(text string) {
	p.t.Helper()
	p.until(text, func() bool { return p.shows(text) })
}

// clicks clicks what a label names.
func (p *pageView) clicks(label string) {
	p.t.Helper()
	if err := p.tt.Click(label); err != nil {
		p.t.Fatalf("%v: %q", err, p.tt.Texts())
	}
	settle(p.tt)
}

// scrolls turns the wheel over a text, up for a negative dy.
func (p *pageView) scrolls(over string, dy float32) {
	p.t.Helper()
	box := p.mustBox(over)
	p.tt.Scroll(box.Center(), 0, dy)
	settle(p.tt)
}

// The page has the tasks that run over those that ended, each with its purpose,
// its time, its latest message and how it stands, and leaves out an empty group.
func TestTasksPageList(t *testing.T) {
	p := newPageView(t, pageTasks...)
	p.waits("24 passed")
	p.inOrder(tasksPageTitle, "Running", "Run all tests", "Start dev server", "Updated /src/Draft.tsx",
		"Finished", "Lint source files", "[*] 1 fixable with the `--fix` option.", "Build web app", "438 modules transformed",
		"Preview build", "Local preview on port 4173", "Test draft recovery", "24 passed")
	for text, want := range map[string]int{"2m 35s": 1, "1m 14s": 1, "Failed": 1, "Done": 2, "Stopped": 1, "uv run pytest": 0} {
		if n := p.standing(text); n != want {
			t.Errorf("%q stands %d times, want %d: %q", text, n, want, p.tt.Texts())
		}
	}
	if p.shows("6 tasks") || p.shows("2 running") {
		t.Errorf("the page counts the tasks: %q", p.tt.Texts())
	}

	ended := newPageView(t, pageTasks[2])
	ended.waits("Lint source files")
	if ended.standing("Running") != 0 || ended.standing("Finished") != 1 {
		t.Errorf("with none running the page shows %q", ended.tt.Texts())
	}
	running := newPageView(t, pageTasks[0])
	if running.standing("Running") != 1 || running.standing("Finished") != 0 {
		t.Errorf("with none ended the page shows %q", running.tt.Texts())
	}
}

// A task is called by the purpose the model stated, and by its command without
// one. The command is in its menu either way.
func TestATasksName(t *testing.T) {
	task := contract.TaskInfo{ID: "plain", Session: "s1", Command: "make all", Running: true, StartedAt: ago(time.Minute)}
	p := newPageView(t, task, pageTasks[0])
	for name, command := range map[string]string{"make all": "make all", "Run all tests": "uv run pytest"} {
		if err := p.tt.RightClick(name + ", running"); err != nil {
			t.Fatalf("%v: %q", err, p.tt.Texts())
		}
		settle(p.tt)
		p.clicks("Copy command")
		if got := p.tt.Clipboard(); got != command {
			t.Errorf("%s copies %q, want %q", name, got, command)
		}
	}
	p.waits("No output yet")
}

// A task that ends while the page shows goes to the top of Finished with the
// rest of its output, and stays open.
func TestATaskEndsOnThePage(t *testing.T) {
	p := newPageView(t, append([]contract.TaskInfo(nil), pageTasks...)...)
	p.clicks("Start dev server, running")
	p.waits("ready in 312 ms")
	if p.standing("Live") != 1 {
		t.Errorf("an open task that runs shows %q", p.tt.Texts())
	}
	p.daemon.logs.add("dev", "the port is taken\n")
	p.ends("dev", 7)
	p.waits("the port is taken")
	p.inOrder("Finished", "Start dev server", "ready in 312 ms", "Exit 7", "Lint source files")
	if p.standing("Live") != 0 || p.standing("Failed") != 2 {
		t.Errorf("after the end the page shows %q", p.tt.Texts())
	}
}

// Two tasks stand open at once, each showing the end of its output in place of
// its message, and one folds without the other.
func TestTasksUnfold(t *testing.T) {
	p := newPageView(t, pageTasks...)
	p.clicks("Run all tests, running")
	p.clicks("Lint source files, failed")
	p.waits("help: Remove unused import: `pathlib.Path`")
	p.waits("tests/db/test_store.py")
	if !p.shows("Exit 1") || p.shows("platform darwin") || p.shows("\x1b") {
		t.Errorf("two open tasks show %q", p.tt.Texts())
	}
	p.clicks("Run all tests, running")
	if p.shows("tests/db/test_store.py") || !p.shows("tests/editor/test_paste.py") || !p.shows("Found 1 error.") {
		t.Errorf("after one folds the page shows %q", p.tt.Texts())
	}
}

// An open output follows its end until the person scrolls back in it, and again
// after Latest, while another one goes on following.
func TestAnOutputFollowsUntilItIsScrolled(t *testing.T) {
	p := newPageView(t, pageTasks[:2]...)
	p.daemon.logs.set("dev", logLines(1, 100), false)
	p.clicks("Run all tests, running")
	p.clicks("Start dev server, running")
	p.waits("row 000100")
	p.daemon.logs.add("dev", logLines(101, 110))
	p.waits("row 000110")
	if p.shows("Latest") {
		t.Error("an output that is followed offers Latest")
	}
	p.scrolls("row 000108", -20*outputPitch)
	if !p.shows("row 000088") || p.standing("Latest") != 1 {
		t.Fatalf("scrolled back the page shows %q", p.tt.Texts())
	}
	p.daemon.logs.add("dev", logLines(111, 120))
	p.daemon.logs.add("tests", "tests/ui/test_last.py\n")
	reads := p.daemon.logs.reads("dev")
	p.waits("tests/ui/test_last.py")
	p.until("the page reads the scrolled output", func() bool { return p.daemon.logs.reads("dev") > reads+1 })
	if !p.shows("row 000088") || p.shows("row 000120") {
		t.Errorf("an output that was scrolled moved: %q", p.tt.Texts())
	}
	p.clicks("Latest")
	if !p.shows("row 000120") || p.shows("Latest") {
		t.Errorf("after Latest the page shows %q", p.tt.Texts())
	}
	p.daemon.logs.add("dev", logLines(121, 130))
	p.waits("row 000130")
}

// The full log takes the place of the list, follows its end, and going back
// finds the tasks open and scrolled as they were.
func TestTheFullLog(t *testing.T) {
	p := newPageView(t, pageTasks...)
	p.daemon.logs.set("dev", logLines(1, 100), false)
	p.clicks("Start dev server, running")
	p.waits("row 000100")
	p.scrolls("row 000098", -30*outputPitch)
	p.clicks("Lint source files, failed")
	p.waits("Found 1 error.")
	if !p.shows("row 000067") {
		t.Fatalf("scrolled back the page shows %q", p.tt.Texts())
	}
	p.clicks("Full log")
	p.waits("row 000100")
	for _, want := range []string{"npm run dev", "1m 28s", "Running", "Following", "Copy command", "Stop", "Output"} {
		if !p.shows(want) {
			t.Errorf("the full log does not show %q: %q", want, p.tt.Texts())
		}
	}
	if p.shows("Lint source files") || p.shows("Finished") || p.shows("Earlier output") {
		t.Errorf("the full log shows %q", p.tt.Texts())
	}
	p.scrolls("row 000095", -40*outputPitch)
	if p.shows("Following") || !p.shows("Latest") {
		t.Errorf("the full log scrolled back shows %q", p.tt.Texts())
	}
	p.clicks("Latest")
	p.waits("Following")
	p.clicks(tasksPageTitle)
	p.backToList("the button")

	p.clicks("Full log")
	p.tt.Key(0, ui.KeyEscape)
	settle(p.tt)
	p.backToList("Escape")
	p.tt.Key(0, ui.KeyEscape)
	settle(p.tt)
	if p.app.panes.shown() == paneInspection {
		t.Error("Escape leaves the list open")
	}
}

// backToList checks the list as TestTheFullLog left it.
func (p *pageView) backToList(by string) {
	p.t.Helper()
	if !p.shows("row 000067") || p.shows("row 000100") || !p.shows("Found 1 error.") || p.standing("Latest") != 1 || !p.shows("Finished") {
		p.t.Fatalf("back by %s the page shows %q", by, p.tt.Texts())
	}
}

// A full log that is opened again shows what it held at once: the reader sends
// only what changed, and may not have noticed that it was closed.
func TestAFullLogOpenedAgainKeepsItsLines(t *testing.T) {
	r := newRig(t)
	v := newTasksView(r.app.kit, r.app.daemon, &r.app.taskCard, r.running())
	key := logKey{"t", true}
	v.openFull("t")
	v.log(key).Set(logShown{read: true, latest: "ready"})
	v.dismiss()
	v.openFull("t")
	if got := v.log(key).Peek().latest; got != "ready" {
		t.Errorf("the log opens on %q", got)
	}
}

// The full log of a task that wrote nothing says that more may come only while
// the task runs.
func TestTheFullLogOfASilentTask(t *testing.T) {
	p := newPageView(t, slices.Clone(pageTasks)...)
	p.daemon.logs.set("dev", "", false)
	p.clicks("Start dev server, running")
	p.clicks("Full log")
	p.waits("No output yet")
	p.ends("dev", 0)
	p.waits("No output")
	if p.shows("No output yet") {
		t.Errorf("after the end the full log says %q", p.tt.Texts())
	}
}

// An output that lost its first lines while the full log showed is found at the
// line it was left at.
func TestAPlaceHoldsAsLinesAreDropped(t *testing.T) {
	place := outputPlace{y: 40 * outputPitch, first: 10}
	log := ui.NewSignalFunc(logShown{}, nil)
	for i := range 100 {
		log.Set(logShown{rows: append(log.Peek().rows, outputRow{no: 30 + i, text: fmt.Sprint("line ", 30+i)})})
	}
	tt := ui.NewTester(func() {
		list := ui.List(func() []outputRow { return log.Get().rows }, func(r outputRow) int { return r.no }, func(r outputRow, _ ui.ListRow) { ui.Text(r.text) }).RowHeight(outputPitch).FollowEnd()
		keepOutput(list, &place, log)
	}, 200, 5*outputPitch)
	settle(tt)
	if box, ok := tt.Find("line 50"); !ok || box.Y >= outputPitch || place.first != 30 {
		t.Errorf("line 50 is at %v (%v), and the place is %+v", box, ok, place)
	}
}

// A full log longer than what is kept says so.
func TestAFullLogThatIsCut(t *testing.T) {
	p := newPageView(t, pageTasks[2])
	p.daemon.logs.set("lint", logLines(1, 100_000), true)
	p.clicks("Lint source files, failed")
	p.clicks("Full log")
	p.waits("Earlier output is not shown")
	p.waits("row 100000")
	if !p.shows("Exit 1") || p.shows("Following") || p.shows("Stop") {
		t.Errorf("the full log of an ended task shows %q", p.tt.Texts())
	}
}

// A read that fails says so in the task, and the page tries again.
func TestAFailedReadOnThePage(t *testing.T) {
	p := newPageView(t, pageTasks[:2]...)
	p.waits("Updated /src/Draft.tsx")
	p.daemon.logs.fail("dev", errors.New("no connection"))
	p.waits("Could not read the output")
	if !p.shows("Run all tests") {
		t.Errorf("a failed read takes the page down: %q", p.tt.Texts())
	}
	p.daemon.logs.fail("dev", nil)
	p.waits("Updated /src/Draft.tsx")
}

// Stop stops the task at the Daemon and does not unfold it.
func TestStopOnThePage(t *testing.T) {
	p := newPageView(t, pageTasks[0])
	p.clicks("Stop")
	p.until("the stop reaches the Daemon", func() bool { return p.daemon.count(func() int { return len(p.daemon.stopped) }) == 1 })
	if p.shows("Full log") {
		t.Error("Stop unfolds the task")
	}
}

// What a read answers after the page closed is dropped, and no more is read.
func TestALateAnswerIsDropped(t *testing.T) {
	r := newRig(t)
	r.daemon.logs.set("tests", testRun, false)
	r.app.convs.byID["s1"] = newConversation("s1", func() {})
	r.app.convs.selected.Set("s1")
	r.app.tasks.hear(pageTasks[:1])
	settle(r.tt)
	open := ui.NewSignal(true)
	var v *tasksView
	tt := ui.NewTester(func() {
		v = newTasksView(r.app.kit, r.app.daemon, &r.app.taskCard, r.app.convs.byID["s1"])
		ui.Show(open.Get, v.page)
	}, 1300, 900)
	log := func() string { return v.log(logKey{id: "tests"}).Peek().latest }
	r.until("the first read", func() bool { return strings.Contains(log(), "test_paste") })
	held := make(chan struct{})
	asked := r.daemon.logs.hold(held)
	r.daemon.logs.add("tests", "too late\n")
	<-asked
	open.Set(false)
	settle(tt)
	close(held)
	reads := r.daemon.logs.reads("tests")
	time.Sleep(foldedEvery + openEvery)
	for len(r.posts) > 0 {
		(<-r.posts)()
	}
	if strings.Contains(log(), "too late") {
		t.Errorf("a closed page took %q", log())
	}
	if n := r.daemon.logs.reads("tests") - reads; n > 1 {
		t.Errorf("a closed page read %d times more", n)
	}
}

// The page in both appearances: folded, two tasks open, the full log, and in a
// narrow window.
func TestSnapshotTasksPage(t *testing.T) {
	wide, narrow := image.Pt(1300, 900), image.Pt(760, 650)
	for _, c := range []struct {
		name string
		size image.Point
		open []string
		wait string
	}{
		{"tasks-page", wide, nil, "438 modules transformed"},
		{"tasks-page-open", wide, []string{"Run all tests, running", "Lint source files, failed"}, "Found 1 error."},
		{"tasks-page-full", wide, []string{"Run all tests, running", "Full log"}, "platform darwin"},
		{"tasks-page-narrow", narrow, nil, "438 modules transformed"},
		{"tasks-page-narrow-open", narrow, []string{"Run all tests, running"}, "tests/db/test_store.py"},
		{"tasks-page-narrow-full", narrow, []string{"Run all tests, running", "Full log"}, "tests/db/test_store.py"},
	} {
		p := newPageView(t, pageTasks...)
		snapEach(t, c.name, c.size, p.app.View, func(tt *ui.Tester) {
			p.tt = tt
			settle(tt)
			for _, label := range c.open {
				p.clicks(label)
			}
			p.waits(c.wait)
			if p.shows("Test draft recovery") {
				p.waits("24 passed")
			}
		})
	}
}

// The full log fades at its top once lines are scrolled past it, as a page
// does, and is not cut by a hard line.
func TestAFullLogFadesWhereItGoesOn(t *testing.T) {
	p := newPageView(t, pageTasks[:2]...)
	p.daemon.logs.set("dev", strings.Repeat(strings.Repeat("█", 12)+"\n", 200)+"the last row\n", false)
	p.clicks("Start dev server, running")
	p.clicks("Full log")
	p.waits("the last row")
	var box ui.Rect
	for _, n := range p.tt.Access().Nodes {
		if r := n.Bounds; n.Label == "Output" && float32(r.H) > box.H {
			box = ui.Rect{X: float32(r.X), Y: float32(r.Y), W: float32(r.W), H: float32(r.H)}
		}
	}
	// ink is how far the text stands out from its ground over one row from y.
	img, x := p.tt.Image(), int(box.X+outputInset)+20
	ground := int(img.RGBAAt(x, int(box.Y)-4).R)
	ink := func(y float32) int {
		most := 0
		for dy := range int(outputPitch) {
			most = max(most, int(img.RGBAAt(x, int(y)+dy).R)-ground, ground-int(img.RGBAAt(x, int(y)+dy).R))
		}
		return most
	}
	if top, middle := ink(box.Y-outputPitch+4), ink(box.Y+box.H/2); middle < 100 || top == 0 || top > middle/2 {
		t.Errorf("the log at %v stands out by %d at its top and %d in its middle", box, top, middle)
	}
}
