//go:build unix

package client

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

func TestConnectSerializesConcurrentColdStarts(t *testing.T) {
	bin := buildHelper(t)
	dir := shortDir(t)
	runDir := filepath.Join(dir, "run")
	logFile := filepath.Join(dir, "daemon.log")
	cfg := ConnectConfig{
		RunDir:     runDir,
		Version:    func() string { return helperVersion },
		Executable: bin,
		LogFile:    logFile,
	}

	const n = 5
	sockets := make([]string, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			c, err := Connect(context.Background(), cfg)
			if err != nil {
				errs[i] = err
				return
			}
			sockets[i] = c.daemon.current().socket
		})
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("Connect[%d]: %v", i, err)
		}
	}
	live := contract.Sockets(runDir)
	for _, s := range live {
		stopHelper(t, s)
	}
	if len(live) != 1 {
		t.Fatalf("concurrent cold starts spawned %d daemons (%v), want 1", len(live), live)
	}
	for i, s := range sockets {
		if s != live[0] {
			t.Fatalf("Connect[%d] got socket %q, want %q", i, s, live[0])
		}
	}
}

func TestAcquireStartLockHonorsPreCanceledContext(t *testing.T) {
	dir := shortDir(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	release, err := acquireStartLock(ctx, filepath.Join(dir, "run"))
	if !errors.Is(err, context.Canceled) {
		if release != nil {
			release()
		}
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestAcquireStartLockTimeoutIsDistinctFromDeadlineExceeded(t *testing.T) {
	dir := shortDir(t)
	runDir := filepath.Join(dir, "run")
	if err := os.MkdirAll(runDir, contract.RunDirMode); err != nil {
		t.Fatal(err)
	}
	lockPath := filepath.Join(runDir, startLockFile)
	held, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, logFileMode)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Close() }()
	if err := syscall.Flock(int(held.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = syscall.Flock(int(held.Fd()), syscall.LOCK_UN) }()

	_, err = acquireStartLockWithin(context.Background(), runDir, 80*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "timed out waiting for daemon start lock") {
		t.Fatalf("err = %v, want start lock timeout message", err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("start lock timeout wrapped context.DeadlineExceeded: %v", err)
	}
}

func TestStartCancellationDoesNotDuplicateOrKillAdoptedDaemon(t *testing.T) {
	bin := buildHelper(t)
	dir := shortDir(t)
	runDir := filepath.Join(dir, "run")
	logFile := filepath.Join(dir, "daemon.log")

	// Wrapper sleeps briefly before execing the real helper. When caller 1
	// cancels during startup, start.lock stays held until the shared Daemon is
	// healthy so caller 2 connects to it without spawning a duplicate.
	slow := filepath.Join(dir, "slow-daemon.sh")
	script := "#!/bin/sh\nsleep 0.3\nexec \"" + bin + "\" \"$@\"\n"
	if err := os.WriteFile(slow, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	cancelCtx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := Connect(cancelCtx, ConnectConfig{
		RunDir: runDir, Version: func() string { return helperVersion }, Executable: slow, LogFile: logFile,
	}); err == nil {
		t.Fatal("canceled slow Connect unexpectedly succeeded")
	}

	c, err := Connect(context.Background(), ConnectConfig{
		RunDir: runDir, Version: func() string { return helperVersion }, Executable: bin, LogFile: logFile,
	})
	if err != nil {
		t.Fatalf("second Connect: %v", err)
	}
	status, err := c.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	stopHelper(t, status.Socket)

	live := contract.Sockets(runDir)
	for _, s := range live {
		if s != status.Socket {
			stopHelper(t, s)
		}
	}
	if len(live) != 1 {
		t.Fatalf("live sockets after canceled slow start = %v, want 1", live)
	}

	// Verify an already-adopted Daemon survives when its launcher cancels.
	dir2 := shortDir(t)
	runDir2 := filepath.Join(dir2, "run")
	logFile2 := filepath.Join(dir2, "daemon.log")
	launchCtx, cancelLaunch := context.WithCancel(context.Background())
	defer cancelLaunch()
	launched := make(chan struct{})
	go func() {
		defer close(launched)
		_, _ = Connect(launchCtx, ConnectConfig{
			RunDir: runDir2, Version: func() string { return helperVersion }, Executable: bin, LogFile: logFile2,
		})
	}()
	var adopted string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if sock, ok := Find(context.Background(), runDir2, helperVersion); ok {
			adopted = sock
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if adopted == "" {
		t.Fatal("second client never discovered launched daemon")
	}
	stopHelper(t, adopted)
	cancelLaunch()
	<-launched
	time.Sleep(150 * time.Millisecond)
	if !New(Config{Socket: adopted}).Healthy(context.Background()) {
		t.Fatal("canceling launcher killed the Daemon already adopted by another client")
	}
}
