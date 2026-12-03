package window

import (
	"fmt"
	"strings"
	"time"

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
func (a *App) overview(c *ui.Context, cv *conversation) {
	ui.Scroll(c).Width(overviewWidth).Shrink(0).Background(a.look.chrome).Children(func() {
		ui.Column(c).Padding(headerHeight, overviewPad, overviewPad, overviewPad).Gap(sectionGap).Children(func() {
			if cv == nil {
				a.label(c, "Nothing yet")
				return
			}
			ledger := cv.state.Ledger()
			a.contextCard(c, cv)
			a.changedCard(c, cv, ledger.Changed)
			a.listCard(c, "Files", fmt.Sprintf("%d read", len(ledger.Read)), a.relative(cv, ledger.Read))
			a.listCard(c, "Skills", fmt.Sprintf("%d loaded", len(ledger.Skills)), ledger.Skills)
			a.tasksCard(c, ledger.Tasks)
		})
	})
}

// card builds one section of the pane: a title, a fact at its end, and its
// lines under them. It has no ground and no edge.
func (a *App) card(c *ui.Context, title, fact string, lines func()) {
	ui.Column(c).Children(func() {
		ui.Row(c).Height(cardRow + 4).Gap(gapLoose).Children(func() {
			ui.Text(c, title).FontSize(sizeUI).SingleLine().Grow(1).MinWidth(0)
			ui.Text(c, fact).FontSize(sizeCaption).TextColor(a.look.muted).SingleLine().FontFeatures("tnum")
		})
		lines()
	})
}

// contextCard builds the card of the model's Context: how full it is, the
// 5 parts the last request held, the cache rate, the cost so far when the
// model has rates, and the way to the Context view.
func (a *App) contextCard(c *ui.Context, cv *conversation) {
	ctx := cv.state.Context()
	turns := cv.state.Turns()
	fact := shareText(float64(a.contextShare(cv)))
	a.card(c, "Context", fact, func() {
		a.partsBar(c, ctx, partsHeight).Margin(2, 0, gapTight, 0)
		ui.Column(c).Gap(lineGap).Children(func() {
			a.label(c, a.contextLine(ctx)).FontFeatures("tnum")
			if line := cacheLine(timeline.Sum(turns)); line != "" {
				a.label(c, line).FontFeatures("tnum")
			}
			if cost, ok := a.spent(turns); ok {
				a.label(c, money(cost)+" so far").FontFeatures("tnum")
			}
		})
		ui.Row(c).Margin(gapTight, 0, 0, -padControl).Children(func() {
			if a.textButton(c, "overview-context", "Open Context", nil, nil).Clicked() {
				a.ToggleContext()
			}
		})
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
func (a *App) changedCard(c *ui.Context, cv *conversation, changed []timeline.FileChange) {
	if len(changed) == 0 {
		return
	}
	added, removed := 0, 0
	for _, f := range changed {
		added, removed = added+f.Added, removed+f.Removed
	}
	total := ""
	if len(changed) > 1 {
		total = fmt.Sprintf("+%d \u2212%d", added, removed)
	}
	a.card(c, "Changed files", total, func() {
		for i, f := range changed {
			if i == listMax {
				a.label(c, fmt.Sprintf("%d more", len(changed)-listMax))
				break
			}
			row := ui.Row(c.Key("changed-" + f.Path)).Height(cardRow).Gap(gapLoose).Children(func() {
				a.pathLine(c, a.relative(cv, []string{f.Path})[0])
				ui.Text(c, changeFact(f)).FontSize(sizeCaption).
					TextColor(a.look.muted).SingleLine().FontFeatures("tnum")
			})
			a.pathMenu(c, row, f.Path)
		}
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

// listCard builds a card that lists lines of text. It shows nothing when it
// has no line.
func (a *App) listCard(c *ui.Context, title, fact string, lines []string) {
	if len(lines) == 0 {
		return
	}
	a.card(c, title, fact, func() {
		for i, line := range lines {
			if i == listMax {
				a.label(c, fmt.Sprintf("%d more", len(lines)-listMax))
				break
			}
			ui.Row(c).Height(cardRow).Children(func() { a.pathLine(c, line) })
		}
	})
}

// pathLine builds one path or command in the code font, cut in its middle
// when it is too long.
func (a *App) pathLine(c *ui.Context, text string) {
	ui.Text(c, text).Font("monospace").FontSize(sizeCaption).TextColor(a.look.text2).
		SingleLine().TruncateMiddle().Grow(1).MinWidth(0)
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
func (a *App) pathMenu(c *ui.Context, row ui.Element, path string) {
	row.PopoverMenu(func(m *ui.Menu) {
		if m.Item("Copy path").Chosen() {
			c.WriteClipboard(path)
		}
		if a.cfg.Reveal != nil && m.Item("Reveal in Finder").Chosen() {
			a.cfg.Reveal(path)
		}
	})
}

// tasksCard builds the card of the background tasks the conversation
// started: each command, how long it has run or how it ended, and Stop on
// one that runs.
func (a *App) tasksCard(c *ui.Context, refs []timeline.TaskRef) {
	if len(refs) == 0 {
		return
	}
	a.card(c, "Background tasks", fmt.Sprintf("%d", len(refs)), func() {
		for i, ref := range refs {
			if i == listMax {
				a.label(c, fmt.Sprintf("%d more", len(refs)-listMax))
				break
			}
			info, known := a.task(ref.ID)
			ui.Row(c.Key("task-" + ref.ID)).Height(taskRow).Gap(gapLoose).Children(func() {
				a.pathLine(c, ref.Command)
				if known {
					a.taskState(c, info)
				}
			})
		}
	})
}

// taskState builds how a task stands: how long it has run and Stop, or how
// it ended.
func (a *App) taskState(c *ui.Context, info contract.TaskInfo) {
	if !info.Running {
		text, color := "Done", a.look.muted
		if info.ExitCode != 0 {
			text, color = fmt.Sprintf("Failed with code %d", info.ExitCode), a.look.bad
		}
		ui.Text(c, text).FontSize(sizeCaption).TextColor(color).SingleLine().MaxWidth(stateWidth)
		return
	}
	// A running task's time counts on, once a second.
	c.After(time.Second)
	ui.Text(c, seconds(a.cfg.Now().Sub(info.StartedAt))).FontSize(sizeCaption).TextColor(a.look.muted).
		SingleLine().FontFeatures("tnum")
	if a.textButton(c, "stop-"+info.ID, "Stop", nil, nil).Height(cardRow).Clicked() {
		a.stopTask(info.ID)
	}
}

// task finds a background task the Daemon listed.
func (a *App) task(id string) (contract.TaskInfo, bool) {
	for _, t := range a.tasks {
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
		a.cfg.Post(func() { a.tasks = tasks })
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
				a.problem = err.Error()
			}
			a.reloadTasks()
		})
	}()
}
