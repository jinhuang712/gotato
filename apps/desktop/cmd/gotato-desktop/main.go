// Command gotato-desktop starts the native window. The bundled gotato
// command uses the same executable, client protocol and Daemon.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/jinhuang712/gotato/harness/cli"
	"github.com/jinhuang712/gotato/harness/cmd/mcp"
)

func main() {
	args := os.Args[1:]
	session := requestedSession(args)
	if session != "" || (len(args) == 0 && filepath.Base(os.Args[0]) != "gotato") {
		if err := runWindow(session); err != nil {
			fmt.Fprintln(os.Stderr, "gotato-desktop:", err)
			os.Exit(1)
		}
		return
	}
	if len(args) == 1 && args[0] == "daemon" {
		go adoptLoginPath()
	}
	os.Exit(desktopCommand().Execute(args, os.Stdin, os.Stdout, os.Stderr))
}

func desktopCommand() cli.Command {
	return cli.Command{
		Preferences: preferences, PreferenceHelp: preferenceHelp(), OpenDesktop: openDesktop,
		NewToolProvider: mcp.NewToolProvider,
	}
}
