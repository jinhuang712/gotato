package window

import (
	"runtime"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// MenuBar builds the application's native menus in the lifetime of View.
// The menu stays installed as the active pane, conversation and Run change.
func (a *App) MenuBar() []*mygo.MenuItem {
	help := &mygo.MenuItem{Label: "Help", Submenu: []*mygo.MenuItem{
		a.barItem("Keyboard Shortcuts", "shortcuts", nil, a.showShortcuts),
		a.barItem("Open Daemon Logs", "", func() bool {
			return a.status.Get().DataDir != "" && a.cfg.OpenPath != nil
		}, func() { a.cfg.OpenPath(dataPath(a.status.Peek().DataDir, logsDir)) }),
	}}
	if runtime.GOOS == "darwin" {
		help.Role = mygo.RoleHelp
	}
	return []*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Label: "File", Submenu: []*mygo.MenuItem{
			a.barItem("New Conversation", "new_conversation", nil, a.NewConversation),
			a.barItem("Attach Files…", "attach_files", a.inBody, a.AttachFiles),
			a.barItem("Export Conversation as Markdown…", "", func() bool {
				return a.inConversation() && a.cfg.SaveFile != nil
			}, func() { a.export(a.convs.current()) }),
			mygo.Separator(),
			a.barItem("Settings…", "settings", nil, a.ToggleSettings),
		}},
		a.editMenu(),
		a.viewMenu(),
		a.sessionMenu(),
		{Role: mygo.RoleWindowMenu},
		help,
	}
}

// barItem keeps native enablement and dispatch on the same predicate.
func (a *App) barItem(label, action string, enabled func() bool, run func()) *mygo.MenuItem {
	c := ui.Current()
	key := a.prefs.keys[action].name
	// The default Zoom In also accepts + in the native menu.
	if action == "zoom_in" && key == "CmdOrCtrl+=" {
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
			if enabled == nil || (a.convs.selected.Peek() == selected && enabled()) {
				run()
			}
		})
	}
	return item
}

func (a *App) inBody() bool { return a.panes.shown() == paneBody }

func (a *App) inConversation() bool {
	cv := a.convs.current()
	return a.inBody() && cv != nil && cv.read.Get()
}

func (a *App) sessionMenu() *mygo.MenuItem {
	idle := ui.NewMemo(func() bool { return a.inConversation() && !a.sessionRunning(a.convs.currentID()) })
	return &mygo.MenuItem{Label: "Session", Submenu: []*mygo.MenuItem{
		a.barItem("Rename Title", "", a.inConversation, func() { a.rename.start(renameTarget{id: a.convs.currentID(), inHeader: true}) }),
		a.barItem("Fork Session", "", idle.Get, func() { a.forkWhole(a.convs.currentID()) }),
		mygo.Separator(),
		a.barItem("Stop Run", "stop", func() bool { return a.inBody() && a.convs.running() }, a.abort),
		a.barItem("Compact Context Now", "", idle.Get, func() { a.compact(a.convs.current()) }),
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
		a.barItem("Copy Conversation as Markdown", "", a.inConversation, func() {
			ui.Current().WriteClipboard(conversationMarkdown(a.convs.current().shown().Items))
		}),
		a.barItem("Paste as Quoted Context", "", func() bool {
			return a.inBody() && a.composer != nil && !a.composer.Composing()
		}, a.pasteQuote),
		a.barItem("Find in Conversation", "find", a.inConversation, a.find.show),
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
		a.barItem("Toggle Sidebar", "sidebar", nil, a.ToggleSidebar),
		a.barItem("Toggle Overview", "overview", nil, a.ToggleOverview),
		a.barItem("Context", "context", nil, a.ToggleContext),
		a.barItem("Search", "search", nil, a.OpenSearch),
		mygo.Separator(),
		a.barItem("Jump to Bottom", "jump_to_end", a.inConversation, func() { a.convs.current().scrollToEnd() }),
		a.barItem("Expand All Tool Calls", "", tools.Get, a.expandToolCalls),
		a.barItem("Collapse All Tool Calls", "", tools.Get, a.collapseToolCalls),
		mygo.Separator(),
		a.barItem("Actual Size", "actual_size", nil, a.ActualSize),
		a.barItem("Zoom In", "zoom_in", nil, a.ZoomIn),
		a.barItem("Zoom Out", "zoom_out", nil, a.ZoomOut),
	}}
}

func (a *App) showShortcuts() {
	a.panes.settingsPage.Set(pageKeymap)
	if !a.panes.settingsShown.Peek() {
		a.ToggleSettings()
	}
}

// pasteQuote inserts a Markdown block at the caret as one undoable edit.
func (a *App) pasteQuote() {
	quote := quoteMarkdown(ui.Current().Clipboard().Text())
	if quote == "" {
		return
	}
	start, end := a.composer.TextSelection()
	if start > 0 && []rune(a.draft.Peek())[start-1] != '\n' {
		quote = "\n" + quote
	}
	a.composer.ReplaceText(start, end, quote+"\n\n")
	a.focusComposer()
}

// expandToolCalls opens the work containing each call as well as its
// output. Verbose already opens the output unless the person folded it.
func (a *App) expandToolCalls() {
	cv := a.convs.current()
	verbose := a.detail() == detailVerbose
	cv.eachTool(func(id, work string) {
		cv.open.Set(id, !verbose)
		cv.open.Add(work)
	})
}

// collapseToolCalls leaves the surrounding work and its other folds alone.
func (a *App) collapseToolCalls() {
	cv := a.convs.current()
	verbose := a.detail() == detailVerbose
	cv.eachTool(func(id, _ string) { cv.open.Set(id, verbose) })
}

// eachTool visits the calls in the displayed branch, even outside the
// viewport. A tool call always belongs to a row of work.
func (cv *conversation) eachTool(visit func(id, work string)) {
	cv.holdPlace()
	for _, row := range cv.stands.index.rows {
		for _, it := range row.work {
			if it.Kind == timeline.ItemTool {
				visit(it.ID, row.key())
			}
		}
	}
}
