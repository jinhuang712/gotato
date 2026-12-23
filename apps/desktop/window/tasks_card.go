package window

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// tasksTitle names the card of the background tasks.
const tasksTitle = "Background"

// mediumTasksMost is the most running tasks the medium card lists.
const mediumTasksMost = 3

// taskStopIcon is the icon of Stop: an outlined square.
var taskStopIcon = icon(`<rect x="3.9" y="3.9" width="8.2" height="8.2" rx="1.8"/>`)

// taskCard is the background tasks of the open conversation: the card, its rows
// and what a row does.
type taskCard struct {
	kit

	tasks  *taskList
	now    clock
	cards  *cardsView
	opener *opener

	// tasksHere are the background tasks of the open conversation, in the order
	// a card lists them.
	tasksHere *ui.Memo[[]contract.TaskInfo]
}

// newTaskCard makes the card of the background tasks. It holds nothing to read
// until follow has made its memo, which belongs to the window that builds.
func newTaskCard(k kit, l *taskList, now clock, cards *cardsView, o *opener) taskCard {
	return taskCard{kit: k, tasks: l, now: now, cards: cards, opener: o}
}

// follow keeps the tasks of the open conversation, so that the cards read
// them again as they change. A task that stays in view after the person went
// back in the conversation is still one the Daemon lists.
func (v *taskCard) follow() {
	v.tasksHere = ui.NewMemoFunc(v.tasks.here, slices.Equal)
}

// taskTime is the time of a task as text: how long it has run, which counts on
// each second, or how long it took.
func (v *taskCard) taskTime(t contract.TaskInfo) func() string {
	if !t.Running {
		text := took(t.EndedAt.Sub(t.StartedAt))
		return func() string { return text }
	}
	now := v.now.everySecond()
	return func() string { return took(now.Get().Sub(t.StartedAt)) }
}

// taskInks are the colors of the icons of the states of a task.
func (v *taskCard) taskInks() [taskStates]s.Color {
	return [taskStates]s.Color{taskRuns: v.look.ok, taskDone: v.look.text2, taskStopped: v.look.text2, taskFailed: v.look.bad}
}

// stateIcon builds the icon of a task's state in its color.
func (v *taskCard) stateIcon(t contract.TaskInfo) {
	state := taskStateOf(t)
	v.mark(taskIcons[state], v.taskInks()[state], iconSize)
}

// taskTallies are the states that a task is in, as the card counts them.
func (v *taskCard) taskTallies(now taskSum) []tally { return now.tallies(v.taskInks()) }

// tasksCard is the card of the background tasks of the conversation: how many
// there are and in which state, from the medium size on the tasks that run, and
// in the large one every task. A click opens the tasks in a column.
func tasksCard() cardKind {
	return cardKind{
		name: cardTasks, title: tasksTitle, icon: iconToolBash, place: placeSidebar, size: cardLarge,
		speaks: func(a *App) bool { return len(a.taskCard.tasksHere.Get()) > 0 },
		body:   func(a *App, _ *conversation, card CardPref) { a.taskCard.tasksFace(card) },
		tall:   func(a *App, card CardPref, wide float32) float32 { return a.taskCard.tasksBody(card, wide) },
		line:   func(a *App) float32 { return a.taskCard.tasksLine() },
		page: cardPage{title: tasksPageTitle, view: func(a *App, cv *conversation, _ string) chartView {
			return newTasksView(a.kit, a.daemon, &a.taskCard, cv)
		}},
	}
}

// tasksFace builds what the card shows at its size.
func (v *taskCard) tasksFace(card CardPref) {
	switch card.Size {
	case cardLarge:
		v.tasksWhole()
	case cardMedium:
		ui.DynamicOn(func() mediumKey { return mediumOf(v.tasksHere.Get()) }, v.tasksMedium)
	default:
		ui.DynamicOn(func() taskSum { return sumOf(v.tasksHere.Get()) }, func(now taskSum) { v.tasksSmall(card, now) })
	}
}

// mediumTasks are the tasks the medium card lists: those that run, at most
// mediumTasksMost, or, with none running, the one that ended last.
func mediumTasks(tasks []contract.TaskInfo) []contract.TaskInfo {
	running := slices.IndexFunc(tasks, func(t contract.TaskInfo) bool { return !t.Running })
	switch {
	case running < 0:
		running = len(tasks)
	case running == 0:
		return tasks[:min(1, len(tasks))]
	}
	return tasks[:min(running, mediumTasksMost)]
}

// mediumKey is what the medium card shows, which is made anew as this changes.
type mediumKey struct {
	sum   taskSum
	lines [mediumTasksMost]contract.TaskInfo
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
func (v *taskCard) tasksSmall(card CardPref, now taskSum) {
	if card.Place == placeComposer {
		v.lineFace(tasksTitle, v.taskTallies(now))
		return
	}
	v.smallFace(tasksTitle, now.total(), v.taskTallies(now))
}

// tasksMedium builds the medium card: the title with the states at its end, and
// under it a line for each task that runs.
func (v *taskCard) tasksMedium(now mediumKey) {
	v.tallyTitle(tasksTitle, v.taskTallies(now.sum))
	ui.Column().Style(s.Margin(listOver, 0, 0, 0)).Children(func() {
		for _, t := range now.lines[:now.n] {
			ui.Row().Style(s.Height(cardRow), s.Gap(gapLoose), s.NoShrink(true)).Children(func() {
				v.stateIcon(t)
				ui.Text(t.Command).Style(s.FontSize(sizeUI), s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.TextColor(v.taskInk(t))).TruncateMiddle()
				v.figuresOf(v.taskTime(t), v.look.muted)
			})
		}
	})
}

// taskInk is the color of a task's command: muted for a task that ended with no
// failure, so that the eye goes to what runs and what failed.
func (v *taskCard) taskInk(t contract.TaskInfo) s.Color {
	if state := taskStateOf(t); state == taskDone || state == taskStopped {
		return v.look.muted
	}
	return v.look.text
}

// tasksBody is the height of what a medium or large card of the tasks of the
// given width shows under its title.
func (v *taskCard) tasksBody(c CardPref, wide float32) float32 {
	tasks := v.tasksHere.Get()
	rows := float32(len(mediumTasks(tasks))) * cardRow
	if c.Size == cardLarge {
		rows = listHeight(len(tasks), listColumns(inside(wide)), listShown)
	}
	return listOver + rows - listTrim
}

// tasksLine is the width of what the small card over the composer says.
func (v *taskCard) tasksLine() float32 {
	return tallyWidth(tasksTitle, v.taskTallies(sumOf(v.tasksHere.Get())))
}

// tasksWhole builds the large card: the number of tasks, and under it every
// task.
func (v *taskCard) tasksWhole() {
	ui.DynamicOn(func() int { return len(v.tasksHere.Get()) }, func(n int) {
		ui.Row().Style(s.Height(cardHead), s.NoShrink(true)).Children(func() { v.counted(tasksTitle, n) })
	})
	v.cards.rowsBox(cardTasks, v.tasksList)
}

// tasksList builds every task of the conversation, at most listShown of them in
// view.
func (v *taskCard) tasksList(columns func() int) {
	rowList(v.tasksHere.Get, fitted(columns, func() int { return len(v.tasksHere.Get()) }), listShown, v.taskCell)
}

// taskCell builds one task: the icon of its state, its command over its time,
// and while it runs Stop under the pointer. A click opens its log, and a right
// click offers the log, the command and what the card's own menu does.
func (v *taskCard) taskCell(t contract.TaskInfo) {
	log := t.Log
	cell := v.rowCell("task-"+t.ID, t.Command+", "+taskWords[taskStateOf(t)], ground).Group().Tooltip(t.Command)
	if v.opener.opensLog(log) {
		cell.OnClick(func() { v.opener.open(log) })
	}
	cell.Children(func() {
		ui.Box().Style(s.Padding(factTop, 0, 0, 0), s.NoShrink(true)).Children(func() { v.stateIcon(t) })
		v.rowText(t.Command, v.taskInk(t), v.taskTime(t), s.FontFeatures("tnum"))
		if t.Running {
			v.stopButton(t.ID)
		}
	})
	v.taskMenu(cell, t)
	v.cards.followRow(cell, "task-"+t.ID)
}

// stopButton builds Stop of a running task, which shows while the pointer or the
// keyboard is in the task's row. It ends where the text of the row does.
func (v *taskCard) stopButton(id string) {
	const inset = (barHeight - stepIcon) / 2
	ui.Box().Style(s.Margin((listRow-barHeight)/2, -inset, 0, 0), s.NoShrink(true), s.Opacity(0), s.GroupHover(s.Opacity(1)), s.GroupFocusWithin(s.Opacity(1))).Children(func() {
		v.queueButton("stop-"+id, taskStopIcon, "Stop").OnClick(func() { v.tasks.stop(id) })
	})
}

// taskMenu gives a task its menu: its log while the window can open it, its
// command, Stop while it runs, and then what the card's menu offers.
func (v *taskCard) taskMenu(cell ui.Element, t contract.TaskInfo) {
	c := ui.Current()
	v.cards.cardRowMenu(cell, cardTasks, func(m *letterMenu) {
		if v.opener.opensLog(t.Log) {
			m.Item("Open log", ui.KeyO).Icon(iconToolRead).OnClick(func() { v.opener.open(t.Log) })
		}
		m.Item("Copy command", ui.KeyC).Icon(iconToolBash).OnClick(func() { c.WriteClipboard(t.Command) })
		if t.Running {
			m.Item("Stop", ui.KeyT).Danger(taskStopIcon).OnClick(func() { v.tasks.stop(t.ID) })
		}
	})
}
