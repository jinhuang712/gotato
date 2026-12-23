package contract

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The run directory is where a Daemon and its Clients on one machine meet: each
// Daemon that runs has its socket in it, named after its process.

// EnvRunDir is the environment variable that tells a Daemon the run directory
// of the Client that starts it.
const EnvRunDir = "GOTATO_RUN_DIR"

// RunDirMode keeps the sockets to their user.
const RunDirMode = 0o700

// SocketPath is the path of the socket of the Daemon with pid in runDir.
func SocketPath(runDir string, pid int) string { return socketNamed(runDir, strconv.Itoa(pid)) }

// socketNamed is SocketPath for a pid, or for "*", which gives the pattern of
// them all.
func socketNamed(runDir, pid string) string {
	return filepath.Join(runDir, socketPrefix+pid+socketSuffix)
}

const (
	socketPrefix = "daemon-"
	socketSuffix = ".sock"
)

// SocketPID is the pid that the path of a socket names, or 0.
func SocketPID(socket string) int {
	name := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(socket), socketPrefix), socketSuffix)
	pid, err := strconv.Atoi(name)
	if err != nil {
		return 0
	}
	return pid
}

// Sockets are the sockets in runDir, newest first. That of a Daemon that was
// killed is among them, until another Daemon starts there.
func Sockets(runDir string) []string {
	// The pattern is well formed, so there is no error to report.
	paths, _ := filepath.Glob(socketNamed(runDir, "*"))
	made := make(map[string]time.Time, len(paths))
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil {
			made[path] = info.ModTime()
		}
	}
	paths = slices.DeleteFunc(paths, func(path string) bool { return made[path].IsZero() })
	slices.SortStableFunc(paths, func(a, b string) int { return made[b].Compare(made[a]) })
	return paths
}
