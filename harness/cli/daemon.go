package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/daemon"
	"github.com/jinhuang712/gotato/harness/local"
)

// daemonWord is the one argument that makes the command run the Daemon.
const daemonWord = "daemon"

// logFile is the name of the Daemon's log in the logs folder.
const logFile = "daemon.log"

const envProcs = "GOMAXPROCS"

// Small machines can stall unrelated streams while the Daemon writes a
// Session to disk. Four execution slots reduced that delay on a one-CPU host.
const leastProcs = 4

// raiseProcs is for the standalone Daemon only. Honor an explicit override.
func raiseProcs() {
	if chosen, err := strconv.Atoi(os.Getenv(envProcs)); err == nil && chosen > 0 {
		return
	}
	if runtime.GOMAXPROCS(0) < leastProcs {
		runtime.GOMAXPROCS(leastProcs)
	}
}

// isDaemon reports whether args ask for the Daemon: the word daemon alone.
func isDaemon(args []string) bool {
	return len(args) == 1 && args[0] == daemonWord
}

// runDaemon serves the harness on the Daemon's socket until a signal, a
// shutdown request, or the end of its last lease. A Client starts it as
// `<this program> daemon` when it finds none of this build, and names the
// folder of its socket in the environment.
func (cmd Command) runDaemon() error {
	raiseProcs()
	home, err := homeDir()
	if err != nil {
		return err
	}
	dirs := local.DirsOf(home)
	if dir := os.Getenv(contract.EnvRunDir); dir != "" {
		dirs.Run = dir
	}
	return local.ServeDaemon(dirs, cmd.toolProvider(dirs.Global), os.Stderr)
}

// homeDir is the person's home directory.
func homeDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find the home directory: %w", err)
	}
	return home, nil
}

// connect finds the Daemon of this build under the person's home directory, or
// starts this program as one, and returns a Client of it, which does so again
// when the Daemon goes during the command.
func connect(ctx context.Context) (*client.Client, error) {
	home, err := homeDir()
	if err != nil {
		return nil, err
	}
	return client.Connect(ctx, ConnectConfig(home, ""))
}

// ConnectConfig makes CLI and Desktop select the same versioned Daemon.
// An empty executable starts the current program when necessary.
func ConnectConfig(home, executable string) client.ConnectConfig {
	dirs := local.DirsOf(home)
	return client.ConnectConfig{
		RunDir: dirs.Run, Version: daemon.ExecutableVersion, Executable: executable, LogFile: filepath.Join(dirs.Logs, logFile),
	}
}
