package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/client"
	"github.com/jinhuang712/gotato/apps/desktop/harness/local"
	"github.com/jinhuang712/gotato/apps/desktop/window"
)

const (
	// windowWidth and windowHeight are the size the window opens at, and
	// windowMinWidth and windowMinHeight the smallest it gets, in points.
	windowWidth     = 1180
	windowHeight    = 780
	windowMinWidth  = 640
	windowMinHeight = 480
	// logFile is the name of the Daemon's log.
	logFile = "daemon.log"
)

// runWindow opens the window on the Daemon, which it finds or starts, and
// returns when the app quits. The Daemon and its Runs go on.
func runWindow() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("find the home directory: %w", err)
	}
	var win *mygo.Window
	cfg := window.Config{
		Home:       home,
		Post:       func(fn func()) { win.Update(fn) },
		PickFolder: func(from string) (string, bool) { return pickFolder(win, from) },
	}
	daemon, err := connect(home, "")
	if err != nil {
		cfg.Problem = "The Daemon did not start: " + err.Error()
	} else {
		cfg.Backend = window.NewRemote(daemon)
	}
	app := window.New(cfg)
	defer app.Close()
	mygo.App.SetMenu(menu(app, &win))
	mygo.App.WhenReady(func() {
		win = mygo.NewWindow(mygo.WindowOptions{
			Title: "Gotato", Width: windowWidth, Height: windowHeight,
			MinWidth: windowMinWidth, MinHeight: windowMinHeight,
			TitleBarStyle: mygo.TitleBarHiddenInset,
			Content:       ui.View(app.View),
		})
		app.Start()
	})
	return mygo.App.Run()
}

// connect finds the Daemon of this build under a home directory, or starts
// executable as one. An empty executable is this program.
func connect(home, executable string) (*client.Client, error) {
	dirs := local.DirsOf(home)
	return client.Connect(context.Background(), client.ConnectConfig{
		RunDir: dirs.Run, Version: version(), Executable: executable, LogFile: filepath.Join(dirs.Logs, logFile),
	})
}

// pickFolder asks the person for a folder with the system's dialog. It
// blocks until the dialog closes.
func pickFolder(win *mygo.Window, from string) (string, bool) {
	picked, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: win, Title: "Choose the folder to work in", DefaultPath: from, Directory: true, CreateDirectories: true,
	})
	if err != nil || len(picked) == 0 {
		return "", false
	}
	return picked[0], true
}

// menu is the app's menu bar. Each item acts on the window's own thread.
func menu(app *window.App, win **mygo.Window) *mygo.Menu {
	act := func(fn func()) func(*mygo.MenuItem, *mygo.Window) {
		return func(*mygo.MenuItem, *mygo.Window) { (*win).Update(fn) }
	}
	return mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Label: "File", Submenu: []*mygo.MenuItem{
			{Label: "New Conversation", Accelerator: "CmdOrCtrl+N", Click: act(app.NewConversation)},
			mygo.Separator(),
			{Label: "Settings…", Accelerator: "CmdOrCtrl+,", Click: act(app.ToggleSettings)},
		}},
		{Role: mygo.RoleEditMenu},
		{Label: "View", Submenu: []*mygo.MenuItem{
			{Label: "Toggle Sidebar", Accelerator: "CmdOrCtrl+\\", Click: act(app.ToggleSidebar)},
			{Label: "Toggle Overview", Accelerator: "CmdOrCtrl+I", Click: act(app.ToggleOverview)},
		}},
		{Role: mygo.RoleWindowMenu},
	})
}
