// Command gotato-desktop is the desktop app: one native window with the
// conversation of one Session.
package main

import (
	"context"
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/gotato"

	"github.com/jinhuang712/gotato/apps/desktop/harness/provider"
	"github.com/jinhuang712/gotato/apps/desktop/window"
)

const (
	// windowWidth and windowHeight are the size the window opens at, in points.
	windowWidth  = 900
	windowHeight = 720
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run opens the window on a new Session and returns when the app quits.
func run() (err error) {
	cfg, err := provider.FromEnv()
	if err != nil {
		return err
	}
	m, err := provider.New(cfg)
	if err != nil {
		return err
	}
	ctx := context.Background()
	session, err := gotato.NewSession(ctx, gotato.WithModel(m))
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := session.Close(ctx); err == nil {
			err = closeErr
		}
	}()

	var win *mygo.Window
	chat := window.New(session, func(fn func()) { win.Update(fn) })
	mygo.App.WhenReady(func() {
		win = mygo.NewWindow(mygo.WindowOptions{Title: "Gotato", Width: windowWidth, Height: windowHeight, Content: ui.View(chat.View)})
	})
	return mygo.App.Run()
}
