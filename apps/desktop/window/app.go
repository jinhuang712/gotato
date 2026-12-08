// Package window is what the person sees and types into: the list of
// conversations, the conversation of one Session, and the composer under it,
// drawn as native UI. It is a Client of the Daemon: it reads a Session's
// Events, sends what the person types, and holds no logic of the Agent.
package window

import (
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

	// convs holds the conversations opened so far, by Session ID, most of them
	// let go. It changes only together with selected, which a view follows in
	// its place.
	convs map[string]*conversation
	// loaded says the Daemon's catalog arrived, and problem what the last
	// call that belongs to no conversation could not do.
	loaded  *ui.Signal[bool]
	problem *ui.Signal[string]

	// sessions is the Daemon's list, most recently updated first, and
	// selected the ID of the open one ("" before the first message of a new
	// conversation).
	sessions *ui.Signal[[]contract.SessionInfo]
	selected *ui.Signal[string]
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

	// sidebarHidden and overviewShown say which side panes show.
	sidebarHidden *ui.Signal[bool]
	overviewShown *ui.Signal[bool]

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
	// Run, and modelOpen says whether the selector shows.
	pickedModel  *ui.Signal[string]
	pickedEffort *ui.Signal[string]
	modelOpen    *ui.Signal[bool]
	// sendOpen says whether the menu of ways to send shows.
	sendOpen *ui.Signal[bool]
	// settingsShown says the Settings view shows in place of the
	// conversation, and settingsPage which of its pages is open.
	settingsShown *ui.Signal[bool]
	settingsPage  *ui.Signal[int]
	// prefs are how the person likes the window to look.
	prefs *ui.Signal[Prefs]
	// contextShown says the Context view shows in place of the
	// conversation.
	contextShown *ui.Signal[bool]
	// spaces is what the window knows of the named Workspaces, and the view
	// that shows one in the conversation's place.
	spaces spaceState
	// models is the state of the Models page of Settings.
	models modelsView
	// sizes is past which size conversations are compacted.
	sizes compactSizes
	// tasks are the Daemon's background tasks, newest first.
	tasks *ui.Signal[[]contract.TaskInfo]
	// rename is the title the person edits, moreOpen says whether the
	// header's menu shows, and find is the find field of the conversation.
	rename   renaming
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
		cfg.Problem = orDefault(cfg.Problem, err.Error())
	}
	ctx, stop := context.WithCancel(context.Background())
	return &App{
		cfg: cfg, look: colors, ctx: ctx, stop: stop, convs: map[string]*conversation{},
		started: ui.NewSignal(0), loaded: ui.NewSignal(false), problem: ui.NewSignal(cfg.Problem),
		sessions: ui.NewSignalFunc([]contract.SessionInfo(nil), nil), selected: ui.NewSignal(""),
		catalog: ui.NewSignalFunc(contract.Catalog{}, nil), status: ui.NewSignalFunc(contract.Status{}, nil),
		link: ui.NewSignal(linkUp), startFailed: ui.NewSignal(false),
		sidebarHidden: ui.NewSignal(false), overviewShown: ui.NewSignal(false),
		draft: ui.NewSignal(""), workspace: ui.NewSignal(cfg.Workspace),
		back:    ui.NewSignal(goingBack{}),
		handing: newHanding(), thumbs: newThumbs(),
		pickedModel: ui.NewSignal(""), pickedEffort: ui.NewSignal(""),
		modelOpen: ui.NewSignal(false), sendOpen: ui.NewSignal(false),
		settingsShown: ui.NewSignal(false), settingsPage: ui.NewSignal(0),
		prefs:        ui.NewSignalFunc(loadPrefs(cfg.PrefsPath), nil),
		contextShown: ui.NewSignal(false),
		tasks:        ui.NewSignalFunc([]contract.TaskInfo(nil), nil), moreOpen: ui.NewSignal(false),
		spaces: newSpaceState(), lift: newLifting(), models: newModelsView(), sizes: newCompactSizes(), rename: newRenaming(), find: newFinder(),
	}
}

// Close ends every call to the Daemon. The Runs go on there.
func (a *App) Close() { a.stop() }

// View builds the window: the sidebar, the conversation with its header, and
// the Overview pane. It runs once, as the window opens; what it made follows
// the App's signals.
func (a *App) View() {
	a.followTheme()
	a.followSizes()
	bar := ui.Current().TitleBar()
	window := ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch)).OnKey(a.heldKey)
	a.root = window
	a.followChanges()
	a.followTasks()
	a.followUsage()
	a.lifts()
	window.Children(func() {
		a.sidePane(bar)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Background(a.look.canvas)).Children(func() {
			a.header(bar)
			a.contextKeys()
			a.workspaceKeys()
			a.body()
			ui.Show(a.settingsShown, a.settings)
			ui.Show(a.showsContext, func() {
				ui.DynamicOn(a.convID, func(id string) { a.contextView(a.convs[id]) })
			})
			ui.Show(a.showsWorkspace, a.workspaceView)
		})
		ui.Show(func() bool { return a.overviewShown.Get() && a.pane() == paneBody }, func() {
			ui.DynamicOn(a.convID, func(id string) { a.overview(a.convs[id]) })
		})
	})
	ui.Watch(a.selected.Get, func(_, before string) {
		a.stayHere()
		a.letGo(before)
	})
	ui.Watch(a.settingsShown.Get, func(shown, _ bool) {
		if !shown {
			a.models.forget()
		}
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

// header builds the bar over the conversation: the sidebar's toggle, the
// title, and the Overview's toggle. The window is dragged by it. It keeps
// clear of the window's controls while the sidebar is hidden.
func (a *App) header(bar ui.Reader[ui.TitleBar]) {
	clear := ui.AnimateTo(func() float32 {
		if a.sidebarHidden.Get() {
			return bar.Get().Left
		}
		return 0
	}, foldMotion)
	ui.Row().Key("header").DragWindow().Style(s.Height(headerHeight), s.NoShrink(true), s.Gap(gapTight), s.Dynamic(func() s.Attr {
		return s.Padding(0, headerPad, 0, headerPad+clear.Get())
	})).Children(func() {
		a.iconButton("toggle-sidebar", iconSidebar, "Toggle sidebar").OnClick(a.ToggleSidebar)
		a.headerTitle()
		ui.Show(func() bool { return a.pane() == paneBody }, func() {
			ui.DynamicOn(a.convID, func(id string) {
				if cv := a.convs[id]; cv != nil {
					a.headerMenu(cv)
				}
			})
			a.iconButton("toggle-overview", iconOverview, "Toggle Overview").OnClick(a.ToggleOverview)
		})
	})
}

// headerTitle builds the title in the header, or the field it is renamed
// in, and under it the folder the conversation works in.
func (a *App) headerTitle() {
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Start)).Children(func() {
		ui.Show(func() bool { return a.renaming(a.selected.Get(), true) && !a.settingsShown.Get() }, func() {
			a.renameField().Style(s.FontWeight(s.Weight(weightMedium)), s.LineHeight(titleLine), s.Width(s.Fill))
		}, func() {
			ui.Text(a.title).Style(s.FontSize(sizeUI), s.FontWeight(s.Weight(weightMedium)), s.LineHeight(titleLine), s.SingleLine(true), s.MaxWidth(s.Fill))
		})
		ui.Show(func() bool { return a.pane() == paneBody && a.conv() != nil }, a.headerFolder)
	})
}

// headerFolder builds the folder of the open conversation, which no longer
// changes. A click shows it in Finder.
func (a *App) headerFolder() {
	b := ui.ButtonBase().Key("folder").Tooltip("The folder this conversation works in")
	b.Style(s.FontSize(sizeFolder), s.LineHeight(titleLine), s.TextColor(a.look.muted), s.MaxWidth(s.Fill), s.Hover(s.TextColor(a.look.text2)))
	b.Children(func() {
		ui.Row().Style(s.Gap(headerIconGap), s.Align(s.Center)).Children(func() {
			ui.Show(a.inSpace, func() {
				ui.Icon(iconWorkspace).Style(s.Width(headerIcon), s.Height(headerIcon), s.NoShrink(true))
			})
			ui.Text(a.folder).Style(s.SingleLine(true), s.MinWidth(0))
		})
	})
	b.OnClick(func() {
		dir := a.workspaceOf(a.conv())
		if w, ok := a.spaceByDir(dir); ok {
			a.openWorkspace(w.ID)
			return
		}
		// [SECURITY] opening a folder that is an app would run it, so the folder is shown and not opened.
		if a.cfg.Reveal != nil {
			a.cfg.Reveal(dir)
		}
	})
}

// folder writes the folder of the open conversation, or of a new one: the
// name of its Workspace, when it works in one.
func (a *App) folder() string {
	dir := a.workspaceOf(a.conv())
	if w, ok := a.spaceByDir(dir); ok {
		return w.Name
	}
	return brief(a.short(dir))
}

// headerIcon is the size of the Workspace's icon in the line under the title,
// and headerIconGap the room between it and the name.
const (
	headerIcon    = 12
	headerIconGap = 4
)

// headerPad is the room at each end of the header, and titleLine the height of
// its two lines as a multiple of their text.
const (
	headerPad = 10
	titleLine = 1.25
)

// title is the title of the open conversation, or of the Settings view. A
// conversation with no message yet has none. A binding that calls it
// follows what it reads.
func (a *App) title() string {
	if a.settingsShown.Get() {
		return "Settings"
	}
	if a.showsWorkspace() {
		return "Workspace"
	}
	if a.showsContext() {
		return "Context"
	}
	if s, ok := a.session(a.selected.Get()); ok {
		return s.Title
	}
	return ""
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

// shortcuts takes the keys that act on the conversation: Command+Down
// jumps to its end, Command+F finds in it, and, once no panel is open to
// close first, Escape takes back the pick of an earlier message, or stops the
// Run in flight, and Option+period interrupts it with the composer's text. A key is taken only while it has something to do,
// so that it reaches what else would take it. Option+period is no key of the
// composer, since it types a character there.
func (a *App) shortcuts() {
	ui.Show(func() bool { return a.pane() == paneBody && a.conv() != nil }, func() {
		ui.Shortcut(ui.Cmd, ui.KeyDown, func() { a.conv().scrollToEnd() })
		ui.Shortcut(ui.Cmd, ui.KeyF, a.openFind)
	})
	ui.Show(func() bool { return a.goesBack() && a.unpaneled() }, func() { ui.Shortcut(0, ui.KeyEscape, a.stayHere) })
	ui.Show(a.stoppable, func() {
		ui.Shortcut(0, ui.KeyEscape, a.abort)
		ui.Shortcut(ui.Alt, ui.KeyPeriod, func() { a.send(contract.MessageInterrupt) })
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
	return a.pane() == paneBody && !a.modelOpen.Get() && !a.sendOpen.Get() && !a.spaces.pickOpen.Get()
}

// greetingSize is the size of the line a new conversation opens with.
const greetingSize = 22

// NewConversation opens an empty conversation. It is what the menu's New
// Conversation does.
func (a *App) NewConversation() { a.startNew() }

// ToggleSidebar shows or hides the sidebar.
func (a *App) ToggleSidebar() { a.sidebarHidden.Set(!a.sidebarHidden.Peek()) }

// ToggleOverview shows or hides the Overview pane.
func (a *App) ToggleOverview() { a.overviewShown.Set(!a.overviewShown.Peek()) }

// ToggleSettings shows the Settings view, or goes back to the conversation.
func (a *App) ToggleSettings() {
	a.settingsShown.Set(!a.settingsShown.Peek())
	if a.settingsShown.Peek() {
		a.closeWorkspace()
		a.reload()
	}
}
