// Package window is what the person sees and types into: the list of
// conversations, the conversation of one Session, and the composer under it,
// drawn as native UI. It is a Client of the Daemon: it reads a Session's
// Events, sends what the person types, and holds no logic of the Agent.
package window

import (
	"cmp"
	"context"
	"image"
	"slices"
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
	// ShowWindow brings a hidden window back to the front when a menu command or
	// session open runs while the app is kept alive in the Dock. Nil is a no-op.
	ShowWindow func()
	// Home is the person's home directory, which a path is shown relative to.
	Home string
	// Workspace is the folder a new conversation works in until the person
	// picks another. Empty starts without a folder so that loading the catalog
	// does not scan the home directory for project instructions.
	Workspace string
	// Now is the clock ages are counted from. Nil is time.Now.
	Now func() time.Time
	// PickFolder asks the person for a folder, starting at from, and may
	// block. Nil leaves the folder of a new conversation as it is.
	PickFolder func(from string) (dir string, ok bool)
	// Problem is what went wrong before the window opened, such as a missing
	// font or a launch without a Backend. Recoverable Daemon startup failures use
	// StartProblem instead.
	Problem string
	// StartProblem is why the initial Daemon connection failed when launching
	// with a lazy backend. It clears automatically once the Daemon answers.
	StartProblem string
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
	cfg Config
	// now is the clock the window tells the time by.
	now clock
	// daemon is how the window asks the Daemon, and stop ends every call.
	daemon *daemon
	stop   context.CancelFunc

	// convs is the conversations: the Daemon's list, the open one, and what
	// the window follows of each.
	convs *conversations
	// page is the opened conversation of a sub-agent.
	page *agentPage
	// problem is what the last call that belongs to no conversation could not
	// do, startProblem holds a recoverable Daemon startup failure, and
	// windowProblem holds window-level file or preferences errors that show in
	// both the conversation dock and Settings until dismissed.
	problem       *ui.Signal[string]
	startProblem  *ui.Signal[string]
	windowProblem *ui.Signal[string]
	// unsent are the messages the Daemon refused while the person was
	// elsewhere, and those that may not have arrived, in the order they were sent.
	unsent *ui.Signal[[]unsent]

	// catalog is what a new Run would be built from: the models, and whether
	// a key is set.
	catalog modelCatalog
	// status is what the Daemon last said about itself, and link how the
	// connection to it stands.
	status *mirror[contract.Status]
	link   *ui.Signal[linkState]

	// room is the room the window's content has, and what shows in it.
	room roomView
	// side is the left pane.
	side sidebar

	// root is the whole window, lift the card the person drags over it, and
	// cards the deck the cards stand in.
	root  ui.Element
	grip  resizeGrip
	lift  lifting
	cards cardsView
	// files is what the open conversation changed and read, and taskCard its
	// background tasks.
	files    filesView
	taskCard taskCard
	// usage is what the open conversation cost, with its cache and its speed.
	usage usage
	// used is the extensions and the sources it used.
	used ledgerView
	// forking says the Daemon was asked for a fork and has not answered, and
	// deleting records Sessions with a delete requested by this window in flight.
	forking  bool
	deleting map[string]bool
	// greetings gives the line each new conversation opens with, scenes the scene
	// under it, and started counts the times the person asked for one.
	greetings deck
	scenes    deck
	started   *ui.Signal[int]
	// making is the new conversation the person is in, from its first message
	// until the Daemon made it, and pendingMaking keeps detached creations whose
	// follow-up drafts must stay persisted until NewSession answers.
	making        *unmade
	pendingMaking []*unmade
	nextRescue    int
	// draft is the message the person writes, drafts isolates and persists
	// drafts per conversation, and workspace the directory a new conversation works in.
	draft     *draft
	drafts    *draftStore
	workspace *ui.Signal[string]
	// handing is the files of the draft, and thumbs the pictures of files.
	handing handing
	thumbs  thumbs

	// picker is the choice of the model and the effort, and compose the
	// composer with its controls.
	picker  modelPicker
	compose composerView
	// panes is what shows under the header.
	panes *panes
	// edge is the edge of an expanded page, and how much of the conversation shows
	// beside it.
	edge pageEdge
	// prefs are how the person likes the window to look, and the shortcuts,
	// and popups opens the menus and the panels over it.
	prefs  *preferences
	popups *popups
	// opener opens a path, or shows it in Finder.
	opener *opener
	// spaces is what the window knows of the named Workspaces, and the view
	// that shows one in the conversation's place.
	spaces *spaceState
	// search is the search of every conversation.
	search searching
	// models is the state of the Models page of Settings.
	models *modelsView
	// mcp is the MCP servers page.
	mcp mcpView
	// sizes is past which size conversations are compacted.
	sizes *compactSizes
	// rules are those of every place, and suggested the changes of rules the
	// Agent suggests.
	rules     keptRules
	suggested *suggestedRules
	// tasks are the Daemon's background tasks.
	tasks *taskList
	// rename is the title the person edits, moreOpen says whether the
	// header's menu shows, and find is the find field of the conversation.
	rename   renaming
	moreOpen *ui.Signal[bool]
	find     finder
}

// linkState is how the connection to the Daemon stands.
type linkState int

const (
	// linkUp is a Daemon that tells its notices, or the first one, which is
	// still being connected to.
	linkUp linkState = iota
	// linkRetrying is a connection that dropped and is being made again.
	linkRetrying
	// linkStartFailed is one that is being made again after no Daemon could be
	// started.
	linkStartFailed
)

// New returns an App with nothing loaded yet.
func New(cfg Config) *App {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if err := addMarksFont(); err != nil {
		cfg.Problem = cmp.Or(cfg.Problem, err.Error())
	}
	ctx, stop := context.WithCancel(context.Background())
	d := newDaemon(ctx, cfg.Backend, cfg.Post)
	prefs := newPreferences(cfg.PrefsPath)
	a := &App{
		cfg:           cfg,
		daemon:        d,
		stop:          stop,
		problem:       ui.NewSignal(cfg.Problem),
		startProblem:  ui.NewSignal(cfg.StartProblem),
		windowProblem: ui.NewSignal(prefs.loadProblem),
		unsent:        ui.NewSignalFunc[[]unsent](nil, nil),
		link:          ui.NewSignal(linkUp),
		started:       ui.NewSignal(0),
		draft:         newDraft(),
		workspace:     ui.NewSignal(cfg.Workspace),
		prefs:         prefs,
		deleting:      map[string]bool{},
	}
	prefs.onError = func(msg string) {
		if a.windowProblem.Peek() == "" {
			a.windowProblem.Set(msg)
		}
	}
	a.convs = newConversations(d, newSubmissions(a.unsent), a.deletedElsewhere)
	a.page = newAgentPage()
	// [LIMITATION] a status that could not be read stays as it was, until the Daemon is connected to again.
	a.status = newMirror(d, always(Backend.Status), func(err error) { a.mcp.statusAnswered(err) })
	a.catalog = newModelCatalog(d, a.workspace, a.catalogAnswered)
	a.popups = &popups{prefs: a.prefs}
	a.tasks = newTaskList(a.daemon, a.convs, a.problem)
	a.opener = &opener{open: cfg.OpenPath, reveal: cfg.Reveal, thumbs: &a.thumbs, popups: a.popups}
	a.now = func() time.Time { return a.cfg.Now() }
	a.initViews()
	return a
}

// initViews gives a new App the state of its views: every menu and every pane
// in the conversation's place closed, and nothing typed, dragged or read. A view
// that is given as a pointer may be made after the one that takes it, which
// must not read it before the window draws, and any other must be made before.
func (a *App) initViews() {
	a.moreOpen = ui.NewSignal(false)
	a.spaces = newSpaceState(a)
	a.search = newSearching(a)
	a.panes = newPanes(a.convs)
	a.edge = newPageEdge(a.panes)
	a.models = newModelsView(a)
	a.mcp = newMCPView(a)
	a.sizes = newCompactSizes(a.daemon, a.now, a.prefs, a.convs, &a.picker)
	a.rules = newKeptRules(a)
	a.suggested = newSuggestedRules(a)
	a.handing = newHanding(a.draft, a.convs, &a.thumbs, a.opener)
	a.handing.home, a.handing.previewFile, a.handing.addFile, a.handing.viewComments = a.cfg.Home, a.previewFile, a.addToFollowUp, a.viewComments
	a.drafts = newDraftStore(draftsPathOf(a.cfg.PrefsPath), a.now)
	a.drafts.rescued = a.rescuedUnsent
	a.drafts.activePending = a.activeMakingPending
	a.drafts.onRescuedSync = a.syncRescuedUnsent
	a.drafts.onError = func(msg string) {
		if a.windowProblem.Peek() == "" {
			a.windowProblem.Set(msg)
		}
	}
	if a.drafts.loadProblem != "" && a.windowProblem.Peek() == "" {
		a.windowProblem.Set(a.drafts.loadProblem)
	}
	a.drafts.loadInitial(a.draft, &a.handing)
	if len(a.drafts.initialRescued) > 0 {
		a.unsent.Set(slices.Clone(a.drafts.initialRescued))
	}
	a.convs.onQueued = a.handing.bindMessage
	a.convs.onDropped = a.handing.discardSentByMessage
	a.convs.onListed = a.reconcileUnsentSessions
	a.picker = newModelPicker(a.convs, a.catalog, a.popups)
	a.compose = newComposerView(a)
	a.thumbs = newThumbs(a.daemon.ctx, a.cfg.Preview, a.daemon.post)
	a.lift = newLifting(a.prefs, &a.room, &a.cards, a.windowWidth)
	a.usage = newUsage(a.now, a.convs.current, a.catalog)
	a.used = newLedgerView(a.convs, &a.cards)
	a.cards = newCardsView(a)
	a.files = newFilesView(a)
	a.taskCard = newTaskCard(a.tasks, a.now, &a.cards, a.opener)
	a.room = newRoomView(a.prefs, a.panes, a.cfg.SetMinSize)
	a.rename = newRenaming(a.prefs, a.convs, a.problem)
	a.side = newSidebar(a)
	a.find = newFinder(a.prefs, a.draft.focus)
}

// Close saves unsent drafts and the rules the person typed last, has the Daemon
// take what else they did last, and ends every call to it. The Runs go on there.
// It is called once the window handles no more input.
func (a *App) Close() {
	if a.making != nil {
		a.making.abandoned = true
	}
	for _, mk := range a.pendingMaking {
		mk.abandoned = true
	}
	a.FlushDrafts()
	// [LIVENESS] a Daemon that does not answer cannot keep the window from closing.
	ctx, cancel := context.WithTimeout(a.daemon.ctx, closeWait)
	defer cancel()
	a.spaces.keepRules(ctx)
	a.daemon.finish(ctx)
	a.stop()
}

// FlushDrafts writes any modified unsent conversation drafts to disk.
func (a *App) FlushDrafts() {
	if a.drafts != nil {
		a.drafts.flush(a.draft, &a.handing)
	}
}

// ShowProblem displays a dismissible window-level problem message (such as a
// file open/save failure) in the banner and Settings. Must be called on the UI thread.
func (a *App) ShowProblem(msg string) {
	a.windowProblem.Set(msg)
}

func (a *App) showWindow() {
	if a.cfg.ShowWindow != nil {
		a.cfg.ShowWindow()
	}
}
