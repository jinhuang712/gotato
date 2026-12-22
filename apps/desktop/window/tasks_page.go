package window

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// tasksPageTitle names the expanded card of the background tasks.
const tasksPageTitle = "Background tasks"

// The measures of the page of the background tasks, in points.
const (
	// tasksWidth is the width of the column of the tasks, and fullLogWidth that
	// of the full log.
	tasksWidth   = 690 + 2*contextPad
	fullLogWidth = 730 + 2*contextPad
	// taskGap is the room between two tasks, and taskGroupGap that under the title
	// of a group.
	taskGap      = 9
	taskGroupGap = 12
	// taskTall is the height of a folded task, taskOpen that of its first line
	// once it is open, taskFoot that of the line under its output, taskPad the
	// room at its sides and outputInset the room beside its output.
	taskTall    = 68
	taskOpen    = 44
	taskFoot    = 40
	taskPad     = 18
	outputInset = 14
	// sizeTask is the name of a task, and taskNameGap the room between the name
	// and the time.
	sizeTask    = 14
	taskNameGap = 11
)

// liveIcon marks an output that goes on.
var liveIcon = icon(`<path d="M2.5 6.5v3M5.3 4v8M8 6v4M10.7 3.2v9.6M13.5 6.5v3"/>`)

// taskPane is how the person left a task of the list.
type taskPane struct {
	open  *ui.Signal[bool]
	place outputPlace
}

// tasksView is the state of the page of the background tasks, which starts anew
// each time the page opens.
type tasksView struct {
	a *App
	// full is the task whose full log shows, "" for the list, and fullPlace
	// where that log is scrolled to.
	full      *ui.Signal[string]
	fullPlace outputPlace
	panes     map[string]*taskPane
	// place is where the list is scrolled to.
	place *ui.ScrollState
	logs  map[logKey]*ui.Signal[logShown]
	// names are the purposes the model stated for its tasks, by task.
	names  *ui.Memo[map[string]string]
	reader *taskReader
}

func (a *App) newTasksView(cv *conversation) *tasksView {
	return &tasksView{
		a: a, full: ui.NewSignal(""), panes: map[string]*taskPane{}, place: ui.NewScrollState(), logs: map[logKey]*ui.Signal[logShown]{},
		names: ui.NewMemoFunc(func() map[string]string { return taskNames(cv.state().Items()) }, maps.Equal[map[string]string]),
	}
}

// taskNames are the purposes the model stated on the calls that started a
// background task, by task.
func taskNames(items []*timeline.Item) map[string]string {
	names := map[string]string{}
	for _, item := range items {
		if item.Tool == nil {
			continue
		}
		if id := item.Tool.Metadata[contract.MetaTaskID]; id != "" {
			names[id] = strings.TrimSpace(item.Tool.Recap())
		}
	}
	return names
}

// nameOf is what a task is called: its purpose, or else its command. A binding
// that calls it follows the conversation.
func (v *tasksView) nameOf(t contract.TaskInfo) string { return cmp.Or(v.names.Get()[t.ID], t.Command) }

// pane is how the person left a task, folded until they opened it.
func (v *tasksView) pane(id string) *taskPane {
	if v.panes[id] == nil {
		v.panes[id] = &taskPane{open: ui.NewSignal(false), place: outputPlace{atEnd: true}}
	}
	return v.panes[id]
}

// log is an output as it was last read.
func (v *tasksView) log(key logKey) *ui.Signal[logShown] {
	if v.logs[key] == nil {
		v.logs[key] = ui.NewSignalFunc(logShown{}, nil)
	}
	return v.logs[key]
}

// task finds a task of the conversation.
func (v *tasksView) task(id string) (contract.TaskInfo, bool) {
	tasks := v.a.tasksHere.Get()
	at := slices.IndexFunc(tasks, func(t contract.TaskInfo) bool { return t.ID == id })
	if at < 0 {
		return contract.TaskInfo{}, false
	}
	return tasks[at], true
}

// openFull shows the full log of a task, from its end.
func (v *tasksView) openFull(id string) {
	v.fullPlace = outputPlace{atEnd: true}
	delete(v.logs, logKey{id, true})
	v.full.Set(id)
}

// dismiss goes from the full log back to the list.
func (v *tasksView) dismiss() bool {
	if v.full.Peek() == "" {
		return false
	}
	v.full.Set("")
	return true
}

// notesButton builds nothing: the page has no notes.
func (v *tasksView) notesButton() {}

// read follows the outputs that show, until the page closes.
func (v *tasksView) read() {
	if v.a.cfg.Backend == nil {
		return
	}
	ctx, stop := context.WithCancel(v.a.ctx)
	v.reader = newTaskReader(v.a.cfg.Backend.TaskOutput, func(key logKey, now logShown) {
		v.a.cfg.Post(func() {
			// A read that ends after the page closed says nothing any more.
			if ctx.Err() == nil {
				v.log(key).Set(now)
			}
		})
	})
	ui.OnCleanup(stop)
	ui.Effect(func() { v.reader.follow(v.wants()) })
	go v.reader.run(ctx)
}

// wants are the outputs that show: that of the full log alone, or each task's.
func (v *tasksView) wants() []logWant {
	if id := v.full.Get(); id != "" {
		return []logWant{{logKey{id, true}, logFull, openEvery}}
	}
	var out []logWant
	for _, t := range v.a.tasksHere.Get() {
		w := logWant{logKey{id: t.ID}, logPeek, foldedEvery}
		if v.pane(t.ID).open.Get() {
			w.keep, w.every = logKeep, openEvery
		}
		out = append(out, w)
	}
	return out
}

// page builds the list of the tasks, or the full log of one.
func (v *tasksView) page() {
	v.read()
	ui.DynamicOn(func() string {
		id := v.full.Get()
		if _, ok := v.task(id); !ok {
			return ""
		}
		return id
	}, func(id string) {
		if id != "" {
			v.fullLog(id)
			return
		}
		v.list()
	})
}

// list builds the tasks in two groups, those that run and those that ended.
func (v *tasksView) list() {
	ui.ScrollView().TrackScroll(v.place).Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(inspectionColumn, s.MaxWidth(tasksWidth), s.Gap(contextGap)).Children(func() {
			v.group("Running", true)
			v.group("Finished", false)
			ui.Show(func() bool { return len(v.a.tasksHere.Get()) == 0 }, func() { v.a.label("No background tasks") })
		})
	})
}

// group builds the tasks that run, or those that ended, under a title. It is
// left out with none.
func (v *tasksView) group(title string, running bool) {
	tasks := func() []contract.TaskInfo {
		return slices.DeleteFunc(slices.Clone(v.a.tasksHere.Get()), func(t contract.TaskInfo) bool { return t.Running != running })
	}
	ui.Show(func() bool { return len(tasks()) > 0 }, func() {
		ui.Column().Style(s.NoShrink(true), s.Gap(taskGap)).Children(func() {
			ui.Row().Style(s.Margin(0, 0, taskGroupGap-taskGap, 0)).Children(func() { contextHeading(title) })
			ui.For(tasks, func(t contract.TaskInfo) string { return t.ID }, v.block)
		})
	})
}

// block builds one task: its first line, and under it, while it is open, the
// end of its output.
func (v *tasksView) block(t contract.TaskInfo) {
	pane := v.pane(t.ID)
	v.a.block().Style(s.NoShrink(true)).Children(func() {
		v.blockHead(t, pane.open)
		ui.Show(pane.open.Get, func() { v.blockOutput(t, &pane.place) })
	})
}

// blockHead builds the button that folds a task: its name, its time, its latest
// message while it is folded, and its state or Stop.
func (v *tasksView) blockHead(t contract.TaskInfo, open *ui.Signal[bool]) {
	a := v.a
	head := ui.ButtonBase().Key("task-" + t.ID).Label(func() string { return v.nameOf(t) + ", " + taskWords[taskStateOf(t)] }).Expanded(open).Tooltip(t.Command)
	head.Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(0, taskPad), s.Gap(gapLoose), s.Radius(radiusBlock), s.Justify(s.Start), s.Cursor(s.CursorPointer),
		s.When(func() bool { return !open.Get() }, ground),
		s.Height(func() float32 {
			if open.Get() {
				return taskOpen
			}
			return taskTall
		}))
	head.OnClick(func() { open.Set(!open.Peek()) })
	head.Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(gapTight)).Children(func() {
			ui.Row().Style(s.Gap(taskNameGap)).Children(func() {
				ui.Row().Style(s.Gap(gapTight), s.MinWidth(0), s.Shrink(1)).Children(func() {
					a.messageChevron(open)
					ui.Text(func() string { return v.nameOf(t) }).Style(s.FontSize(sizeTask), s.FontWeight(weightBold), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
				})
				ui.Text(a.taskTime(t)).Style(s.FontSize(sizeUI), s.TextColor(a.look.text2), s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true))
			})
			ui.Show(func() bool { return !open.Get() }, func() {
				ui.Text(v.message(t.ID)).Style(s.FontSize(sizeUI), s.TextColor(a.look.text2), s.SingleLine(true), s.Padding(0, 0, 0, iconSize+gapTight))
			})
		})
		v.standing(t)
	})
	a.taskMenu(head, t, a.logOf(t))
}

// message is the latest line of a task of the list, or why there is none.
func (v *tasksView) message(id string) func() string {
	log := v.log(logKey{id: id})
	return func() string {
		now := log.Get()
		if now.latest == "" && now.problem == "" && now.read {
			return v.noneYet(id)
		}
		return cmp.Or(now.problem, now.latest)
	}
}

// noneYet says that a task has no output, yet while it runs.
func (v *tasksView) noneYet(id string) string {
	if t, ok := v.task(id); ok && !t.Running {
		return "No output"
	}
	return "No output yet"
}

// standing builds Stop of a task that runs, and how any other ended.
func (v *tasksView) standing(t contract.TaskInfo) {
	a := v.a
	if t.Running {
		v.stop(t.ID)
		return
	}
	state, ink := taskStateOf(t), a.look.text2
	if state == taskFailed {
		ink = a.look.bad
	}
	ui.Row().Style(s.Gap(gapTight), s.NoShrink(true)).Children(func() {
		a.mark(taskIcons[state], ink, iconSize)
		ui.Text(titled(taskWords[state])).Style(s.FontSize(sizeUI), s.TextColor(ink), s.SingleLine(true))
	})
}

// titled is a word with a capital.
func titled(word string) string { return strings.ToUpper(word[:1]) + word[1:] }

// stop builds Stop, whose text ends where that of the other states does.
func (v *tasksView) stop(id string) {
	v.a.textButton("stop-"+id, "Stop", taskStopIcon, nil).Label("Stop").
		Style(s.TextColor(v.a.look.bad), s.Margin(0, -padControl, 0, 0), s.NoShrink(true)).OnClick(func() { v.a.stopTask(id) })
}

// blockOutput builds the end of a task's output, and under it how the task
// stands and the way to the full log.
func (v *tasksView) blockOutput(t contract.TaskInfo, place *outputPlace) {
	a, key := v.a, logKey{id: t.ID}
	var list outputList
	ui.Column().Style(s.NoShrink(true), s.Background(a.look.canvas), s.Radius(radiusControl), s.Margin(0, outputInset), s.Padding(outputPad, 0)).Children(func() {
		list = v.output(key, place)
		list.Style(s.Height(outputShown*outputPitch), s.NoShrink(true))
		v.noOutput(key)
	})
	ui.Row().Style(s.Height(taskFoot), s.NoShrink(true), s.Padding(0, taskPad-padControl, 0, taskPad), s.Gap(gapTight)).Children(func() {
		v.ending(t, key)
		ui.Spacer()
		v.latest("latest-"+t.ID, list)
		a.textButton("full-"+t.ID, "Full log", nil, menuLaunch).Style(s.FontSize(sizeCaption)).OnClick(func() { v.openFull(t.ID) })
	})
}

// ending says that an output goes on, the exit code of a task that ended, or
// why the output could not be read.
func (v *tasksView) ending(t contract.TaskInfo, key logKey) {
	a, log := v.a, v.log(key)
	say := func(text string, ink s.Color) {
		ui.Text(text).Style(s.FontSize(sizeCaption), s.TextColor(ink), s.SingleLine(true))
	}
	ui.DynamicOn(func() string { return log.Get().problem }, func(problem string) {
		switch {
		case problem != "":
			say(problem, a.look.text2)
		case t.Running:
			a.mark(liveIcon, a.look.ok, iconSize-1)
			say("Live", a.look.ok)
		default:
			say(fmt.Sprint("Exit ", t.ExitCode), a.look.text2)
		}
	})
}
