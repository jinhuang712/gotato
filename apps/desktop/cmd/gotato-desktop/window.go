package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/window"
	"github.com/jinhuang712/gotato/harness/cli"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/local"
)

const (
	// windowWidth and windowHeight are the size the window opens at, in points.
	windowWidth  = 1180
	windowHeight = 780
	// prefsFile holds the window preferences in the data folder.
	prefsFile = "window.json"
	// keyFile is the name of the key file in the configuration folder, and
	// keyDirMode and keyFileMode the modes it and its folder are made with.
	keyFile     = "env"
	keyDirMode  = 0o700
	keyFileMode = 0o600
)

// stampFrames stamps the log to the microsecond while the toolkit logs its
// frames there: a check reads the time between two frames from the lines.
func stampFrames() {
	if os.Getenv("MYGO_FRAME_STATS") != "" {
		log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	}
}

func bringWindowFront(win *mygo.Window) {
	if win == nil {
		return
	}
	if win.IsMinimized() {
		win.Restore()
	}
	win.Show()
	mygo.App.Show()
}

func ensureWindowVisible(win *mygo.Window) {
	if win == nil || (win.IsVisible() && !win.IsMinimized()) {
		return
	}
	bringWindowFront(win)
}

// runWindow opens a window or hands the launch to the existing one. Only
// a window takes the lock. The Daemon and the CLI run independently.
func runWindow(session string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("find the home directory: %w", err)
	}
	stampFrames()
	var win *mygo.Window
	var app *window.App
	bringFront := func() { bringWindowFront(win) }
	ensureWindow := func() { ensureWindowVisible(win) }
	// [CONCURRENCY] queue window creation before MyGo can queue a second launch.
	mygo.App.WhenReady(func() {
		win = newWindow(app)
		app.TrackResize(win)
		installWindowLifecycle(win, app.FlushDrafts, bringFront)
		app.Start()
		if session != "" {
			win.Update(func() { app.OpenSession(session) })
		}
		mygo.App.OnSecondInstance(func(args []string, _ string) {
			if id := requestedSession(args); id != "" {
				win.Update(func() { app.OpenSession(id) })
			}
			bringFront()
		})
	})
	conn := cli.ConnectConfig(home, "")
	if !firstWindow(conn) {
		return nil
	}
	cfg := desktopConfig(home, conn, &win, &app, ensureWindow)
	app = window.New(cfg)
	// Run does not return when the system ends the person's session.
	mygo.App.OnQuit(app.Close)
	return mygo.App.Run()
}

func desktopConfig(home string, conn client.ConnectConfig, win **mygo.Window, app **window.App, show func()) window.Config {
	reveal := func(path string) { mygo.Shell.ShowItemInFolder(path) }
	cfg := window.Config{
		Home:       home,
		SetRunning: prepareDockMotion(),
		Post:       func(fn func()) { (*win).Update(fn) },
		SetMinSize: func(width, height int) { (*win).SetMinimumSize(width, height) },
		ShowWindow: show,
		PickFolder: func(from string) (string, bool) { return pickFolder(*win, from) },
		PickFiles:  func(from string) []string { return pickFiles(*win, from) },
		Preview:    preview,
		PrefsPath:  filepath.Join(local.DirsOf(home).Data, prefsFile),
		OpenPath: func(path string) {
			openPath(home, path, func(msg string) { reportWindowProblem(*win, *app, msg) }, func() { (*win).Update(func() { reveal(path) }) })
		},
		Reveal:   reveal,
		SaveFile: func(name string, data []byte) { saveFile(*win, *app, home, name, data) },
	}
	daemon, err := client.Connect(context.Background(), conn)
	if err != nil {
		cfg.StartProblem = "The Daemon did not start: " + err.Error()
		daemon = client.ConnectLazy(conn)
	}
	cfg.Backend = window.NewRemote(daemon)
	return cfg
}

func newWindow(app *window.App) *mygo.Window {
	least, low := app.MinSize()
	return mygo.NewWindow(mygo.WindowOptions{
		Title: "Gotato", Width: windowWidth, Height: windowHeight,
		MinWidth: least, MinHeight: low,
		TitleBarStyle: mygo.TitleBarHiddenInset,
		Content: ui.View(func() {
			app.View()
			mygo.App.SetMenu(mygo.NewMenu(app.MenuBar()))
		}),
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
// the dialog closes and reports write failures in the window banner.
func saveFile(win *mygo.Window, app *window.App, home, name string, data []byte) {
	to, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent: win, Title: "Export the conversation", DefaultPath: filepath.Join(home, "Documents", name), CreateDirectories: true,
	})
	if err != nil || to == "" {
		return
	}
	if err := os.WriteFile(to, data, exportMode); err != nil {
		reportWindowProblem(win, app, "Could not export conversation: "+err.Error())
	}
}

// openPath opens a file or a folder in the app the system picks for it, and
// reveals one that no app opens. The key file is made, empty, when it is missing,
// so the person can write the key in it. problem is told what could not be done.
func openPath(home, path string, problem func(msg string), reveal func()) {
	if key := filepath.Join(local.DirsOf(home).Global, keyFile); path == key {
		if _, err := os.Stat(key); errors.Is(err, os.ErrNotExist) {
			if err := os.MkdirAll(filepath.Dir(key), keyDirMode); err != nil {
				problem("Could not create key directory: " + err.Error())
				return
			}
			if f, err := os.OpenFile(key, os.O_CREATE|os.O_WRONLY, keyFileMode); err == nil {
				_ = f.Close()
			} else {
				problem("Could not create key file: " + err.Error())
				return
			}
		}
	}
	start(func(err error) {
		problem("Could not open " + filepath.Base(path) + ": " + err.Error())
		reveal()
	}, "open", path)
}

// start runs a command, and gives failed why it did not launch or did not exit
// well, from another goroutine when it exits.
func start(failed func(err error), name string, args ...string) {
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		failed(err)
		return
	}
	go func() {
		if err := cmd.Wait(); err != nil {
			failed(err)
		}
	}()
}

func reportWindowProblem(win *mygo.Window, app *window.App, msg string) {
	if win != nil && app != nil {
		win.Update(func() { app.ShowProblem(msg) })
	}
}
