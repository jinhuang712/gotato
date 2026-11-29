// Command gotato-desktop is the desktop app. With no argument it opens the
// native window, a Client that finds the Daemon or starts it. With the
// argument "daemon" it runs the Daemon, the background process that owns
// every Session and goes on when the window closes.
package main

import (
	"fmt"
	"os"
)

func main() {
	run := runWindow
	if len(os.Args) > 1 && os.Args[1] == "daemon" {
		run = runDaemon
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "gotato-desktop:", err)
		os.Exit(1)
	}
}
