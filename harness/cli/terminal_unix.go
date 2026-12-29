//go:build unix

package cli

import (
	"io"
	"os"
	"os/signal"
	"syscall"

	"golang.org/x/sys/unix"
)

// temporaryStopSignals are the extra termination signals trapped for --temporary
// runs so in-process harnesses clean up child processes and temp sockets.
// Inherited ignored SIGHUP (e.g. under nohup) is preserved.
func temporaryStopSignals() []os.Signal {
	if signal.Ignored(syscall.SIGHUP) {
		return []os.Signal{syscall.SIGTERM}
	}
	return []os.Signal{syscall.SIGTERM, syscall.SIGHUP}
}

// terminal reports whether w is an interactive terminal wide enough for the mark.
func terminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	raw, err := f.SyscallConn()
	if err != nil {
		return false
	}
	var tty bool
	_ = raw.Control(func(fd uintptr) {
		size, err := unix.IoctlGetWinsize(int(fd), unix.TIOCGWINSZ)
		tty = err == nil && size.Col > markWidth && size.Row >= markRows
	})
	return tty
}
