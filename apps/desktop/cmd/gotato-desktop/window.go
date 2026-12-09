package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/window"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/daemon"
	"github.com/jinhuang712/gotato/harness/local"
)

const (
	// windowWidth and windowHeight are the size the window opens at, and
	// windowMinWidth and windowMinHeight the smallest it gets, in points.
	windowWidth     = 1180
	windowHeight    = 780
	windowMinWidth  = 640
	windowMinHeight = 480
	// logFile is the name of the Daemon's log, and prefsFile that of the
	// window's preferences in the data folder.
	logFile   = "daemon.log"
	prefsFile = "window.json"
	// keyFile is the name of the key file in the configuration folder, and
	// keyDirMode and keyFileMode the modes it and its folder are made with.
	keyFile     = "env"
	keyDirMode  = 0o700
	keyFileMode = 0o600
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
		PickFiles:  func(from string) []string { return pickFiles(win, from) },
		Preview:    preview,
		PrefsPath:  filepath.Join(local.DirsOf(home).Data, prefsFile),
		OpenPath:   func(path string) { openPath(home, path) },
		Reveal:     func(path string) { mygo.Shell.ShowItemInFolder(path) },
		SaveFile:   func(name string, data []byte) { saveFile(win, home, name, data) },
	}
	daemon, err := connectWindow(home, "")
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
	return client.Connect(context.Background(), connectConfig(home, executable))
}

// connectWindow connects as connect does, with a Client that finds or starts
// a Daemon again the same way when its Daemon is gone.
func connectWindow(home, executable string) (*client.Client, error) {
	cfg := connectConfig(home, executable)
	cfg.Redial = true
	return client.Connect(context.Background(), cfg)
}

// connectConfig says where the Daemon of this build under a home directory
// listens and how to start executable as one.
func connectConfig(home, executable string) client.ConnectConfig {
	dirs := local.DirsOf(home)
	return client.ConnectConfig{
		RunDir: dirs.Run, Version: daemon.ExecutableVersion(), Executable: executable, LogFile: filepath.Join(dirs.Logs, logFile),
	}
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

// pickFiles asks the person for files with the system's dialog. It blocks
// until the dialog closes.
func pickFiles(win *mygo.Window, from string) []string {
	picked, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: "Choose files to attach", DefaultPath: from, Multiple: true})
	if err != nil {
		return nil
	}
	return picked
}

// exportMode is the mode an exported file is written with.
const exportMode = 0o644

// saveFile asks the person where to save a file with the system's dialog,
// starting in their Documents folder, and writes data there. It blocks until
// the dialog closes.
func saveFile(win *mygo.Window, home, name string, data []byte) {
	to, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent: win, Title: "Export the conversation", DefaultPath: filepath.Join(home, "Documents", name), CreateDirectories: true,
	})
	if err != nil || to == "" {
		return
	}
	// [LIMITATION] a file that cannot be written shows nothing in the window.
	_ = os.WriteFile(to, data, exportMode)
}

// openPath opens a file or a folder in the app the system picks for it. The
// key file is made, empty, when it is missing, so the person can write the
// key in it.
func openPath(home, path string) {
	if key := filepath.Join(local.DirsOf(home).Global, keyFile); path == key {
		// [LIMITATION] a key file that cannot be made is left to open's own failure.
		_ = os.MkdirAll(filepath.Dir(key), keyDirMode)
		if f, err := os.OpenFile(key, os.O_CREATE|os.O_WRONLY, keyFileMode); err == nil {
			_ = f.Close()
		}
	}
	start("open", path)
}

// start runs a command and does not wait for it.
func start(name string, args ...string) {
	cmd := exec.Command(name, args...)
	// [LIMITATION] a path the system cannot open shows nothing in the window.
	if err := cmd.Start(); err != nil {
		return
	}
	go func() { _ = cmd.Wait() }()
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
			{Label: "Attach Files…", Accelerator: "CmdOrCtrl+O", Click: act(app.AttachFiles)},
			mygo.Separator(),
			{Label: "Settings…", Accelerator: "CmdOrCtrl+,", Click: act(app.ToggleSettings)},
		}},
		{Role: mygo.RoleEditMenu},
		{Label: "View", Submenu: []*mygo.MenuItem{
			{Label: "Toggle Sidebar", Accelerator: "CmdOrCtrl+\\", Click: act(app.ToggleSidebar)},
			{Label: "Toggle Overview", Accelerator: "CmdOrCtrl+I", Click: act(app.ToggleOverview)},
			{Label: "Context", Accelerator: "CmdOrCtrl+Shift+I", Click: act(app.ToggleContext)},
			{Label: "Search", Accelerator: "CmdOrCtrl+Shift+F", Click: act(app.OpenSearch)},
			mygo.Separator(),
			{Label: "Actual Size", Accelerator: "CmdOrCtrl+0", Click: act(app.ActualSize)},
			{Label: "Zoom In", Accelerator: "CmdOrCtrl+Plus", Click: act(app.ZoomIn)},
			{Label: "Zoom Out", Accelerator: "CmdOrCtrl+-", Click: act(app.ZoomOut)},
		}},
		{Role: mygo.RoleWindowMenu},
	})
}
