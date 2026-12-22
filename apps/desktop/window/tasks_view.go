package window

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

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
