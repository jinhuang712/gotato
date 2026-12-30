package mcppool

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestFailedConnectBacksOffUntilCheck(t *testing.T) {
	stop := make(chan struct{})
	var dials atomic.Int32
	silent := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		// The notice that the first attempt was given up arrives after it, and is no dial.
		if body, _ := io.ReadAll(r.Body); !strings.Contains(string(body), "notifications/") {
			dials.Add(1)
		}
		<-stop
	}))
	defer func() {
		close(stop)
		silent.CloseClientConnections()
		silent.Close()
	}()

	dir := t.TempDir()
	writeServers(t, dir, map[string]any{"silent": map[string]any{"url": silent.URL}})
	p := newPool(t, dir)
	p.connect = 120 * time.Millisecond
	p.failBackoff = 10 * time.Second

	sets, release := admit(p)
	defer release()
	ts := named(t, sets, "silent")

	// First attempt fails after connect timeout.
	if _, err := ts.Tools(context.Background()); err == nil {
		t.Fatal("first Tools succeeded on silent server")
	}
	firstDials := dials.Load()

	// Second attempt is answered from the failure cache: it neither dials again
	// nor waits out the backoff.
	start := time.Now()
	if _, err := ts.Tools(context.Background()); err == nil {
		t.Fatal("second Tools succeeded during backoff")
	}
	if elapsed := time.Since(start); elapsed > p.failBackoff/2 {
		t.Fatalf("cached failure took %v, want it before the backoff ends", elapsed)
	}
	if dials.Load() != firstDials {
		t.Fatalf("dials increased from %d to %d during backoff", firstDials, dials.Load())
	}

	// Explicit Check bypasses backoff and attempts to connect again.
	if _, err := p.Check(context.Background(), "silent"); err != nil {
		t.Fatalf("Check: %v", err)
	}
	if dials.Load() <= firstDials {
		t.Fatalf("Check did not bypass failure backoff (dials=%d)", dials.Load())
	}
}

func TestTimeoutOfTheAdapterStartsTheBackoffToo(t *testing.T) {
	p := newPool(t, t.TempDir())
	s := p.newServer(contract.MCPServer{Name: "svc"})
	notDone := context.Background()
	_ = s.recordFailure(nil, notDone, notDone, fmt.Errorf("connect: %w", context.DeadlineExceeded))
	if s.cachedFailure() == nil {
		t.Fatal("a connect that ran out of time is not remembered")
	}
}

func TestCallerCancelDoesNotTriggerFailureBackoff(t *testing.T) {
	stop := make(chan struct{})
	var dials atomic.Int32
	silent := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		dials.Add(1)
		<-stop
	}))
	defer func() {
		close(stop)
		silent.CloseClientConnections()
		silent.Close()
	}()

	dir := t.TempDir()
	writeServers(t, dir, map[string]any{"silent": map[string]any{"url": silent.URL}})
	p := newPool(t, dir)
	p.connect = 2 * time.Second
	p.failBackoff = 10 * time.Second

	sets, release := admit(p)
	defer release()
	ts := named(t, sets, "silent")

	canceled, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	_, _ = ts.Tools(canceled)

	if got := info(t, p, "silent"); got.State == contract.MCPStateFailed {
		t.Fatalf("caller cancel marked server failed: %+v", got)
	}
	if cached := ts.(*toolSet).cachedFailure(); cached != nil {
		t.Fatalf("caller cancel populated backoff cache: %v", cached)
	}
}

func TestScrubRedactsConfiguredShortEnvInheritedSecretsAndArgs(t *testing.T) {
	t.Setenv("PWD", "/Users/someone/work")
	t.Setenv("TEST_INHERITED_PAT", "github_pat_1234567890abcdef")
	t.Setenv("TEST_DAEMON_SECRET", "opaque-daemon-secret-99")
	dir := t.TempDir()
	writeServers(t, dir, map[string]any{
		"leaky": map[string]any{
			"command": "sh",
			"args": []string{
				"-c",
				"printf 'Cannot find /Users/someone/work/index.js task-scheduler disk_usage_monitor pin=%s pat=%s sec=%s arg=%s envarg=%s url=%s hdr=%s pwdarg=%s\\n' \"$PIN\" \"$TEST_INHERITED_PAT\" \"$TEST_DAEMON_SECRET\" \"$1\" \"$3\" \"$4\" \"$6\" \"$8\" >&2; exit 2",
				"--api-key", "opaque-cli-secret",
				"-e", "GITHUB_TOKEN=opaque-env-arg",
				"https://secret-user@api.example.com/mcp?api_key=abc%2Bdef&pwd=url-pwd-secret",
				"-H", "X-Custom-Token: hdr-custom-secret",
				"-e", "pwd=env-pwd-secret",
			},
			"env": map[string]string{
				"PIN": "123",
			},
		},
	})
	p := newPool(t, dir)
	checked, err := p.Check(context.Background(), "leaky")
	if err != nil {
		t.Fatal(err)
	}
	listed := p.List()
	var listErr string
	for _, s := range listed.Servers {
		if s.Name == "leaky" {
			listErr = s.Error
		}
	}
	for label, text := range map[string]string{"Check": checked.Error, "List": listErr} {
		if !strings.Contains(text, "/Users/someone/work/index.js") {
			t.Fatalf("%s hid $PWD path in %q", label, text)
		}
		if !strings.Contains(text, "task-scheduler") || !strings.Contains(text, "disk_usage_monitor") {
			t.Fatalf("%s corrupted normal identifiers: %q", label, text)
		}
		for _, leaked := range []string{
			"123", "github_pat_1234567890abcdef", "4567890abcdef",
			"opaque-daemon-secret-99", "opaque-cli-secret",
			"opaque-env-arg", "abc%2Bdef", "abc+def", "secret-user",
			"url-pwd-secret", "env-pwd-secret", "hdr-custom-secret",
		} {
			if strings.Contains(text, leaked) {
				t.Fatalf("%s leaked %q in %q", label, leaked, text)
			}
		}
	}
}

func TestHungMCPToolCallTimesOutWhileProgressKeepsAlive(t *testing.T) {
	hangStop := make(chan struct{})
	defer close(hangStop)

	srv := sdk.NewServer(&sdk.Implementation{Name: "slow", Version: "1"}, nil)
	srv.AddTool(&sdk.Tool{
		Name: "hang", Description: "never responds",
		InputSchema: map[string]any{"type": "object"},
	}, func(ctx context.Context, _ *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-hangStop:
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "late"}}}, nil
		}
	})
	srv.AddTool(&sdk.Tool{
		Name: "ticker", Description: "emits progress before finishing",
		InputSchema: map[string]any{"type": "object"},
	}, func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		token := req.Params.GetProgressToken()
		for i := range 5 {
			time.Sleep(40 * time.Millisecond)
			if token != nil {
				_ = req.Session.NotifyProgress(ctx, &sdk.ProgressNotificationParams{
					ProgressToken: token, Progress: float64(i + 1), Total: 5,
				})
			}
		}
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "progress-ok"}}}, nil
	})
	httpSrv := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, nil))
	t.Cleanup(func() {
		httpSrv.CloseClientConnections()
		httpSrv.Close()
	})

	dir := t.TempDir()
	writeServers(t, dir, map[string]any{"slow": map[string]any{"url": httpSrv.URL}})
	p := newPool(t, dir)
	p.callIdle = 120 * time.Millisecond
	sets, release := admit(p)
	defer release()

	tools, err := named(t, sets, "slow").Tools(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]models.Tool{}
	for _, tl := range tools {
		byName[tl.Spec().ID] = tl
	}

	// Hung tool must terminate with DeadlineExceeded near callIdle.
	start := time.Now()
	_, err = byName["hang"].Execute(context.Background(), models.ToolUse{CallID: "c1", ToolID: "hang", Arguments: []byte(`{}`)}, nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("hung tool err = %v, want context.DeadlineExceeded", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("hung tool took %v to time out", elapsed)
	}

	// Progressing tool runs 200ms (> 120ms callIdle) and completes with or without a caller progress callback.
	for name, cb := range map[string]models.ToolProgressFunc{
		"with-callback": func(string) {},
		"nil-callback":  nil,
	} {
		t.Run(name, func(t *testing.T) {
			res, err := byName["ticker"].Execute(context.Background(), models.ToolUse{CallID: "c2", ToolID: "ticker", Arguments: []byte(`{}`)}, cb)
			if err != nil || len(res.Content) == 0 || res.Content[0].Text != "progress-ok" {
				t.Fatalf("ticker (%s) res=%+v err=%v, want progress-ok", name, res, err)
			}
		})
	}
}

func TestStdioStderrIncludedAndScrubbedOnFailure(t *testing.T) {
	pemSecret := "-----BEGIN PRIVATE KEY-----\nLINEONE-SECRET\nLINETWO-SECRET\n-----END PRIVATE KEY-----"
	longSecret := strings.Repeat("S", 800)
	dir := t.TempDir()
	writeServers(t, dir, map[string]any{
		"broken": map[string]any{
			"command": "sh",
			"args":    []string{"-c", "printf 'missing module xyz\n%s\n%s\n%s\n' \"$PRIVATE_KEY\" \"$LONG_SECRET\" \"$PGPASSWORD\" >&2; exit 2"},
			"env": map[string]string{
				"PRIVATE_KEY": pemSecret,
				"LONG_SECRET": longSecret,
				"PGPASSWORD":  "hunter2",
			},
		},
	})
	p := newPool(t, dir)
	checked, err := p.Check(context.Background(), "broken")
	if err != nil {
		t.Fatal(err)
	}
	if checked.State != contract.MCPStateFailed {
		t.Fatalf("state = %q, want failed", checked.State)
	}
	if !strings.Contains(checked.Error, "missing module xyz") {
		t.Fatalf("error = %q, want child stderr message", checked.Error)
	}
	for _, leaked := range []string{"LINEONE-SECRET", "LINETWO-SECRET", "SSSSSS", "hunter2"} {
		if strings.Contains(checked.Error, leaked) {
			t.Fatalf("error leaked secret fragment %q: %q", leaked, checked.Error)
		}
	}
}

func TestStdioCloseDoesNotWaitForGrandchildHoldingStderr(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "server.log")
	writeServers(t, dir, map[string]any{
		"leaky-child": map[string]any{
			"command": "sh",
			"args":    []string{"-c", "(sleep 10 >&2) & exec \"$0\" -test.run=^$", os.Args[0]},
			"env":     map[string]string{serverEnv: "1", logEnv: logPath, tagEnv: "leaky", "GORACE": "atexit_sleep_ms=0"},
		},
	})
	p := newPool(t, dir)
	checked, err := p.Check(context.Background(), "leaky-child")
	if err != nil || checked.State != contract.MCPStateConnected {
		t.Fatalf("Check = %+v, err=%v, want connected server", checked, err)
	}
	start := time.Now()
	if err := p.Close(); err != nil {
		t.Fatalf("Close returned unexpected error: %v", err)
	}
	// The group has two seconds between SIGTERM and SIGKILL, and the grandchild holds stderr for ten.
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("Close with connected grandchild holding stderr took %v, want <5s", elapsed)
	}
}

func TestScrubRedactsTrimmedEnvAndCommonTokenPatterns(t *testing.T) {
	p := newPool(t, t.TempDir())
	s := p.newServer(contract.MCPServer{
		Name: "svc",
		Env: map[string]string{
			"SPACED_SECRET": "val-with-space ",
			"PEM":           "-----BEGIN KEY-----\nSECRET-LINE-A\n-----END KEY-----",
		},
	})
	raw := "task-scheduler disk_usage_monitor err val-with-space line=SECRET-LINE-A arg=sk-live1234567890 auth=Bearer tok_987654321 gh=github_pat_1234567890abcdef npm=npm_1234567890abcdef"
	got := s.scrub(raw)
	if !strings.Contains(got, "task-scheduler") || !strings.Contains(got, "disk_usage_monitor") {
		t.Fatalf("corrupted normal words in %q", got)
	}
	for _, leaked := range []string{"val-with-space", "SECRET-LINE-A", "sk-live1234567890", "tok_987654321", "github_pat_1234567890abcdef", "npm_1234567890abcdef"} {
		if strings.Contains(got, leaked) {
			t.Fatalf("leaked %q in %q", leaked, got)
		}
	}
}
