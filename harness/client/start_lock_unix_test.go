//go:build unix

package client

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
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
	lock, err := acquireStartLock(ctx, filepath.Join(dir, "run"))
	if !errors.Is(err, context.Canceled) {
		lock.release()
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

// TestHelperConnectSubprocess runs Connect in an isolated subprocess and exits
// immediately via os.Exit, mirroring standalone CLI cancellation behavior.
func TestHelperConnectSubprocess(t *testing.T) {
	if os.Getenv("GOTATO_TEST_CONNECT_SUBPROC") == "" {
		t.Skip("helper subprocess")
	}
	timeout, err := time.ParseDuration(os.Getenv("GOTATO_TEST_CONNECT_TIMEOUT"))
	if err != nil {
		t.Fatalf("parse timeout: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	_, err = Connect(ctx, ConnectConfig{
		RunDir:     os.Getenv("GOTATO_TEST_CONNECT_RUNDIR"),
		Version:    func() string { return helperVersion },
		Executable: os.Getenv("GOTATO_TEST_CONNECT_EXEC"),
		LogFile:    os.Getenv("GOTATO_TEST_CONNECT_LOG"),
	})
	if err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func TestStartCancellationAcrossProcessesDoesNotDuplicate(t *testing.T) {
	bin := buildHelper(t)
	dir := shortDir(t)
	runDir := filepath.Join(dir, "run")
	logFile := filepath.Join(dir, "daemon.log")

	slow := filepath.Join(dir, "slow-daemon.sh")
	script := "#!/bin/sh\nsleep 0.4\nexec \"" + bin + "\" \"$@\"\n"
	if err := os.WriteFile(slow, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	// Process 1 launches the slow daemon, cancels at 120ms, and calls os.Exit(1),
	// immediately releasing its flock while the detached daemon continues starting.
	p1 := exec.Command(os.Args[0], "-test.run=^TestHelperConnectSubprocess$")
	p1.Env = append(os.Environ(),
		"GOTATO_TEST_CONNECT_SUBPROC=1",
		"GOTATO_TEST_CONNECT_TIMEOUT=120ms",
		"GOTATO_TEST_CONNECT_RUNDIR="+runDir,
		"GOTATO_TEST_CONNECT_EXEC="+slow,
		"GOTATO_TEST_CONNECT_LOG="+logFile,
	)
	if err := p1.Run(); err == nil {
		t.Fatal("first subprocess unexpectedly succeeded before daemon ready")
	}

	// Read the exact PID Process 1 recorded in start.lock before Process 2 runs.
	rawLock, err := os.ReadFile(filepath.Join(runDir, startLockFile))
	if err != nil {
		t.Fatalf("read start.lock after p1: %v", err)
	}
	origLine, _, _ := strings.Cut(string(rawLock), "\n")
	origPID, err := strconv.Atoi(strings.TrimSpace(origLine))
	if err != nil || origPID <= 0 {
		t.Fatalf("invalid recorded PID %q in start.lock", string(rawLock))
	}

	// Process 2 (an independent OS process) connects immediately after Process 1
	// exited; it must wait for the recorded PID instead of spawning a second daemon.
	p2 := exec.Command(os.Args[0], "-test.run=^TestHelperConnectSubprocess$")
	p2.Env = append(os.Environ(),
		"GOTATO_TEST_CONNECT_SUBPROC=1",
		"GOTATO_TEST_CONNECT_TIMEOUT=5s",
		"GOTATO_TEST_CONNECT_RUNDIR="+runDir,
		"GOTATO_TEST_CONNECT_EXEC="+bin,
		"GOTATO_TEST_CONNECT_LOG="+logFile,
	)
	if out, err := p2.CombinedOutput(); err != nil {
		t.Fatalf("second subprocess failed: %v\n%s", err, out)
	}

	live := contract.Sockets(runDir)
	for _, s := range live {
		stopHelper(t, s)
	}
	if len(live) != 1 {
		t.Fatalf("independent subprocesses spawned %d daemons (%v), want 1", len(live), live)
	}
	if gotPID := contract.SocketPID(live[0]); gotPID != origPID {
		t.Fatalf("adopted daemon PID = %d, want original PID %d", gotPID, origPID)
	}
	if !New(Config{Socket: live[0]}).Healthy(context.Background()) {
		t.Fatalf("single daemon %s is not healthy", live[0])
	}
}

func TestPendingStartPastTimeoutDoesNotSpawnDuplicate(t *testing.T) {
	bin := buildHelper(t)
	dir := shortDir(t)
	runDir := filepath.Join(dir, "run")
	if err := os.MkdirAll(runDir, contract.RunDirMode); err != nil {
		t.Fatal(err)
	}
	// Simulate a live child recorded 11s ago (> startTimeout) that has not bound its socket yet.
	sleeper := exec.Command("sleep", "10")
	if err := sleeper.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = sleeper.Process.Kill()
		_ = sleeper.Wait()
	})
	lockPath := filepath.Join(runDir, startLockFile)
	if err := os.WriteFile(lockPath, []byte(strconv.Itoa(sleeper.Process.Pid)+"\n"+helperVersion+"\n"), logFileMode); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-(startTimeout + time.Second))
	if err := os.Chtimes(lockPath, past, past); err != nil {
		t.Fatal(err)
	}

	// Connect must return a bounded error without spawning a second Daemon.
	_, err := Connect(context.Background(), ConnectConfig{
		RunDir: runDir, Version: func() string { return helperVersion }, Executable: bin, LogFile: filepath.Join(dir, "log"),
	})
	if err == nil || !strings.Contains(err.Error(), "still starting") {
		t.Fatalf("Connect err = %v, want bounded 'still starting' error", err)
	}
	if live := contract.Sockets(runDir); len(live) != 0 {
		for _, s := range live {
			stopHelper(t, s)
		}
		t.Fatalf("spawned duplicate daemons %v while recorded PID was still alive", live)
	}

	// If caller cancels during a live pending start, Connect returns cancel error and spawns nothing.
	fresh := time.Now()
	if err := os.Chtimes(lockPath, fresh, fresh); err != nil {
		t.Fatal(err)
	}
	cancelCtx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	_, err = Connect(cancelCtx, ConnectConfig{
		RunDir: runDir, Version: func() string { return helperVersion }, Executable: bin, LogFile: filepath.Join(dir, "log"),
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("canceled Connect err = %v, want context.DeadlineExceeded", err)
	}
	if live := contract.Sockets(runDir); len(live) != 0 {
		for _, s := range live {
			stopHelper(t, s)
		}
		t.Fatalf("spawned duplicate daemons %v after caller cancel", live)
	}
}
