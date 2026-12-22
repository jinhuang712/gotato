// Package window is what the person sees and types into: the list of
// conversations, the conversation of one Session, and the composer under it,
// drawn as native UI. It is a Client of the Daemon: it reads a Session's
// Events, sends what the person types, and holds no logic of the Agent.
package window

import (
	"cmp"
	"context"
	"image"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// Config is what an App is built from.
type Config struct {
	// Backend is the Daemon. A nil one draws the window with nothing behind
	// it.
	Backend Backend
	// Post runs a function on the UI thread and redraws, as a window's Update
	// does. The App calls it from the goroutines that read the Daemon.
	Post func(fn func())
	// SetRunning tells the Dock whether any Session is running. Nil disables it.
	SetRunning func(bool)
	// SetMinSize sets the smallest size of the window, in points, as MinSize
	// changes with the zoom. Nil leaves it.
	SetMinSize func(width, height int)
	// Home is the person's home directory, which a path is shown relative to.
	Home string
	// Workspace is the folder a new conversation works in until the person
	// picks another. Empty is Home.
	Workspace string
	// Now is the clock ages are counted from. Nil is time.Now.
	Now func() time.Time
	// PickFolder asks the person for a folder, starting at from, and may
	// block. Nil leaves the folder of a new conversation as it is.
	PickFolder func(from string) (dir string, ok bool)
	// Problem is what went wrong before the window opened, such as a Daemon
	// that did not start. The window shows it over the composer.
	Problem string
	// PrefsPath is the file the person's Prefs are kept in. Empty keeps them
	// in memory only.
	PrefsPath string
	// OpenPath opens a file or a folder in the app the system picks for it,
	// and Reveal shows it in Finder. Nil hides the actions that call them.
	OpenPath func(path string)
	Reveal   func(path string)
	// PickFiles asks the person for files to hand over, starting at from, and
	// may block. Nil hides the button that calls it.
	PickFiles func(from string) []string
	// Preview draws the file at path as the system shows it, such as the first
	// page of a document, at most pixels long. It may block, until ctx ends.
	// Nil draws images alone.
	Preview func(ctx context.Context, path string, pixels int) (image.Image, error)
	// SaveFile asks the person where to save a file named name, and writes
	// data there. It may block. Nil hides Export as Markdown.
	SaveFile func(name string, data []byte)
}

// App is the window's state: the Sessions the Daemon lists, the one that is
// open, and which panes show. What a view shows is held in signals, which
// the view follows; they are read and written on the UI thread only.
type App struct {
	cfg  Config
	look *look
	// ctx ends when the window closes, and with it every call to the Daemon.
	ctx  context.Context
	stop context.CancelFunc

	// convs holds the conversations opened or followed so far, by Session ID,
	// most of them let go. followed changes each time one is added, so a view
	// that reads a conversation of convs follows it in the map's place.
	convs    map[string]*conversation
	followed *ui.Signal[int]
	// loaded says the Daemon's catalog arrived, and problem what the last
	// call that belongs to no conversation could not do.
	loaded  *ui.Signal[bool]
	problem *ui.Signal[string]
	// unsent are the messages the Daemon refused while the person was
	// elsewhere, in the order they were sent.
	unsent *ui.Signal[[]unsent]

	// sessions is the Daemon's list, most recently updated first, and
	// selected the ID of the open one ("" before the first message of a new
	// conversation).
	sessions       *ui.Signal[[]contract.SessionInfo]
	sessionRequest uint64 // latest list request issued on the UI thread
	selected       *ui.Signal[string]
	// catalog is what a new Run would be built from: the models, and whether
	// a key is set.
	catalog *ui.Signal[contract.Catalog]
	// status is what the Daemon last said about itself, and link how the
	// connection to it stands.
	status *ui.Signal[contract.Status]
	link   *ui.Signal[linkState]
	// startFailed says the Daemon is gone and the last attempt to start
	// another failed.
	startFailed *ui.Signal[bool]

	// sidebarHidden and overviewShown say which side panes the person
	// chose to show, and sideNarrow whether they asked for the sidebar
	// while the window is too narrow for it (narrow).
	sidebarHidden *ui.Signal[bool]
	overviewShown *ui.Signal[bool]
	sideNarrow    *ui.Signal[bool]
	// room is the size of the window's content, which a zoom makes smaller.
	room ui.Reader[ui.Size]

	// root is the whole window, and lift the card the person drags over it.
	root ui.Element
	lift lifting
	// changes is what the open conversation changed.
	changes *ui.Memo[changes]
	// tasksHere are the background tasks of the open conversation, in the order
	// a card lists them.
	tasksHere *ui.Memo[[]contract.TaskInfo]
	// usage is what the open conversation cost and used.
	usage usage
	// onRow is the key of the row of a card under the pointer, whose card is not
	// filled around it, and "" when the pointer is on none.
	onRow *ui.Signal[string]
	// forking says the Daemon was asked for a fork and has not answered.
	forking bool
	// greetings gives the line each new conversation opens with, and started
	// counts the times the person asked for one.
	greetings deck
	started   *ui.Signal[int]
	// draft is the text in the composer, and workspace the directory a new
	// conversation works in.
	draft     *ui.Signal[string]
	workspace *ui.Signal[string]
	// back is the earlier message the next one takes the place of.
	back *ui.Signal[goingBack]
	// composer is the composer's text area, once the view made it.
	composer *ui.TextAreaElement
	// handing is the files of the draft, and thumbs the pictures of files.
	handing handing
	thumbs  thumbs

	// pickedModel and pickedEffort are what the person chose for the next
	// Run; modelOpen and effortOpen say whether the menu of the models and
	// that of the efforts show.
	pickedModel  *ui.Signal[string]
	pickedEffort *ui.Signal[string]
	modelOpen    *ui.Signal[bool]
	effortOpen   *ui.Signal[bool]
	// sendOpen says whether the menu of ways to send shows.
	sendOpen *ui.Signal[bool]
	// settingsShown says the Settings view shows in place of the
	// conversation, and settingsPage which of its pages is open.
	settingsShown *ui.Signal[bool]
	settingsPage  *ui.Signal[int]
	// prefs are how the person likes the window to look.
	prefs *ui.Signal[Prefs]
	keys  map[string]binding
	// inspection holds the expanded card and any selected timeline entry.
	inspection *ui.Signal[inspectionTarget]
	// squeezed are the cards over the composer that stand as one line for want
	// of room.
	squeezed *ui.Memo[[]string]
	// spaces is what the window knows of the named Workspaces, and the view
	// that shows one in the conversation's place.
	spaces spaceState
	// search is the search of every conversation.
	search searching
	// models is the state of the Models page of Settings.
	models modelsView
	// mcp is the MCP servers page.
	mcp mcpView
	// sizes is past which size conversations are compacted.
	sizes compactSizes
	// rules are those of every place, and suggested the changes of rules the
	// Agent suggests.
	rules     keptRules
	suggested suggestedRules
	// tasks are the Daemon's background tasks, newest first.
	tasks *ui.Signal[[]contract.TaskInfo]
	// rename is the title the person edits, moreOpen says whether the
	// header's menu shows, and find is the find field of the conversation.
	rename renaming
	// hold keeps the order of the sidebar's list while the pointer moves over it.
	hold orderHold
	// order is the drag of a group of the sidebar to another place.
	order ordering
	// fit is the sidebar's shrink to fit.
	fit      fitting
	moreOpen *ui.Signal[bool]
	find     finder
	// ranKey is the key that last ran an entry of a menu, until another is
	// pressed.
	ranKey ui.Key
}

// linkState is how the connection to the Daemon stands.
type linkState int

const (
	// linkUp is a Daemon that answers.
	linkUp linkState = iota
	// linkRetrying is a connection that dropped and is being made again.
	linkRetrying
)

// pane is what shows under the header.
type pane int

const (
	// paneBody is the conversation with the dock under it.
	paneBody pane = iota
	// paneSettings is the Settings view.
	paneSettings
	// paneContext is the Context view.
	paneContext
	// paneWorkspace is the view of a named Workspace.
	paneWorkspace
	// paneSearch is the search of every conversation.
	paneSearch
)

// New returns an App with nothing loaded yet.
func New(cfg Config) *App {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Workspace == "" {
		cfg.Workspace = cfg.Home
	}
	if err := addMarksFont(); err != nil {
		cfg.Problem = cmp.Or(cfg.Problem, err.Error())
	}
	prefs := loadPrefs(cfg.PrefsPath)
	ctx, stop := context.WithCancel(context.Background())
	return &App{
		cfg: cfg, look: colors, ctx: ctx, stop: stop, convs: map[string]*conversation{}, followed: ui.NewSignal(0),
		started: ui.NewSignal(0), loaded: ui.NewSignal(false), problem: ui.NewSignal(cfg.Problem), unsent: ui.NewSignalFunc[[]unsent](nil, nil),
		sessions: ui.NewSignalFunc([]contract.SessionInfo(nil), nil), selected: ui.NewSignal(""),
		catalog: ui.NewSignalFunc(contract.Catalog{}, nil), status: ui.NewSignalFunc(contract.Status{}, nil),
		link: ui.NewSignal(linkUp), startFailed: ui.NewSignal(false),
		sidebarHidden: ui.NewSignal(false), overviewShown: ui.NewSignal(false), sideNarrow: ui.NewSignal(false),
		draft: ui.NewSignal(""), workspace: ui.NewSignal(cfg.Workspace),
		back:    ui.NewSignal(goingBack{}),
		handing: newHanding(), thumbs: newThumbs(),
		pickedModel: ui.NewSignal(""), pickedEffort: ui.NewSignal(""),
		modelOpen: ui.NewSignal(false), effortOpen: ui.NewSignal(false), sendOpen: ui.NewSignal(false),
		settingsShown: ui.NewSignal(false), settingsPage: ui.NewSignal(0),
		prefs:      ui.NewSignalFunc(prefs, nil),
		keys:       prefs.activeKeys(),
		inspection: ui.NewSignal(inspectionTarget{}),
		tasks:      ui.NewSignalFunc([]contract.TaskInfo(nil), nil), moreOpen: ui.NewSignal(false),
		spaces: newSpaceState(), search: newSearching(), lift: newLifting(), models: newModelsView(), mcp: newMCPView(), rules: newKeptRules(), sizes: newCompactSizes(), suggested: newSuggestedRules(), rename: newRenaming(), hold: newOrderHold(), order: newOrdering(), fit: newFitting(), find: newFinder(),
	}
}

// Close saves the rules the person typed last and ends every call to the
// Daemon. The Runs go on there. It is called once the window handles no more
// input.
func (a *App) Close() {
	a.keepRules()
	a.stop()
}

// View builds the window: the sidebar, the conversation with its header, and
// the Overview pane. It runs once, as the window opens; what it made follows
// the App's signals.
func (a *App) View() {
	a.followTheme()
	a.followRoom()
	a.followSizes()
	a.followRunning()
	a.followSeen()
	bar := ui.Current().TitleBar()
	window := ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch)).OnKey(a.heldKey)
	a.root = window
	a.followChanges()
	a.followTasks()
	a.followUsage()
	a.lifts()
	a.aloft()
	a.takeBeside(window)
	window.Children(func() {
		a.sidePane(bar)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Background(a.look.canvas)).Children(func() {
			a.header(bar)
			a.contextKeys()
			a.workspaceKeys()
			a.searchKeys()
			a.body()
			ui.Show(a.settingsShown, a.settings)
			ui.DynamicOn(a.inspection.Get, func(target inspectionTarget) {
				if target.card != "" {
					a.contextView(a.conv(), target)
				}
			})
			ui.Show(a.showsWorkspace, a.workspaceView)
			ui.Show(a.showsSearch, a.searchView)
		})
		ui.Show(a.overviewMounted, func() {
			ui.DynamicOn(a.convID, func(id string) { a.overview(a.convs[id]) })
		})
	})
	ui.Watch(a.selected.Get, func(_, before string) {
		a.stayHere()
		a.letGo(before)
	})
	ui.Watch(a.pane, func(now, was pane) {
		if now == paneBody && was != paneBody {
			// The composer takes the focus only once it shows again.
			a.focusComposer()
		}
	})
}

// windowWidth is how wide the window is.
func (a *App) windowWidth() float32 { return a.root.LayoutBounds().W }

// pane says what shows under the header. A binding that calls it follows
// the choice.
func (a *App) pane() pane {
	switch {
	case a.settingsShown.Get():
		return paneSettings
	case a.showsWorkspace():
		return paneWorkspace
	case a.showsSearch():
		return paneSearch
	case a.showsContext():
		return paneContext
	}
	return paneBody
}

// divider builds the hairline between two panes. The panes share one
// ground, so the line alone parts them.
func (a *App) divider() {
	ui.Box().Style(s.Width(1), s.NoShrink(true), s.Background(a.look.canvas)).Children(func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(a.look.line))
	})
}

// foldMotion is how a fold, and what moves with one, goes to its place, and
// fadeMotion how what only fades does.
var (
	foldMotion = ui.Animation{Duration: foldTime, Ease: ui.EaseOut}
	fadeMotion = ui.Animation{Duration: fadeTime, Ease: ui.EaseOut, NonMotion: true}
)

// session finds a Session of the list by its ID.
func (a *App) session(id string) (contract.SessionInfo, bool) {
	for _, s := range a.sessions.Get() {
		if s.ID == id {
			return s, true
		}
	}
	return contract.SessionInfo{}, false
}

// body builds what is under the header: the conversation with the dock
// under it, or the start of a new one. Both are the same three parts, so
// that the dock is one element that moves from the middle of a new
// conversation to the foot as the first message is sent. It stays made
// while Settings or the Context view shows in its place, so that the
// composer and the reader's place are as they were on the way back.
func (a *App) body() {
	a.shortcuts()
	basis := ui.AnimateTo(a.startHeight, foldMotion)
	ui.Column().Hidden(func() bool { return a.pane() != paneBody }).Style(s.Grow(1), s.MinHeight(0)).
		OnFileDrop(a.handPaths).OnFileDragOver(a.handing.over.Set).Children(func() {
		ui.Column().Key("over-dock").Style(s.Grow(1), s.MinHeight(0), s.Basis(func() s.Length { return s.Px(basis.Get()) })).Children(func() {
			ui.DynamicOn(a.convID, func(id string) {
				if cv := a.convs[id]; cv != nil {
					ui.Show(cv.read, func() { a.stream(cv) })
					return
				}
				a.start()
			})
		})
		a.dock()
		a.underDock()
	})
}

// greetingStyle is how the line a new conversation opens with is set: the
// one large text of the window, heavy, and set tight.
var greetingStyle = s.Of(s.FontSize(greetingSize), s.FontWeight(s.Weight(greetingWeight)), s.LetterSpacing(greetingTracking))

// start builds the top of a new conversation: one line, right over the
// composer, a little over the middle of the pane. Nothing else is on it.
func (a *App) start() {
	ui.Box().Style(s.Grow(1))
	ui.Row().Style(s.NoShrink(true), s.Justify(s.Center), s.Padding(0, dockPad, startGap, dockPad)).Children(func() {
		ui.DynamicOn(a.started.Get, func(int) { a.typed(a.greetings.draw()) })
	})
}

// startHeight is the height the top of a new conversation takes before the
// free room is shared out, and 0 in a conversation. A binding that calls it
// follows which conversation is open.
func (a *App) startHeight() float32 {
	if a.conv() != nil {
		return 0
	}
	return ui.ShapeText(greetings[0], greetingStyle, 0).Height + startGap
}

// startGap is the room between the line a new conversation opens with and
// the composer, and startBelow how much more of the pane's free room is
// under the composer than over the line.
const (
	startGap   = 22
	startBelow = 1.5
)

// The line a new conversation opens with is the one large text of the
// window: heavy, and set tight.
const (
	greetingWeight   = 600
	greetingTracking = -0.45
)

// shortcuts takes a conversation key only while it has something to do,
// so that it reaches what else would take it.
func (a *App) shortcuts() {
	ui.Show(func() bool { return a.pane() == paneBody && a.conv() != nil }, func() {
		a.keys["jump_to_end"].bind(func() { a.conv().scrollToEnd() })
		a.keys["find"].bind(a.openFind)
	})
	ui.Show(func() bool { return a.goesBack() && a.unpaneled() }, func() { a.keys["escape"].bind(a.stayHere) })
	ui.Show(a.stoppable, func() {
		a.keys["escape"].bind(a.abort)
		a.keys["interrupt"].bind(func() { a.send(contract.MessageInterrupt) })
	})
}

// stoppable says Escape would stop a Run: one is in flight in the open
// conversation, and there is nothing that Escape closes first.
func (a *App) stoppable() bool {
	return a.running() && a.unpaneled() && !a.goesBack()
}

// unpaneled says the conversation shows with no panel open that Escape
// closes first.
func (a *App) unpaneled() bool {
	return a.pane() == paneBody && !a.composerPanelOpen()
}

// composerPanelOpen says a panel of the composer shows: the models, the
// efforts, the ways to send or the places to work in.
func (a *App) composerPanelOpen() bool {
	return a.modelOpen.Get() || a.effortOpen.Get() || a.sendOpen.Get() || a.spaces.pickOpen.Get()
}

// greetingSize is the size of the line a new conversation opens with.
const greetingSize = 22

// NewConversation opens an empty conversation. It is what the menu's New
// Conversation does.
func (a *App) NewConversation() { a.startNew() }

// ToggleSidebar shows or hides the sidebar. While the window is too
// narrow for it, the choice lasts until the window has room again.
func (a *App) ToggleSidebar() {
	if ui.Untrack(a.narrow) {
		a.sideNarrow.Set(!a.sideNarrow.Peek())
		return
	}
	a.sidebarHidden.Set(!a.sidebarHidden.Peek())
}

// ToggleOverview shows or hides the Overview pane.
func (a *App) ToggleOverview() {
	if ui.Untrack(a.overviewSeen) {
		a.overviewShown.Set(false)
		return
	}
	a.openOverview()
}

// ToggleSettings shows the Settings view, or goes back to the conversation.
func (a *App) ToggleSettings() {
	a.settingsShown.Set(!a.settingsShown.Peek())
	if a.settingsShown.Peek() {
		a.collapseInspection()
		a.closeWorkspace()
		a.closeSearch()
		a.reload()
	}
}
