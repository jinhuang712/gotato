// Command gotato-desktop is the desktop app. With no argument it opens the
// native window, a Client that finds the Daemon or starts it. With the
// argument "daemon" it runs the Daemon, the background process that owns
// every Session and goes on when the window closes. The same binary ships
// as gotato for command-line configuration without a window.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// command is what the program is asked to run.
type command string

// The commands of the program.
const (
	commandWindow command = "window"
	commandDaemon command = "daemon"
	commandConfig command = "config"
	commandHelp   command = "help"
)

// usage is what the program prints for an argument it does not know.
const usage = "usage: gotato-desktop          open the window\n" +
	"       gotato-desktop daemon   run the Daemon\n" +
	"       gotato config --help    manage settings and keyboard shortcuts\n"

// exitUsage is the status of a run refused for its arguments.
const exitUsage = 2

// errUnknownArgument refuses an argument the program does not know.
var errUnknownArgument = errors.New("unknown argument")

// commandOf is the command the arguments after the program's name ask for.
func commandOf(args []string) (command, error) {
	switch {
	case len(args) == 0:
		return commandWindow, nil
	case isHelp(args[0]):
		return commandHelp, nil
	case args[0] == string(commandConfig):
		return commandConfig, nil
	case args[0] == string(commandDaemon) && len(args) == 1:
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
	if filepath.Base(os.Args[0]) == "gotato" && (cmd == commandWindow || cmd == commandHelp) {
		fmt.Print(configHelp)
		return
	}
	switch cmd {
	case commandHelp:
		fmt.Print(usage)
	case commandConfig:
		home, homeErr := os.UserHomeDir()
		if homeErr != nil {
			err = homeErr
		} else {
			err = runConfig(context.Background(), home, os.Args[2:], os.Stdin, os.Stdout)
		}
	case commandDaemon:
		err = runDaemon()
	case commandWindow:
		err = runWindow()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, filepath.Base(os.Args[0])+":", err)
		if errors.Is(err, errConfigUsage) {
			fmt.Fprintln(os.Stderr, "See gotato config --help.")
			os.Exit(exitUsage)
		}
		os.Exit(1)
	}
}
