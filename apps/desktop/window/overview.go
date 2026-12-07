package window

import (
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/timeline"
	"github.com/jinhuang712/gotato/harness/contract"
)

// The sizes of the Overview pane, in points.
const (
	// overviewPad is the room around the pane's sections, and sectionGap the
	// room between two of them.
	overviewPad = 20
	sectionGap  = 22
	// cardRow is the height of one line of a section.
	cardRow = 22
	// partsHeight is the height of the bar that shows what a request holds.
	partsHeight = 6
	// taskRow is the height of a background task's line, which holds a
	// button.
	taskRow = controlHeight
	// lineGap is the room between two lines of facts in a card.
	lineGap = 3
	// stateWidth is the widest the state of a background task gets.
	stateWidth = 110
	// listMax is the most lines a section lists before it says how many
	// more there are.
	listMax = 6
)

// partShades are the shares of the text color the 5 parts of a request are
// drawn in, from the instruction to the tool results: one ink, no hue.
var partShades = [...]float32{0.85, 0.65, 0.48, 0.32, 0.18}

// overview builds the right pane: what code knows about the open
// conversation, with no token spent on it. A section shows once it has
// something to say, and whitespace alone parts one from the next.
func (a *App) overview(cv *conversation) {
	ui.ScrollView().Style(s.Width(overviewWidth), s.NoShrink(true), s.Background(a.look.chrome)).Children(func() {
		ui.Column().Style(s.Padding(headerHeight, overviewPad, overviewPad, overviewPad), s.Gap(sectionGap)).Children(func() {
			if cv == nil {
				a.label("Nothing yet")
				return
			}
			ledger := ui.NewMemoFunc(func() timeline.Ledger { return cv.state().Ledger() }, ledgerEqual)
			a.contextCard(cv)
			a.changedCard(cv, ledger)
			a.listCard("Files", func() []string { return a.relative(cv, ledger.Get().Read) }, "%d read")
			a.listCard("Skills", func() []string { return ledger.Get().Skills }, "%d loaded")
			a.tasksCard(ledger)
		})
	})
}

// ledgerEqual reports whether two ledgers hold the same files, tasks and
// skills.
func ledgerEqual(x, y timeline.Ledger) bool {
	return slices.Equal(x.Changed, y.Changed) && x.ChangedMore == y.ChangedMore && slices.Equal(x.Read, y.Read) && slices.Equal(x.Tasks, y.Tasks) && slices.Equal(x.Skills, y.Skills)
}

// card builds one section of the pane: a title, a fact at its end, and its
// lines under them. It has no ground and no edge.
func (a *App) card(title, fact string, lines func()) {
	a.cardOf(title, func() string { return fact }, lines)
}

// cardOf is card with a fact that follows what fact reads.
func (a *App) cardOf(title string, fact func() string, lines func()) {
	ui.Column().Children(func() {
		ui.Row().Style(s.Height(cardRow+4), s.Gap(gapLoose)).Children(func() {
			ui.Text(title).Style(s.FontSize(sizeUI), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
			ui.Text(fact).Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.SingleLine(true), s.FontFeatures("tnum"))
		})
		lines()
	})
}

// contextCard builds the card of the model's Context: how full it is, the
// 5 parts the last request held, the cache rate, the cost so far when the
// model has rates, and the way to the Context view.
func (a *App) contextCard(cv *conversation) {
	ctx, requests := contextOf(cv), requestsOf(cv)
	a.cardOf("Context", func() string { return shareText(float64(a.contextShare(cv))) }, func() {
		ui.DynamicOn(ctx.Get, func(c timeline.Context) {
			a.partsBar(c, partsHeight).Style(s.Margin(2, 0, gapTight, 0))
		})
		ui.Column().Style(s.Gap(lineGap)).Children(func() {
			a.labelOf(func() string { return a.contextLine(ctx.Get()) }).Style(s.FontFeatures("tnum"))
			a.factLabel(func() string { return cacheLine(timeline.Sum(requests.Get())) })
			a.factLabel(func() string {
				if cost, ok := a.spent(requests.Get()); ok {
					return money(cost) + " so far"
				}
				return ""
			})
		})
		ui.Row().Style(s.Margin(gapTight, 0, 0, -padControl)).Children(func() {
			a.textButton("overview-context", "Open Context", nil, nil).OnClick(func() {
				a.ToggleContext()
			})
		})
	})
}

// factLabel builds a label of figures that shows while text says
// something.
func (a *App) factLabel(text func() string) {
	line := ui.NewMemo(text)
	ui.Show(func() bool { return line.Get() != "" }, func() {
		a.labelOf(line.Get).Style(s.FontFeatures("tnum"))
	})
}

// contextLine says how many tokens the last request held, of how many the
// model takes, and how often the Context was compacted once it was.
func (a *App) contextLine(ctx timeline.Context) string {
	line := thousands(ctx.TotalTokens) + " tokens"
	if window := a.windowTokens(); window > 0 {
		line = thousands(ctx.TotalTokens) + " of " + thousands(window) + " tokens"
	}
	switch ctx.Compactions {
	case 0:
		return line
	case 1:
		return line + ", compacted once"
	default:
		return fmt.Sprintf("%s, compacted %d times", line, ctx.Compactions)
	}
}

// changedCard builds the card of the files the conversation changed, each
// with the lines it added and removed.
func (a *App) changedCard(cv *conversation, ledger ui.Reader[timeline.Ledger]) {
	changed := func() []timeline.FileChange { return ledger.Get().Changed }
	ui.Show(func() bool { return len(changed()) > 0 }, func() {
		a.cardOf("Changed files", func() string { return changedTotal(changed()) }, func() {
			ui.For(func() []timeline.FileChange { return firstLines(changed()) }, func(f timeline.FileChange) string { return f.Path }, func(f timeline.FileChange) {
				a.changedLine(cv, f)
			})
			a.moreLine(func() int { return len(changed()) + ledger.Get().ChangedMore })
		})
	})
}

// changedTotal is the lines all the changed files added and removed, said
// once more than one file changed and a line was counted: a command's change
// counts none.
func changedTotal(changed []timeline.FileChange) string {
	added, removed := 0, 0
	for _, f := range changed {
		added, removed = added+f.Added, removed+f.Removed
	}
	total := ""
	if len(changed) > 1 && added+removed > 0 {
		total = fmt.Sprintf("+%d \u2212%d", added, removed)
	}
	return total
}

// changedLine builds the row of one changed file, with the menu a right
// click opens.
func (a *App) changedLine(cv *conversation, f timeline.FileChange) {
	row := ui.Row().Key("changed-"+f.Path).Style(s.Height(cardRow), s.Gap(gapLoose)).Children(func() {
		a.pathLine(a.relative(cv, []string{f.Path})[0])
		ui.Text(changeFact(f)).Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.SingleLine(true), s.FontFeatures("tnum"))
	})
	a.pathMenu(row, f.Path)
}

// firstLines are the lines a section lists: at most listMax of them.
func firstLines[T any](lines []T) []T {
	return lines[:min(len(lines), listMax)]
}

// moreLine builds the line that says how many lines past listMax a section
// does not list, while count is past it.
func (a *App) moreLine(count func() int) {
	ui.Show(func() bool { return count() > listMax }, func() {
		a.labelOf(func() string { return fmt.Sprintf("%d more", count()-listMax) })
	})
}

// changeFact is what the card says of one changed file: that it is gone,
// or the lines its changes added and removed; a file only commands changed
// has no line counts, and says it is new or changed.
func changeFact(f timeline.FileChange) string {
	switch {
	case f.Deleted:
		return "deleted"
	case f.Added == 0 && f.Removed == 0 && f.Created:
		return "new"
	case f.Added == 0 && f.Removed == 0:
		return "changed"
	}
	return fmt.Sprintf("+%d \u2212%d", f.Added, f.Removed)
}

// listCard builds a card that lists the lines lines returns, each once, with
// a fact of their count written by the format count. It shows while it has
// a line.
func (a *App) listCard(title string, lines func() []string, count string) {
	ui.Show(func() bool { return len(lines()) > 0 }, func() {
		a.cardOf(title, func() string { return fmt.Sprintf(count, len(lines())) }, func() {
			ui.For(func() []string { return firstLines(lines()) }, func(line string) string { return line }, func(line string) {
				ui.Row().Style(s.Height(cardRow)).Children(func() { a.pathLine(line) })
			})
			a.moreLine(func() int { return len(lines()) })
		})
	})
}

// pathLine builds one path or command in the code font, cut in its middle
// when it is too long.
func (a *App) pathLine(text string) {
	ui.Text(text).Style(s.Font("monospace"), s.FontSize(sizeCaption), s.TextColor(a.look.text2), s.SingleLine(true), s.Grow(1), s.MinWidth(0)).TruncateMiddle()
}

// relative writes paths relative to the conversation's folder, and one
// outside it with the home directory as "~".
func (a *App) relative(cv *conversation, paths []string) []string {
	root := a.workspaceOf(cv)
	out := make([]string, len(paths))
	for i, p := range paths {
		if rest, ok := strings.CutPrefix(p, root+"/"); ok {
			out[i] = rest
			continue
		}
		out[i] = a.short(p)
	}
	return out
}

// pathMenu gives a row of a file the menu a right click opens: copy its
// path, and show it in Finder when the window can.
func (a *App) pathMenu(row ui.Element, path string) {
	c := ui.Current()
	row.PopoverMenu(func(m *ui.Menu) {
		menuLook(m)
		m.Item("Copy path").OnClick(func() { c.WriteClipboard(path) })
		if a.cfg.Reveal != nil {
			m.Item("Reveal in Finder").OnClick(func() { a.cfg.Reveal(path) })
		}
	})
}

// tasksCard builds the card of the background tasks the conversation
// started, once it started one: each command, how long it has run or how it
// ended, and Stop on one that runs.
func (a *App) tasksCard(ledger ui.Reader[timeline.Ledger]) {
	refs := func() []timeline.TaskRef { return ledger.Get().Tasks }
	ui.Show(func() bool { return len(refs()) > 0 }, func() {
		a.cardOf("Background tasks", func() string { return fmt.Sprintf("%d", len(refs())) }, func() {
			ui.For(func() []timeline.TaskRef { return firstLines(refs()) }, func(ref timeline.TaskRef) string { return ref.ID }, a.taskLine)
			a.moreLine(func() int { return len(refs()) })
		})
	})
}

// taskLine builds the row of one background task: its command, and how it
// stands once the Daemon listed it. The state is made anew as the Daemon's
// list changes what it says of the task.
func (a *App) taskLine(ref timeline.TaskRef) {
	ui.Row().Key("task-"+ref.ID).Style(s.Height(taskRow), s.Gap(gapLoose)).Children(func() {
		a.pathLine(ref.Command)
		ui.DynamicOn(func() contract.TaskInfo {
			info, _ := a.task(ref.ID)
			return info
		}, func(info contract.TaskInfo) {
			// A task the Daemon did not list has no ID.
			if info.ID != "" {
				a.taskState(info)
			}
		})
	})
}

// taskState builds how a task stands: how long it has run and Stop, or how
// it ended.
func (a *App) taskState(info contract.TaskInfo) {
	if !info.Running {
		text, color := "Done", a.look.muted
		if info.ExitCode != 0 {
			text, color = fmt.Sprintf("Failed with code %d", info.ExitCode), a.look.bad
		}
		ui.Text(text).Style(s.FontSize(sizeCaption), s.TextColor(color), s.SingleLine(true), s.MaxWidth(stateWidth))
		return
	}
	now := a.everySecond()
	ui.Text(func() string { return seconds(now.Get().Sub(info.StartedAt)) }).Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.SingleLine(true), s.FontFeatures("tnum"))
	a.textButton("stop-"+info.ID, "Stop", nil, nil).Style(s.Height(cardRow)).OnClick(func() {
		a.stopTask(info.ID)
	})
}

// everySecond is the window's clock, set once a second for as long as the
// component calling it lasts: a running task's time counts on by it.
func (a *App) everySecond() ui.Reader[time.Time] {
	c := ui.Current()
	now := ui.NewSignal(a.cfg.Now())
	var cancel func()
	var tick func()
	tick = func() {
		now.Set(a.cfg.Now())
		cancel = c.After(time.Second, tick)
	}
	cancel = c.After(time.Second, tick)
	ui.OnCleanup(func() { cancel() })
	return now
}

// task finds a background task the Daemon listed. A binding that calls it
// follows the list.
func (a *App) task(id string) (contract.TaskInfo, bool) {
	for _, t := range a.tasks.Get() {
		if t.ID == id {
			return t, true
		}
	}
	return contract.TaskInfo{}, false
}

// reloadTasks asks the Daemon for its background tasks.
func (a *App) reloadTasks() {
	if a.cfg.Backend == nil {
		return
	}
	go func() {
		tasks, err := a.cfg.Backend.Tasks(a.ctx)
		if err != nil {
			return
		}
		a.cfg.Post(func() { a.tasks.Set(tasks) })
	}()
}

// stopTask stops a background task and reads the tasks again.
func (a *App) stopTask(id string) {
	if a.cfg.Backend == nil {
		return
	}
	go func() {
		err := a.cfg.Backend.StopTask(a.ctx, id)
		a.cfg.Post(func() {
			if err != nil {
				a.problem.Set(err.Error())
			}
			a.reloadTasks()
		})
	}()
}
