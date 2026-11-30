// Package window is what the person sees and types into: the list of
// conversations, the conversation of one Session, and the composer under it,
// drawn as native UI. It is a Client of the Daemon: it reads a Session's
// Events, sends what the person types, and holds no logic of the Agent.
package window

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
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
	// SaveFile asks the person where to save a file named name, and writes
	// data there. It may block. Nil hides Export as Markdown.
	SaveFile func(name string, data []byte)
}

// App is the window's state: the Sessions the Daemon lists, the one that is
// open, and which panes show. Its fields are read and written on the UI
// thread only.
type App struct {
	cfg  Config
	look *look
	// ctx ends when the window closes, and with it every call to the Daemon.
	ctx  context.Context
	stop context.CancelFunc

	// convs holds the conversations opened so far, by Session ID.
	convs map[string]*conversation
	// loaded says the Daemon's catalog arrived, and problem what the last
	// call that belongs to no conversation could not do.
	loaded  bool
	problem string

	// sessions is the Daemon's list, most recently updated first, and
	// selected the ID of the open one ("" before the first message of a new
	// conversation).
	sessions []contract.SessionInfo
	selected string
	rows     ui.ListState
	// catalog is what a new Run would be built from: the models, and whether
	// a key is set.
	catalog contract.Catalog
	// status is what the Daemon last said about itself, and link how the
	// connection to it stands.
	status contract.Status
	link   linkState
	// startFailed says the Daemon is gone and the last attempt to start
	// another failed.
	startFailed bool

	// sidebarHidden and overviewShown say which side panes show.
	sidebarHidden bool
	overviewShown bool

	// draft is the text in the composer, and workspace the directory a new
	// conversation works in.
	draft     string
	workspace string
	composer  ui.Handle

	// pickedModel and pickedEffort are what the person chose for the next
	// Run, and modelOpen says whether the selector shows.
	pickedModel  string
	pickedEffort string
	modelOpen    bool
	// sendOpen says whether the menu of ways to send shows.
	sendOpen bool
	// panelFresh says a panel opened and its first row is yet to take the
	// focus, and panelWas that a panel showed in the last frame.
	panelFresh, panelWas bool
	// settingsShown says the Settings view shows in place of the
	// conversation, and settingsPage which of its pages is open.
	settingsShown bool
	settingsPage  int
	// contextUsed is the share of the model's context window in use.
	contextUsed float32
	// prefs are how the person likes the window to look.
	prefs Prefs
	// contextShown says the Context view shows in place of the
	// conversation, and ringOpen that the context ring's panel shows.
	contextShown bool
	ringOpen     bool
	// models is the state of the Models page of Settings.
	models modelsView
	// tasks are the Daemon's background tasks, newest first.
	tasks []contract.TaskInfo
	// rename is the title the person edits, moreOpen says whether the
	// header's menu shows, and find is the find field of the conversation.
	rename   renaming
	moreOpen bool
	find     finder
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
	ctx, stop := context.WithCancel(context.Background())
	return &App{cfg: cfg, workspace: cfg.Workspace, ctx: ctx, stop: stop, convs: map[string]*conversation{}, problem: cfg.Problem,
		prefs: loadPrefs(cfg.PrefsPath)}
}

// Close ends every call to the Daemon. The Runs go on there.
func (a *App) Close() { a.stop() }

// View builds the window: the sidebar, the conversation with its header, and
// the Overview pane.
func (a *App) View(c *ui.Context) {
	a.look = useLook(c, a.prefs.Theme)
	bar := c.TitleBar()
	ui.Row(c).Fill().AlignItems(ui.Stretch).Children(func() {
		a.sidePane(c, bar)
		ui.Column(c).Grow(1).MinWidth(0).Background(a.look.canvas).Children(func() {
			a.header(c, bar)
			a.contextKeys(c)
			switch {
			case a.settingsShown:
				a.settings(c)
			case a.showsContext():
				a.contextView(c, a.conv())
			default:
				a.body(c)
			}
		})
		if !a.settingsShown {
			a.models.forget()
		}
		if a.overviewShown && !a.settingsShown && !a.showsContext() {
			a.divider(c)
			a.overview(c, a.conv())
		}
	})
}

// divider builds the hairline between two panes. The panes share one
// ground, so the line alone parts them.
func (a *App) divider(c *ui.Context) {
	ui.Box(c).Width(1).Shrink(0).Background(a.look.canvas).Children(func() {
		ui.Box(c).Fill().Background(a.look.line)
	})
}

// header builds the bar over the conversation: the sidebar's toggle, the
// title, and the Overview's toggle. The window is dragged by it.
func (a *App) header(c *ui.Context, bar ui.TitleBar) {
	clear := float32(0)
	if a.sidebarHidden {
		clear = bar.Left
	}
	head := ui.Row(c.Key("header"))
	left := headerPad + head.AnimateWith("clear", clear, foldTime, ui.EaseOut)
	head.Height(headerHeight).Shrink(0).Padding(0, headerPad, 0, left).Gap(gapTight).DragWindow().Children(func() {
		if a.iconButton(c, "toggle-sidebar", iconSidebar, "Toggle sidebar").Clicked() {
			a.ToggleSidebar()
		}
		a.headerTitle(c)
		if a.settingsShown || a.showsContext() {
			return
		}
		if cv := a.conv(); cv != nil {
			a.headerMenu(c, cv)
		}
		if a.iconButton(c, "toggle-overview", iconOverview, "Toggle Overview").Clicked() {
			a.ToggleOverview()
		}
	})
}

// headerTitle builds the title in the header, or the field it is renamed
// in.
func (a *App) headerTitle(c *ui.Context) {
	if a.renaming(a.selected, true) && !a.settingsShown {
		a.renameField(c).FontWeight(weightMedium).Grow(1)
		return
	}
	ui.Text(c, a.title()).FontSize(sizeUI).FontWeight(weightMedium).SingleLine().Grow(1).MinWidth(0)
}

// headerPad is the room at each end of the header.
const headerPad = 10

// title is the title of the open conversation, or of the Settings view. A
// conversation with no message yet has none.
func (a *App) title() string {
	if a.settingsShown {
		return "Settings"
	}
	if a.showsContext() {
		return "Context"
	}
	if s, ok := a.session(a.selected); ok {
		return s.Title
	}
	return ""
}

// session finds a Session of the list by its ID.
func (a *App) session(id string) (contract.SessionInfo, bool) {
	for _, s := range a.sessions {
		if s.ID == id {
			return s, true
		}
	}
	return contract.SessionInfo{}, false
}

// body builds what is under the header: the conversation with the dock
// under it, or the start of a new one. Both are the same three parts, so
// that the dock is one element that moves from the middle of a new
// conversation to the foot as the first message is sent.
func (a *App) body(c *ui.Context) {
	cv := a.conv()
	a.shortcuts(c, cv)
	ui.Column(c).Grow(1).MinHeight(0).Children(func() {
		over := ui.Column(c.Key("over-dock"))
		over.Grow(1).MinHeight(0).Basis(over.AnimateWith("basis", a.startHeight(c, cv), foldTime, ui.EaseOut)).Children(func() {
			if cv == nil {
				a.start(c)
				return
			}
			a.stream(c, cv)
		})
		a.dock(c, cv)
		a.underDock(c, cv)
	})
}

// start builds the top of a new conversation: one line, right over the
// composer, a little over the middle of the pane. Nothing else is on it.
func (a *App) start(c *ui.Context) {
	ui.Box(c).Grow(1)
	ui.Row(c).Shrink(0).Justify(ui.Center).Padding(0, dockPad, startGap, dockPad).Children(func() {
		ui.Text(c, greeting).FontSize(greetingSize).FontWeight(greetingWeight).LetterSpacing(greetingTracking).SingleLine()
	})
}

// greeting is the line a new conversation opens with.
const greeting = "What needs doing?"

// startHeight is the height the top of a new conversation takes before the
// free room is shared out, and 0 in a conversation.
func (a *App) startHeight(c *ui.Context, cv *conversation) float32 {
	if cv != nil {
		return 0
	}
	_, h := c.MeasureText(0, ui.Span{Text: greeting, Size: greetingSize, Weight: greetingWeight, LetterSpacing: greetingTracking})
	return h + startGap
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
	greetingTracking = -0.6
)

// shortcuts takes the keys that act on the conversation: Command+Down
// jumps to its end, and Escape stops the Run in flight once no panel is
// open to close first.
func (a *App) shortcuts(c *ui.Context, cv *conversation) {
	if cv != nil && c.Shortcut(ui.Cmd, ui.KeyDown) {
		cv.list.ScrollToEnd()
	}
	if cv != nil && c.Shortcut(ui.Cmd, ui.KeyF) {
		a.openFind()
	}
	if cv == nil || !cv.state.Run().Running || a.modelOpen || a.sendOpen {
		return
	}
	if c.Shortcut(0, ui.KeyEscape) {
		a.abort()
	}
}

// greetingSize is the size of the line a new conversation opens with.
const greetingSize = 28

// NewConversation opens an empty conversation. It is what the menu's New
// Conversation does.
func (a *App) NewConversation() { a.startNew() }

// ToggleSidebar shows or hides the sidebar.
func (a *App) ToggleSidebar() { a.sidebarHidden = !a.sidebarHidden }

// ToggleOverview shows or hides the Overview pane.
func (a *App) ToggleOverview() { a.overviewShown = !a.overviewShown }

// ToggleSettings shows the Settings view, or goes back to the conversation.
func (a *App) ToggleSettings() {
	a.settingsShown = !a.settingsShown
	if a.settingsShown {
		a.reload()
	}
}
