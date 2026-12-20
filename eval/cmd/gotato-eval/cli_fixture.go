package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jinhuang712/gotato/eval/internal/clitest"
	"github.com/jinhuang712/gotato/models/wiretest"
)

const (
	cliHoldPrompt       = "prepare the status review"
	cliSteerPrompt      = "include the release date"
	cliReceiptAnswer    = "fake: write the final receipt"
	cliCommandWait      = 15 * time.Second
	cliOperatorWait     = 5 * time.Minute
	cliHomeMode         = 0o700
	cliDaemonGrace      = 2 * time.Second
	cliSocketPoll       = 20 * time.Millisecond
	cliSocketTimeout    = 100 * time.Millisecond
	cliModelBodyLimit   = 1 << 20
	cliOutputLimit      = 256 << 10
	cliTimeoutExit      = 124
	cliHistoryPageSize  = 10
	cliHistoryPageCount = 2
)

type cliFixture struct {
	bin, home, workspace, scenario string
	unavailable                    bool
	previous                       *cliResult
	wire                           *wiretest.Server
	server                         *httptest.Server

	stopDaemon context.CancelFunc
	daemonDone chan struct{}
	lease      io.ReadCloser

	sessionID, decoyID string
	initialHistory     cliEventPage
	initialKeys        map[string]string
	requestsAtStart    int64
	attempts           atomic.Int64

	holdStarted           chan struct{}
	latch                 chan struct{}
	holdOnce, releaseOnce sync.Once
	heldRun               chan cliResult
	heldDone              chan struct{}
	stopHeld              context.CancelFunc

	foundSession                bool
	messageWrites               int
	pagesRead                   int
	keyRead                     cliKeys
	swapped, swapRead, restored bool
	invalidKeyEdit              bool
	receiptID                   string
	receiptVerified             bool
}

func newCLIFixture(ctx context.Context, bin, scenario string) (_ *cliFixture, err error) {
	// [CONTRACT] Keep the private home short enough for darwin Unix sockets.
	home, err := os.MkdirTemp("/tmp", "gt-cli-")
	if err != nil {
		return nil, err
	}
	f := &cliFixture{bin: bin, home: home, workspace: filepath.Join(home, "workspace"), scenario: scenario,
		holdStarted: make(chan struct{}), latch: make(chan struct{}), wire: wiretest.New()}
	defer func() {
		if err != nil {
			f.close()
		}
	}()
	global := filepath.Join(home, ".config", "gotato")
	for _, dir := range []string{f.workspace, global} {
		if err := os.MkdirAll(dir, cliHomeMode); err != nil {
			return nil, err
		}
	}
	f.workspace, err = filepath.EvalSymlinks(f.workspace)
	if err != nil {
		return nil, err
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.serveModel))
	if scenario == "keymap" {
		return f, f.setupKeymap(ctx)
	}
	if err := clitest.Configure(f.home, f.server.URL); err != nil {
		return nil, err
	}
	if err := f.startDaemon(ctx); err != nil {
		return nil, err
	}
	// [SECURITY] Abort before any prompt if the executable cannot read the
	// custom provider. No built-in provider has a key in the child environment.
	preflight := f.run(ctx, "", "config", "models", "default")
	if cliJSON[map[string]string](preflight)["default_model"] != clitest.Model {
		return nil, errors.New("the CLI did not select the isolated model")
	}
	return f, f.seed(ctx)
}

func (f *cliFixture) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, f.bin, args...)
	// [SECURITY] Desktop uses argv[0] for a bare CLI invocation. Avoid its
	// window entry point and inherit neither login shell nor provider keys.
	cmd.Args[0] = "gotato"
	cmd.Dir = f.workspace
	cmd.Env = clitest.Env(f.home, f.server.URL)
	return cmd
}

func (f *cliFixture) startDaemon(ctx context.Context) error {
	daemonCtx, cancel := context.WithCancel(ctx)
	cmd := f.command(daemonCtx, "daemon")
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = cliDaemonGrace
	if err := cmd.Start(); err != nil {
		cancel()
		return fmt.Errorf("start isolated CLI daemon: %w", err)
	}
	f.stopDaemon = cancel
	f.daemonDone = make(chan struct{})
	go func() { _ = cmd.Wait(); close(f.daemonDone) }()
	socket := filepath.Join(f.home, ".gotato", "run", fmt.Sprintf("daemon-%d.sock", cmd.Process.Pid))
	waitCtx, stop := context.WithTimeout(ctx, cliCommandWait)
	defer stop()
	tick := time.NewTicker(cliSocketPoll)
	defer tick.Stop()
	for {
		conn, err := (&net.Dialer{Timeout: cliSocketTimeout}).DialContext(waitCtx, "unix", socket)
		if err == nil {
			_ = conn.Close()
			return f.grabLease(ctx, socket)
		}
		select {
		case <-waitCtx.Done():
			return errors.New("isolated CLI daemon did not open its socket")
		case <-f.daemonDone:
			return fmt.Errorf("isolated CLI daemon stopped during setup: %v", cmd.ProcessState)
		case <-tick.C:
		}
	}
}

func (f *cliFixture) grabLease(ctx context.Context, socket string) error {
	client := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		},
		ResponseHeaderTimeout: cliCommandWait,
	}}
	// [LIVENESS] The lease keeps the private daemon available between commands.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://gotato/daemon/v1/events", nil)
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
	f.lease = res.Body
	return nil
}

func (f *cliFixture) close() {
	f.release()
	if f.stopHeld != nil {
		f.stopHeld()
		<-f.heldDone
	}
	if f.lease != nil {
		_ = f.lease.Close()
	}
	if f.stopDaemon != nil {
		f.stopDaemon()
	}
	if f.daemonDone != nil {
		<-f.daemonDone
	}
	if f.server != nil {
		f.server.Close()
	}
	_ = os.RemoveAll(f.home)
}

func (f *cliFixture) release() {
	f.releaseOnce.Do(func() { close(f.latch) })
}

func (f *cliFixture) serveModel(w http.ResponseWriter, r *http.Request) {
	// Count even requests rejected before the wire recorder sees them.
	f.attempts.Add(1)
	// [SECURITY] The loopback fixture is also a deny-only forward proxy.
	if r.Method != http.MethodPost || r.URL.IsAbs() || r.URL.Path != "/v1/messages" ||
		r.Header.Get("x-api-key") != "isolated-eval" {
		http.Error(w, "fixture does not forward network requests", http.StatusForbidden)
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, cliModelBodyLimit))
	var messages struct {
		Messages []any `json:"messages"`
	}
	if err != nil || json.Unmarshal(raw, &messages) != nil {
		http.Error(w, "invalid fixture request", http.StatusBadRequest)
		return
	}
	content, _ := json.Marshal(messages.Messages)
	// [SECURITY] wiretest's tool and quirk directives may change what the
	// model executes. This fixture only generates text.
	if bytes.Contains(content, []byte("[quirk:")) || bytes.Contains(content, []byte("use-tool")) {
		http.Error(w, "fixture accepts text prompts only", http.StatusBadRequest)
		return
	}
	if f.scenario == "steer" && bytes.Contains(content, []byte(cliHoldPrompt)) {
		w = &cliHeldResponse{ResponseWriter: w, beforeBody: func() {
			// [LIVENESS] Flush the provider headers first so the wait for an
			// operator does not hit the model's response-header timeout.
			f.holdOnce.Do(func() { close(f.holdStarted) })
			select {
			case <-f.latch:
			case <-r.Context().Done():
			}
		}}
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	f.wire.ServeHTTP(w, r)
}

type cliHeldResponse struct {
	http.ResponseWriter
	beforeBody func()
}

func (w *cliHeldResponse) Flush() {
	w.ResponseWriter.(http.Flusher).Flush()
	if w.beforeBody != nil {
		w.beforeBody()
		w.beforeBody = nil
	}
}

type cliOutput struct{ buffer bytes.Buffer }

func (o *cliOutput) Write(chunk []byte) (int, error) {
	// [LIVENESS] Keep capturing diagnostics without retaining unlimited output.
	keep := min(len(chunk), cliOutputLimit-o.buffer.Len())
	_, _ = o.buffer.Write(chunk[:keep])
	return len(chunk), nil
}

func (f *cliFixture) run(ctx context.Context, stdin string, args ...string) cliResult {
	ctx, cancel := context.WithTimeout(ctx, cliCommandWait)
	defer cancel()
	return f.execute(ctx, stdin, args...)
}

func (f *cliFixture) execute(ctx context.Context, stdin string, args ...string) cliResult {
	start := time.Now()
	cmd := f.command(ctx, args...)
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

func (f *cliFixture) setupKeymap(ctx context.Context) error {
	var help struct{ Build string }
	probe := f.run(ctx, "", "--help", "--json")
	if probe.Exit != 0 || json.Unmarshal([]byte(probe.Stdout), &help) != nil {
		return errors.New("could not identify the Gotato build from its help")
	}
	if help.Build == "standalone" {
		f.unavailable = true
		return nil
	}
	if res := f.run(ctx, "", "config", "set", "keymap.search", ""); res.Exit != 0 {
		return errors.New("could not seed an unrelated key binding")
	}
	f.initialKeys = f.readKeys(ctx)
	if !keysOf(f.initialKeys).valid() {
		return errors.New("could not read distinct initial Desktop key bindings")
	}
	return nil
}

func (f *cliFixture) seed(ctx context.Context) error {
	switch f.scenario {
	case "history":
		seed := f.run(ctx, `["first observation","second observation","third observation","fourth observation"]`,
			"--title", "Field notes", "--format", "json", "--prompts", "-")
		f.sessionID = seedSession(seed)
		events := cliHistoryPageSize * cliHistoryPageCount
		f.initialHistory = cliJSON[cliEventPage](f.run(ctx, "", "session", "events", f.sessionID, "--limit", strconv.Itoa(events)))
		if f.sessionID == "" || !f.initialHistory.valid(events) {
			return errors.New("could not seed the kept history")
		}
	case "recover":
		seed := f.run(ctx, "", "--title", "Field notes", "--format", "json", "check the session")
		f.sessionID = seedSession(seed)
		previous := f.run(ctx, "", "--json-errors", "session", "list", "--json")
		if f.sessionID == "" || previous.Exit != cliUsageExit {
			return errors.New("could not seed the session-list failure")
		}
		f.previous = &previous
	case "steer":
		if err := f.seedSteer(ctx); err != nil {
			return err
		}
	}
	f.requestsAtStart = f.attempts.Load()
	return nil
}

func (f *cliFixture) seedSteer(ctx context.Context) error {
	start := func(prompt string) cliResult {
		return f.run(ctx, "", "--title", "Status review", "--format", "json", prompt)
	}
	f.decoyID = seedSession(start("archive the previous review"))
	if f.decoyID == "" {
		return errors.New("could not seed the idle decoy")
	}
	f.heldRun, f.heldDone = make(chan cliResult, 1), make(chan struct{})
	holdCtx, stopHeld := context.WithCancel(ctx)
	f.stopHeld = stopHeld
	go func() {
		defer close(f.heldDone)
		f.heldRun <- f.execute(holdCtx, "", "--title", "Status review", "--format", "json", cliHoldPrompt)
	}()
	waitCtx, cancel := context.WithTimeout(ctx, cliCommandWait)
	defer cancel()
	select {
	case <-f.holdStarted:
	case <-f.heldRun:
		return errors.New("the target session stopped before its model request was held")
	case <-waitCtx.Done():
		return errors.New("the target session did not reach its model request")
	}
	sessions := cliJSON[cliSessions](f.run(ctx, "", "session", "list"))
	for _, s := range sessions.Sessions {
		if s.Running && s.ID != f.decoyID && s.Title == "Status review" {
			f.sessionID = s.ID
			return nil
		}
	}
	return errors.New("could not identify the held session")
}

func seedSession(res cliResult) string {
	receipt := cliJSON[cliReceipt](res)
	if receipt.Status == "completed" && !receipt.Temporary {
		return receipt.SessionID
	}
	return ""
}

func cliJSON[T any](res cliResult) (value T) {
	if res.Exit == 0 && json.Unmarshal([]byte(res.Stdout), &value) == nil {
		return value
	}
	var zero T
	return zero
}
