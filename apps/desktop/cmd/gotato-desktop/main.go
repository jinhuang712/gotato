// Command gotato-desktop is the desktop app. With no argument it opens the
// native window, a Client that finds the Daemon or starts it. With the
// argument "daemon" it runs the Daemon, the background process that owns
// every Session and goes on when the window closes.
package main

import (
	"errors"
	"fmt"
	"os"
)

// command is what the program is asked to run.
type command string

// The commands of the program.
const (
	commandWindow command = "window"
	commandDaemon command = "daemon"
)

// usage is what the program prints for an argument it does not know.
const usage = "usage: gotato-desktop          open the window\n" +
	"       gotato-desktop daemon   run the Daemon\n"

// exitUsage is the status of a run refused for its arguments.
const exitUsage = 2

// errUnknownArgument refuses an argument the program does not know.
var errUnknownArgument = errors.New("unknown argument")

// commandOf is the command the arguments after the program's name ask for.
func commandOf(args []string) (command, error) {
	switch {
	case len(args) == 0:
		return commandWindow, nil
	case args[0] == string(commandDaemon):
		return commandDaemon, nil
	default:
		return "", fmt.Errorf("%w: %s", errUnknownArgument, args[0])
	}
}

func main() {
	cmd, err := commandOf(os.Args[1:])
	if err != nil {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(exitUsage)
	}
	run := runWindow
	if cmd == commandDaemon {
		run = runDaemon
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "gotato-desktop:", err)
		os.Exit(1)
	}
}
