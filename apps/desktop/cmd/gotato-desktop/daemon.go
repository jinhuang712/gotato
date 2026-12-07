package main

import (
	"fmt"
	"os"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/local"
)

// runDaemon serves the harness on the Daemon's socket until a signal, a
// shutdown request, or the end of its last lease.
func runDaemon() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("find the home directory: %w", err)
	}
	dirs := local.DirsOf(home)
	if dir := os.Getenv(client.EnvRunDir); dir != "" {
		dirs.Run = dir
	}
	// The shell can take seconds to answer, and the Daemon must not: the
	// PATH is in place long before an Agent runs its first command.
	go adoptLoginPath()
	return local.ServeDaemon(dirs, os.Stderr)
}
