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
	// kit builds the parts of the views, in the look every view draws with.
	kit
	cfg Config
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
	// while the window is too narrow for it (roomView.narrow).
	sidebarHidden *ui.Signal[bool]
	overviewShown *ui.Signal[bool]
	sideNarrow    *ui.Signal[bool]
	// room is the room the window's content has, and what shows in it.
	room roomView

	// root is the whole window, lift the card the person drags over it, and
	// cards the deck the cards stand in.
	root  ui.Element
	lift  lifting
	cards cardsView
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
	// picker is the choice of the model and the effort, and compose the
	// composer with its controls.
	picker  modelPicker
	compose composerView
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
	a := &App{
		cfg:           cfg,
		look:          colors,
		ctx:           ctx,
		stop:          stop,
		convs:         map[string]*conversation{},
		followed:      ui.NewSignal(0),
		loaded:        ui.NewSignal(false),
		problem:       ui.NewSignal(cfg.Problem),
		unsent:        ui.NewSignalFunc[[]unsent](nil, nil),
		sessions:      ui.NewSignalFunc([]contract.SessionInfo(nil), nil),
		selected:      ui.NewSignal(""),
		catalog:       ui.NewSignalFunc(contract.Catalog{}, nil),
		status:        ui.NewSignalFunc(contract.Status{}, nil),
		link:          ui.NewSignal(linkUp),
		startFailed:   ui.NewSignal(false),
		tasks:         ui.NewSignalFunc([]contract.TaskInfo(nil), nil),
		sidebarHidden: ui.NewSignal(false),
		overviewShown: ui.NewSignal(false),
		sideNarrow:    ui.NewSignal(false),
		started:       ui.NewSignal(0),
		draft:         ui.NewSignal(""),
		workspace:     ui.NewSignal(cfg.Workspace),
		back:          ui.NewSignal(goingBack{}),
		pickedModel:   ui.NewSignal(""),
		pickedEffort:  ui.NewSignal(""),
		prefs:         ui.NewSignalFunc(prefs, nil),
		keys:          prefs.activeKeys(),
	}
	a.initViews()
	return a
}

// initViews gives a new App the state of its views: every menu and every pane
// in the conversation's place closed, and nothing typed, dragged or read.
func (a *App) initViews() {
	a.modelOpen = ui.NewSignal(false)
	a.effortOpen = ui.NewSignal(false)
	a.sendOpen = ui.NewSignal(false)
	a.moreOpen = ui.NewSignal(false)
	a.settingsShown = ui.NewSignal(false)
	a.settingsPage = ui.NewSignal(0)
	a.inspection = ui.NewSignal(inspectionTarget{})
	a.spaces = newSpaceState(a)
	a.search = newSearching(a)
	a.models = newModelsView(a)
	a.mcp = newMCPView(a)
	a.sizes = newCompactSizes()
	a.rules = newKeptRules(a)
	a.suggested = newSuggestedRules(a)
	a.handing = newHanding(a)
	a.picker = newModelPicker(a)
	a.compose = newComposerView(a)
	a.thumbs = newThumbs()
	a.lift = newLifting(a)
	a.cards = newCardsView(a)
	a.room = newRoomView(a)
	a.rename = newRenaming(a)
	a.hold = newOrderHold()
	a.order = newOrdering(a)
	a.fit = newFitting(a)
	a.find = newFinder(a)
}

// Close saves the rules the person typed last and ends every call to the
// Daemon. The Runs go on there. It is called once the window handles no more
// input.
func (a *App) Close() {
	a.spaces.keepRules()
	a.stop()
}

// session finds a Session of the list by its ID.
func (a *App) session(id string) (contract.SessionInfo, bool) {
	for _, s := range a.sessions.Get() {
		if s.ID == id {
			return s, true
		}
	}
	return contract.SessionInfo{}, false
}
