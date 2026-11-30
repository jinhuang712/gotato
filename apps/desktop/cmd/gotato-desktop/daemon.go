package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/jinhuang712/gotato/apps/desktop/client"
	"github.com/jinhuang712/gotato/apps/desktop/harness/daemon"
	"github.com/jinhuang712/gotato/apps/desktop/harness/local"
)

// versionBytes is how many bytes of the program's hash name its version.
const versionBytes = 6

// version names this build of the program: the start of the hash of its
// own file. A window therefore reattaches only to a Daemon of its own
// build, and starts a new Daemon after an upgrade.
func version() string {
	path, err := os.Executable()
	if err != nil {
		return "unknown"
	}
	file, err := os.Open(path)
	if err != nil {
		return "unknown"
	}
	defer func() { _ = file.Close() }()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "unknown"
	}
	return hex.EncodeToString(hash.Sum(nil)[:versionBytes])
}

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
	// A missing key is no reason to stop: the Daemon serves everything but a
	// Prompt, the window says what is missing, and the key file is read again
	// for each Prompt.
	harness, err := local.New(local.Config{
		DataDir: dirs.Data, GlobalDir: dirs.Global, Version: version(),
		Socket: daemon.SocketPath(dirs.Run, os.Getpid()),
	})
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	served := daemon.Serve(ctx, daemon.Config{Harness: harness.Harness, RunDir: dirs.Run, Log: os.Stderr})
	return errors.Join(served, harness.Close(context.WithoutCancel(ctx)))
}
