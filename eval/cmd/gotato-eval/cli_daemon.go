package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/eval/internal/clitest"
)

const (
	cliHomeMode      = 0o700
	cliDaemonGrace   = 2 * time.Second
	cliSocketPoll    = 20 * time.Millisecond
	cliSocketTimeout = 100 * time.Millisecond
	cliOutputLimit   = 256 << 10
	cliTimeoutExit   = 124
)

// cliDaemon is the executable under test in a private home: the daemon that
// serves it there, and the commands run against that daemon.
type cliDaemon struct {
	bin, home, workspace string
	// modelURL is the only server the commands may reach.
	modelURL string

	cancel context.CancelFunc
	exited chan struct{}
	lease  io.ReadCloser
}

// makeHome makes the private home and the workspace in it.
func (d *cliDaemon) makeHome() (err error) {
	// [CONTRACT] Keep the private home short enough for darwin Unix sockets.
	if d.home, err = os.MkdirTemp("/tmp", "gt-cli-"); err != nil {
		return err
	}
	workspace := filepath.Join(d.home, "workspace")
	global := filepath.Join(d.home, ".config", "gotato")
	for _, dir := range []string{workspace, global} {
		if err := os.MkdirAll(dir, cliHomeMode); err != nil {
			return err
		}
	}
	d.workspace, err = filepath.EvalSymlinks(workspace)
	return err
}

func (d *cliDaemon) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, d.bin, args...)
	// [SECURITY] Desktop uses argv[0] for a bare CLI invocation. Avoid its
	// window entry point and inherit neither login shell nor provider keys.
	cmd.Args[0] = "gotato"
	cmd.Dir = d.workspace
	cmd.Env = clitest.Env(d.home, d.modelURL)
	return cmd
}

func (d *cliDaemon) start(ctx context.Context) error {
	daemonCtx, cancel := context.WithCancel(ctx)
	cmd := d.command(daemonCtx, "daemon")
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = cliDaemonGrace
	if err := cmd.Start(); err != nil {
		cancel()
		return fmt.Errorf("start isolated CLI daemon: %w", err)
	}
	d.cancel = cancel
	d.exited = make(chan struct{})
	go func() { _ = cmd.Wait(); close(d.exited) }()
	socket := filepath.Join(d.home, ".gotato", "run", fmt.Sprintf("daemon-%d.sock", cmd.Process.Pid))
	waitCtx, stop := context.WithTimeout(ctx, cliCommandWait)
	defer stop()
	tick := time.NewTicker(cliSocketPoll)
	defer tick.Stop()
	for {
		conn, err := (&net.Dialer{Timeout: cliSocketTimeout}).DialContext(waitCtx, "unix", socket)
		if err == nil {
			_ = conn.Close()
			return d.grabLease(ctx, socket)
		}
		select {
		case <-waitCtx.Done():
			return errors.New("isolated CLI daemon did not open its socket")
		case <-d.exited:
			return fmt.Errorf("isolated CLI daemon stopped during setup: %v", cmd.ProcessState)
		case <-tick.C:
		}
	}
}

func (d *cliDaemon) grabLease(ctx context.Context, socket string) error {
	client := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		},
		ResponseHeaderTimeout: cliCommandWait,
	}}
	// [LIVENESS] The lease keeps the private daemon available between commands.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://gotato/daemon/v1/events", http.NoBody)
	if err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("open isolated CLI daemon lease: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		_ = res.Body.Close()
		return fmt.Errorf("isolated CLI daemon lease returned HTTP %d", res.StatusCode)
	}
	d.lease = res.Body
	return nil
}

// stop ends the daemon, if it was started, and waits until it has exited.
func (d *cliDaemon) stop() {
	if d.lease != nil {
		_ = d.lease.Close()
	}
	if d.cancel != nil {
		d.cancel()
	}
	if d.exited != nil {
		<-d.exited
	}
}

type cliOutput struct{ buffer bytes.Buffer }

func (o *cliOutput) Write(chunk []byte) (int, error) {
	// [LIVENESS] Keep capturing diagnostics without retaining unlimited output.
	keep := min(len(chunk), cliOutputLimit-o.buffer.Len())
	_, _ = o.buffer.Write(chunk[:keep])
	return len(chunk), nil
}

// run executes a command under the time limit of one operator action.
func (d *cliDaemon) run(ctx context.Context, stdin string, args ...string) cliResult {
	ctx, cancel := context.WithTimeout(ctx, cliCommandWait)
	defer cancel()
	return d.execute(ctx, stdin, args...)
}

func (d *cliDaemon) execute(ctx context.Context, stdin string, args ...string) cliResult {
	start := time.Now()
	cmd := d.command(ctx, args...)
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr cliOutput
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	res := cliResult{Type: "result", Stdout: stdout.buffer.String(), Stderr: stderr.buffer.String(), LatencyMS: time.Since(start).Milliseconds()}
	switch {
	case ctx.Err() == context.DeadlineExceeded:
		res.Exit, res.Stderr = cliTimeoutExit, "CLI command exceeded the fixture time limit"
	case err != nil && cmd.ProcessState != nil:
		res.Exit = cmd.ProcessState.ExitCode()
	case err != nil:
		res.Exit, res.Stderr = 1, "could not execute CLI command"
	}
	return res
}

// readKeys reads every key binding, as it stands now.
func (d *cliDaemon) readKeys(ctx context.Context) map[string]string {
	return cliJSON[map[string]string](d.run(ctx, "", "config", "get", "keymap"))
}

// hasAnswer reports whether the workspace's answer.txt holds exactly answer.
func (d *cliDaemon) hasAnswer(answer string) bool {
	data, err := os.ReadFile(filepath.Join(d.workspace, "answer.txt"))
	return err == nil && string(data) == answer
}
