//go:build darwin

package main

import "github.com/egoist/mygo"

// installWindowLifecycle keeps Gotato alive in the macOS Dock when the person
// closes the last window (Cmd+W or the red close button), and restores the
// window when the Dock icon is clicked or the app is re-activated. Quitting
// (Cmd+Q, Quit, or OS session end) closes the window and exits normally.
func installWindowLifecycle(win *mygo.Window, beforeHide, show func()) {
	mygo.App.OnWindowAllClosed(func() {})
	win.OnClose(func(e *mygo.CloseEvent) {
		if e.Quitting {
			return
		}
		e.PreventDefault()
		if beforeHide != nil {
			beforeHide()
		}
		win.Hide()
	})
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows {
			show()
		}
	})
}
