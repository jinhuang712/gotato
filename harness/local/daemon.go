package local

import (
	"context"
	"errors"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/jinhuang712/gotato/harness"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/daemon"
)

// ServeDaemon runs the Daemon of a desk for the program that calls it: the
// harness of dirs, kept on disk, served on the Daemon's socket in dirs.Run
// until a signal, a shutdown request, or the end of its last lease. The
// Daemon's version names the build of the running program, tools is its
// Config.ToolProvider, and log receives a line when it starts and ends.
func ServeDaemon(dirs Dirs, tools harness.ToolProvider, log io.Writer) error {
	// A missing key is no reason to stop: the Daemon serves everything but a
	// Prompt, a Client says what is missing, and the key file is read again
	// for each Prompt.
	l, err := New(Config{
		DataDir: dirs.Data, GlobalDir: dirs.Global, Version: daemon.ExecutableVersion(),
		Socket:       contract.SocketPath(dirs.Run, os.Getpid()),
		Instance:     daemonInstance(),
		Peers:        func() []string { return daemon.Others(dirs.Run) },
		ToolProvider: tools,
	})
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	served := daemon.Serve(ctx, daemon.Config{Harness: l.Harness, RunDir: dirs.Run, Log: log})
	return errors.Join(served, l.Close(context.WithoutCancel(ctx)))
}

// daemonInstance names the Runner's Instance prefix after the binary serving
// the Daemon, so headless runs and Desktop Daemons stay distinguishable. Empty
// is the harness's own name.
func daemonInstance() string {
	if len(os.Args) == 0 {
		return ""
	}
	base := strings.TrimSuffix(filepath.Base(os.Args[0]), filepath.Ext(os.Args[0]))
	switch base {
	case "gotato-desktop":
		return "desktop"
	case "gotato":
		return "gotato"
	}
	return ""
}
