package window

import (
	"cmp"
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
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
	pagePane(ui.ScrollView(), v.place).Children(func() {
		ui.Column().Style(inspectionColumn, s.MaxWidth(tasksWidth), s.Gap(contextGap)).Children(func() {
			v.group("Running", true)
			v.group("Finished", false)
			ui.Show(func() bool { return len(v.a.taskCard.tasksHere.Get()) == 0 }, func() { v.a.label("No background tasks") })
		})
	})
}

// group builds the tasks that run, or those that ended, under a title. It is
// left out with none.
func (v *tasksView) group(title string, running bool) {
	tasks := func() []contract.TaskInfo {
		return slices.DeleteFunc(slices.Clone(v.a.taskCard.tasksHere.Get()), func(t contract.TaskInfo) bool { return t.Running != running })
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
				ui.Text(a.taskCard.taskTime(t)).Style(s.FontSize(sizeUI), s.TextColor(a.look.text2), s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true))
			})
			ui.Show(func() bool { return !open.Get() }, func() {
				ui.Text(v.message(t.ID)).Style(s.FontSize(sizeUI), s.TextColor(a.look.text2), s.SingleLine(true), s.Padding(0, 0, 0, iconSize+gapTight))
			})
		})
		v.standing(t)
	})
	a.taskCard.taskMenu(head, t, a.taskCard.logOf(t))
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
		ui.Text(capitalized(taskWords[state])).Style(s.FontSize(sizeUI), s.TextColor(ink), s.SingleLine(true))
	})
}

// stop builds Stop, whose text ends where that of the other states does.
func (v *tasksView) stop(id string) {
	v.a.textButton("stop-"+id, "Stop", taskStopIcon, nil).Label("Stop").
		Style(s.TextColor(v.a.look.bad), s.Margin(0, -padControl, 0, 0), s.NoShrink(true)).OnClick(func() { v.a.taskCard.stopTask(id) })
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
