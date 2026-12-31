package window

import (
	"runtime"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// MenuBar builds the application's native menus in the lifetime of View.
// The menu stays installed as the active pane, conversation and Run change.
func (a *App) MenuBar() []*mygo.MenuItem {
	help := &mygo.MenuItem{Label: "Help", Submenu: []*mygo.MenuItem{
		a.barItem("Keyboard Shortcuts", shortcutShortcuts, nil, func() { a.openSettings(pageKeymap) }),
		a.bgBarItem("Open Daemon Logs", noShortcut, func() bool {
			return a.status.Get().DataDir != "" && a.opener.open != nil
		}, func() { a.opener.open(dataPath(a.status.Peek().DataDir, contract.DataLogsDir)) }),
	}}
	if runtime.GOOS == "darwin" {
		help.Role = mygo.RoleHelp
	}
	return []*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Label: "File", Submenu: []*mygo.MenuItem{
			a.barItem("New Conversation", shortcutNewConversation, nil, a.NewConversation),
			a.barItem("Attach Files…", shortcutAttachFiles, a.talks, a.AttachFiles),
			a.barItem("Export Conversation as Markdown…", noShortcut, func() bool {
				return a.inConversation() && a.cfg.SaveFile != nil
			}, func() { a.export(a.convs.currentPeek()) }),
			mygo.Separator(),
			a.barItem("Settings…", shortcutSettings, nil, a.ToggleSettings),
			mygo.Separator(),
			{Role: mygo.RoleClose},
		}},
		a.editMenu(),
		a.viewMenu(),
		a.sessionMenu(),
		{Role: mygo.RoleWindowMenu},
		help,
	}
}

// barItem keeps native enablement and dispatch on the same predicate, and
// reveals a hidden macOS window before running interactive UI commands.
func (a *App) barItem(label string, action shortcutID, enabled func() bool, run func()) *mygo.MenuItem {
	return a.menuItem(label, action, enabled, func() {
		a.showWindow()
		run()
	})
}

// bgBarItem creates a menu item that runs without forcing a hidden window open.
func (a *App) bgBarItem(label string, action shortcutID, enabled func() bool, run func()) *mygo.MenuItem {
	return a.menuItem(label, action, enabled, run)
}

func (a *App) menuItem(label string, action shortcutID, enabled func() bool, run func()) *mygo.MenuItem {
	c := ui.Current()
	key := a.prefs.keys[action].name
	// The default Zoom In also accepts + in the native menu.
	if action == shortcutZoomIn && key == "CmdOrCtrl+=" {
		key = "CmdOrCtrl+Plus"
	}
	item := &mygo.MenuItem{Label: label, Accelerator: key}
	if enabled != nil {
		ui.Watch(enabled, func(on, _ bool) { item.SetEnabled(on) })
	}
	item.Click = func(*mygo.MenuItem, *mygo.Window) {
		selected := a.convs.selected.Peek()
		c.Post(func() {
			// [CONCURRENCY] A pane or Run can change before the window handles the native click.
			if enabled == nil || (a.convs.selected.Peek() == selected && ui.Untrack(enabled)) {
				run()
			}
		})
	}
	return item
}

// inConversation reports whether a conversation shows.
func (a *App) inConversation() bool {
	cv := a.convs.current()
	return a.talks() && cv != nil && cv.read.Get()
}

func (a *App) sessionMenu() *mygo.MenuItem {
	idle := ui.NewMemo(func() bool { return a.inConversation() && !a.convs.runs(a.convs.currentID()) })
	// A sub-agent has the name of its card, and is no conversation of the list.
	own := func() bool { return !a.inAgent() }
	return &mygo.MenuItem{Label: "Session", Submenu: []*mygo.MenuItem{
		a.barItem("Rename Title", noShortcut, func() bool { return own() && a.inConversation() }, func() { a.rename.start(renameTarget{id: a.convs.selected.Peek(), inHeader: true}) }),
		a.barItem("Fork Session", noShortcut, func() bool { return own() && idle.Get() }, func() { a.forkWhole(a.convs.selected.Peek()) }),
		mygo.Separator(),
		a.bgBarItem("Stop Run", shortcutStop, func() bool { return a.talks() && a.convs.running() }, a.abort),
		a.barItem("Compact Context Now", noShortcut, idle.Get, func() { a.compact(a.convs.currentPeek()) }),
	}}
}

// editMenu retains the native editing roles so the focused field handles
// standard copy, paste, selection and undo commands.
func (a *App) editMenu() *mygo.MenuItem {
	edit := &mygo.MenuItem{Role: mygo.RoleEditMenu, Submenu: []*mygo.MenuItem{
		{Role: mygo.RoleUndo}, {Role: mygo.RoleRedo}, mygo.Separator(),
		{Role: mygo.RoleCut}, {Role: mygo.RoleCopy}, {Role: mygo.RolePaste},
		{Role: mygo.RolePasteAndMatchStyle}, {Role: mygo.RoleDelete}, {Role: mygo.RoleSelectAll},
		mygo.Separator(),
		a.barItem("Copy Conversation as Markdown", noShortcut, a.inConversation, func() {
			ui.Current().WriteClipboard(conversationMarkdown(ui.Untrack(a.convs.currentPeek().shown).Items))
		}),
		a.barItem("Paste as Quoted Context", noShortcut, func() bool {
			a.draft.epoch.Get()
			return a.talks() && !a.convs.locked() && a.draft.field != nil && !a.draft.field.Composing()
		}, a.pasteQuote),
		a.barItem("Find", shortcutFind, func() bool { return a.inConversation() || a.pageFindable() }, a.findHere),
	}}
	if runtime.GOOS == "darwin" {
		edit.Submenu = append(edit.Submenu, mygo.Separator(), &mygo.MenuItem{
			Label: "Speech", Submenu: []*mygo.MenuItem{{Role: mygo.RoleStartSpeaking}, {Role: mygo.RoleStopSpeaking}},
		})
	}
	return edit
}

func (a *App) viewMenu() *mygo.MenuItem {
	tools := ui.NewMemo(func() bool {
		return a.inConversation() && slices.ContainsFunc(a.convs.current().shown().Items, func(it *timeline.Item) bool {
			return it.Kind == timeline.ItemTool
		})
	})
	return &mygo.MenuItem{Label: "View", Submenu: []*mygo.MenuItem{
		a.barItem("Toggle Sidebar", shortcutSidebar, nil, a.ToggleSidebar),
		a.barItem("Toggle Overview", shortcutOverview, nil, a.ToggleOverview),
		a.barItem("Context", shortcutContext, nil, a.ToggleContext),
		a.barItem("Search", shortcutSearch, nil, a.OpenSearch),
		mygo.Separator(),
		a.barItem("Jump to Bottom", shortcutJumpToEnd, a.inConversation, a.jumpToEnd),
		a.barItem("Expand All Tool Calls", noShortcut, tools.Get, a.expandToolCalls),
		a.barItem("Collapse All Tool Calls", noShortcut, tools.Get, a.collapseToolCalls),
		mygo.Separator(),
		a.barItem("Actual Size", shortcutActualSize, nil, a.ActualSize),
		a.barItem("Zoom In", shortcutZoomIn, nil, a.ZoomIn),
		a.barItem("Zoom Out", shortcutZoomOut, nil, a.ZoomOut),
	}}
}

// pasteQuote inserts a Markdown block at the caret as one undoable edit.
func (a *App) pasteQuote() {
	quote := quoteMarkdown(ui.Current().Clipboard().Text())
	if quote == "" {
		return
	}
	a.draft.insert(func(before, _ []rune) string {
		if len(before) > 0 && before[len(before)-1] != '\n' {
			quote = "\n" + quote
		}
		return quote + "\n\n"
	})
	a.draft.focus()
}

// expandToolCalls opens the work containing each call as well as its
// output. Verbose already opens the output unless the person folded it.
func (a *App) expandToolCalls() {
	cv := a.convs.currentPeek()
	verbose := ui.Untrack(a.detail) == detailVerbose
	cv.holdPlace()
	cv.eachTool(func(id, work string) {
		cv.open.Set(id, !verbose)
		cv.open.Add(work)
	})
}

// collapseToolCalls leaves the surrounding work and its other folds alone.
func (a *App) collapseToolCalls() {
	cv := a.convs.currentPeek()
	verbose := ui.Untrack(a.detail) == detailVerbose
	cv.holdPlace()
	cv.eachTool(func(id, _ string) { cv.open.Set(id, verbose) })
}

// eachTool visits the calls in the displayed branch, even outside the
// viewport. A tool call always belongs to a row of work.
func (cv *conversation) eachTool(visit func(id, work string)) {
	for _, row := range ui.Untrack(cv.rows) {
		for _, it := range row.work {
			if it.Kind == timeline.ItemTool {
				visit(it.ID, row.key())
			}
		}
	}
}
