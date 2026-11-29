// Command gotato-desktop is the desktop app: one native window with the
// list of conversations and the conversation that is open.
package main

import (
	"log"
	"os"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/window"
)

const (
	// windowWidth and windowHeight are the size the window opens at, and
	// windowMinWidth and windowMinHeight the smallest it gets, in points.
	windowWidth     = 1180
	windowHeight    = 780
	windowMinWidth  = 640
	windowMinHeight = 480
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run opens the window and returns when the app quits.
func run() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	var win *mygo.Window
	app := window.New(window.Config{Post: func(fn func()) { win.Update(fn) }, Home: home})
	mygo.App.WhenReady(func() {
		win = mygo.NewWindow(mygo.WindowOptions{
			Title: "Gotato", Width: windowWidth, Height: windowHeight,
			MinWidth: windowMinWidth, MinHeight: windowMinHeight,
			TitleBarStyle: mygo.TitleBarHiddenInset,
			Content:       ui.View(app.View),
		})
	})
	return mygo.App.Run()
}
