package local

import (
	"path/filepath"

	"github.com/jinhuang712/gotato/harness/contract"
)

// Dirs are the directories a desk's Daemon and its Clients keep their files in.
type Dirs struct {
	// Data holds the Sessions and the output of background tasks.
	Data string
	// Global holds the person's configuration: the key file, the rules and
	// the skills of the Global layer.
	Global string
	// Run holds the Daemons' sockets.
	Run string
	// Logs holds the Daemon's log.
	Logs string
}

// DirsOf returns the directories under a home directory: the configuration
// in ~/.config/gotato, and everything the Daemon writes in ~/.gotato.
func DirsOf(home string) Dirs {
	data := filepath.Join(home, ".gotato")
	return Dirs{
		Data:   data,
		Global: filepath.Join(home, filepath.FromSlash(contract.HomeGlobalDir)),
		Run:    filepath.Join(data, "run"),
		Logs:   filepath.Join(data, contract.DataLogsDir),
	}
}
