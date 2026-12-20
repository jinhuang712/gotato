package window

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// tasksTitle names the card of the background tasks.
const tasksTitle = "Background"

// mediumLines is the most running tasks the medium card lists.
const mediumLines = 3

// taskStopIcon is the icon of Stop: an outlined square.
var taskStopIcon = icon(`<rect x="3.9" y="3.9" width="8.2" height="8.2" rx="1.8"/>`)

// taskInks are the colors of the icons of the states of a task.
func (a *App) taskInks() [taskStates]s.Color {
	return [taskStates]s.Color{a.look.ok, a.look.text2, a.look.text2, a.look.bad}
}

// taskTallies are the states that a task is in, as the card counts them.
func (a *App) taskTallies(now taskSum) []tally { return now.tallies(a.taskInks()) }

// tasksCard is the card of the background tasks of the conversation: how many
// there are and in which state, from the medium size on the tasks that run, and
// in the large one every task. A click opens the tasks in a column.
func (a *App) tasksCard(card CardPref) cardFace {
	return cardFace{
		label: "Background card",
		body: func() {
			switch card.Size {
			case cardLarge:
				a.tasksWhole()
			case cardMedium:
				ui.DynamicOn(func() mediumKey { return mediumOf(a.tasksHere.Get()) }, a.tasksMedium)
			default:
				ui.DynamicOn(func() taskSum { return sumOf(a.tasksHere.Get()) }, func(now taskSum) { a.tasksSmall(card, now) })
			}
		},
		details: func(*ui.Signal[bool]) { a.tasksDetails() },
	}
}

// mediumTasks are the tasks the medium card lists: those that run, at most
// mediumLines, or, with none running, the one that ended last.
func mediumTasks(tasks []contract.TaskInfo) []contract.TaskInfo {
	running := slices.IndexFunc(tasks, func(t contract.TaskInfo) bool { return !t.Running })
	switch {
	case running < 0:
		running = len(tasks)
	case running == 0:
		return tasks[:min(1, len(tasks))]
	}
	return tasks[:min(running, mediumLines)]
}

// mediumKey is what the medium card shows, which it is made anew as it changes.
type mediumKey struct {
	sum   taskSum
	lines [mediumLines]contract.TaskInfo
	n     int
}

// mediumOf reads what the medium card shows of the tasks.
func mediumOf(tasks []contract.TaskInfo) mediumKey {
	key := mediumKey{sum: sumOf(tasks)}
	key.n = copy(key.lines[:], mediumTasks(tasks))
	return key
}

// tasksSmall builds the small card of the background tasks. Over the composer
// it is one line.
func (a *App) tasksSmall(card CardPref, now taskSum) {
	if card.Place == placeComposer {
		a.lineFace(tasksTitle, a.taskTallies(now))
		return
	}
	a.smallFace(tasksTitle, now.total(), a.taskTallies(now))
}

// tasksMedium builds the medium card: the title with the states at its end, and
// under it a line for each task that runs.
func (a *App) tasksMedium(now mediumKey) {
	a.tallyTitle(tasksTitle, a.taskTallies(now.sum))
	ui.Column().Style(s.Margin(filesOver, 0, 0, 0)).Children(func() {
		for _, t := range now.lines[:now.n] {
			ui.Row().Style(s.Height(cardRow), s.Gap(gapLoose), s.NoShrink(true)).Children(func() {
				a.mark(taskIcons[taskStateOf(t)], a.taskInks()[taskStateOf(t)], iconSize)
				ui.Text(t.Command).Style(s.FontSize(sizeUI), s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.TextColor(a.taskInk(t))).TruncateMiddle()
				a.figuresOf(a.taskTime(t), a.look.muted)
			})
		}
	})
}

// taskInk is the color of a task's command: muted for a task that ended with no
// failure, so that the eye goes to what runs and what failed.
func (a *App) taskInk(t contract.TaskInfo) s.Color {
	if state := taskStateOf(t); state == taskDone || state == taskStopped {
		return a.look.muted
	}
	return a.look.text
}

// tasksBody is the height of what a medium or large card of the tasks of the
// given width shows under its title.
func (a *App) tasksBody(c CardPref, wide float32) float32 {
	tasks := a.tasksHere.Get()
	rows := float32(len(mediumTasks(tasks))) * cardRow
	if c.Size == cardLarge {
		rows = filesHeight(len(tasks), fileColumns(wide-2-2*cardPadX), filesShown)
	}
	return filesOver + rows - filesTrim
}

// tasksLine is the width of what the small card over the composer says.
func (a *App) tasksLine() float32 {
	return tallyWidth(tasksTitle, a.taskTallies(sumOf(a.tasksHere.Get())), func(text string) float32 { return textWidth(text, sizeCaption) })
}

// tasksWhole builds the large card: the number of tasks, and under it every
// task.
func (a *App) tasksWhole() {
	ui.DynamicOn(func() int { return len(a.tasksHere.Get()) }, func(n int) {
		ui.Row().Style(s.Height(cardHead), s.NoShrink(true)).Children(func() { a.counted(tasksTitle, n) })
	})
	a.rowsBox(cardTasks, func(columns func() int) { a.tasksList(columns, filesShown) })
}

// tasksList builds every task of the conversation, at most shown of them in
// view.
func (a *App) tasksList(columns func() int, shown int) {
	rowList(a, func() ([]contract.TaskInfo, int) { return a.tasksHere.Get(), 0 }, fitted(columns, func() int { return len(a.tasksHere.Get()) }), shown, a.taskCell)
}

// tasksDetails builds what a click on the card opens: the states in words,
// which the icons stand for, and every task.
func (a *App) tasksDetails() {
	ui.Column().Style(s.Padding(menuPad/2, menuPad, menuPad/2, menuPad)).Children(func() {
		a.labelOf(func() string { return sumOf(a.tasksHere.Get()).words() })
		ui.Box().Style(s.Height(gapTight))
		a.tasksList(func() int { return 1 }, filesTall)
	})
}

// logOf is the path of the log of a task that the window can open, and "" for
// none.
func (a *App) logOf(t contract.TaskInfo) string {
	// [SECURITY] opening a script or an app would run it, so only a log is opened.
	if a.cfg.OpenPath == nil || !strings.HasSuffix(t.Log, ".log") {
		return ""
	}
	return t.Log
}

// taskCell builds one task: the icon of its state, its command over its time,
// and while it runs Stop under the pointer. A click opens its log, and a right
// click offers the log, the command and what the card's own menu does.
func (a *App) taskCell(t contract.TaskInfo) {
	state, log := taskStateOf(t), a.logOf(t)
	cell := a.rowCell("task-"+t.ID, t.Command+", "+taskWords[state], ground).Group()
	if log != "" {
		cell.OnClick(func() { a.cfg.OpenPath(log) })
	}
	cell.Children(func() {
		ui.Box().Style(s.Padding(factTop, 0, 0, 0), s.NoShrink(true)).Children(func() { a.mark(taskIcons[state], a.taskInks()[state], iconSize) })
		a.rowText(t.Command, a.taskInk(t), a.taskTime(t), s.FontFeatures("tnum"))
		if t.Running {
			a.stopButton(t.ID)
		}
	})
	a.taskMenu(cell, t, log)
	a.followRow(cell, "task-"+t.ID)
}

// stopButton builds Stop of a running task, which shows while the pointer or the
// keyboard is in the task's row. It ends where the text of the row does.
func (a *App) stopButton(id string) {
	const inset = (barHeight - stepIcon) / 2
	ui.Box().Style(s.Margin((fileRow-barHeight)/2, -inset, 0, 0), s.NoShrink(true), s.Opacity(0), s.GroupHover(s.Opacity(1)), s.GroupFocusWithin(s.Opacity(1))).Children(func() {
		a.queueButton("stop-"+id, taskStopIcon, "Stop").OnClick(func() { a.stopTask(id) })
	})
}

// taskMenu gives a task its menu: its log while the window can open it, its
// command, Stop while it runs, and then what the card's menu offers.
func (a *App) taskMenu(cell ui.Element, t contract.TaskInfo, log string) {
	c := ui.Current()
	a.cardRowMenu(cell, cardTasks, func(m *letterMenu) {
		if log != "" {
			m.Item("Open log", ui.KeyO).Icon(iconToolRead).OnClick(func() { a.cfg.OpenPath(log) })
		}
		m.Item("Copy command", ui.KeyC).Icon(iconToolBash).OnClick(func() { c.WriteClipboard(t.Command) })
		if t.Running {
			m.Item("Stop", ui.KeyT).Danger(iconStop).OnClick(func() { a.stopTask(t.ID) })
		}
	})
}
