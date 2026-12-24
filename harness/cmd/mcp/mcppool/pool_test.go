package mcppool

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Two Runs share one server: one more Run starts no process.
func TestTwoRunsShareOneProcess(t *testing.T) {
	dir, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
	writeServers(t, dir, map[string]any{"fix": stdio("a", log)})
	p := newPool(t, dir)
	first, release := admit(p)
	if got := mustEcho(t, named(t, first, "fix"), "one"); got != "echo: one (a)" {
		t.Errorf("first echo = %q", got)
	}
	second, releaseSecond := admit(p)
	if named(t, first, "fix") != named(t, second, "fix") {
		t.Error("a second Run got another ToolSet of the same server")
	}
	mustEcho(t, named(t, second, "fix"), "two")
	if got := lines(t, log, "start"); got != 1 {
		t.Errorf("the server started %d times, want 1", got)
	}
	release()
	releaseSecond()
	if got := info(t, p, "fix"); got.State != contract.MCPStateConnected || len(got.Tools) != 1 || got.Tools[0].Description != "Echo the text." {
		t.Errorf("info = %+v, want connected with its one tool", got)
	}
}

// A changed definition counts at the next Run; the Run in flight keeps the
// old connection, which closes only after it settles.
func TestChangedServerCountsAtTheNextRun(t *testing.T) {
	dir, oldLog, newLog := t.TempDir(), filepath.Join(t.TempDir(), "old"), filepath.Join(t.TempDir(), "new")
	old := stdio("old", oldLog)
	old["disabledTools"] = []string{"echo"}
	writeServers(t, dir, map[string]any{"fix": old})
	p := newPool(t, dir)
	off, releaseOff := p.Pin()
	if tools, err := named(t, off, "fix").Tools(t.Context()); err != nil || len(tools) != 0 {
		t.Fatalf("initial tools = %v, %v, want none", tools, err)
	}
	delete(old, "disabledTools")
	writeServers(t, dir, map[string]any{"fix": old})
	before, release := p.Pin()
	mustEcho(t, named(t, before, "fix"), "x")

	writeServers(t, dir, map[string]any{"fix": stdio("new", newLog)})
	after, releaseAfter := p.Pin()
	defer releaseAfter()
	releaseOff()
	if got := mustEcho(t, named(t, after, "fix"), "y"); got != "echo: y (new)" {
		t.Errorf("the next Run's echo = %q, want the new definition's", got)
	}
	if got := mustEcho(t, named(t, before, "fix"), "z"); got != "echo: z (old)" {
		t.Errorf("the Run in flight's echo = %q, want the old definition's", got)
	}
	if got := lines(t, oldLog, "exit"); got != 0 {
		t.Fatal("the old server exited while a Run held it")
	}
	release()
	testkit.Eventually(t, "the old server's exit", func() bool { return lines(t, oldLog, "exit") == 1 })
	if _, err := echo(named(t, before, "fix"), "late"); err == nil {
		t.Error("a retired server still answered after its last Run settled")
	}
	if got := lines(t, oldLog, "start"); got != 1 {
		t.Errorf("the retired server started %d times, want 1", got)
	}
}

// A Run holds the servers it was given and no other: one added while it is in
// flight closes as soon as it is removed again.
func TestServerAddedDuringARunIsNotHeldByIt(t *testing.T) {
	dir, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
	writeServers(t, dir, map[string]any{})
	p := newPool(t, dir)
	_, release := admit(p)
	defer release()
	writeServers(t, dir, map[string]any{"late": stdio("late", log)})
	late := named(t, current(p), "late")
	mustEcho(t, late, "1")
	writeServers(t, dir, map[string]any{})
	if sets := current(p); len(sets) != 0 {
		t.Errorf("a removed server is still given: %d ToolSets", len(sets))
	}
	testkit.Eventually(t, "the removed server's exit", func() bool { return lines(t, log, "exit") == 1 })
	if _, err := echo(late, "2"); err == nil {
		t.Error("a removed server that no Run holds still answered")
	}
}

// A server whose definition did not change keeps its process when another
// entry changes.
func TestUnchangedServerIsNotRestarted(t *testing.T) {
	dir, logA, logB := t.TempDir(), filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	writeServers(t, dir, map[string]any{"a": stdio("a", logA), "b": stdio("b", logB)})
	p := newPool(t, dir)
	before, release := admit(p)
	mustEcho(t, named(t, before, "a"), "1")
	release()
	writeServers(t, dir, map[string]any{"a": stdio("a", logA), "b": stdio("b2", logB)})
	after, release := admit(p)
	defer release()
	if named(t, before, "a") != named(t, after, "a") {
		t.Error("the unchanged server got a new ToolSet")
	}
	mustEcho(t, named(t, after, "a"), "2")
	if starts, exits := lines(t, logA, "start"), lines(t, logA, "exit"); starts != 1 || exits != 0 {
		t.Errorf("the unchanged server started %d times and exited %d, want 1 and 0", starts, exits)
	}
}

// A server that fails to start fails no Run, and shows failed with its error.
func TestFailingServerFailsNoRun(t *testing.T) {
	dir, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
	writeServers(t, dir, map[string]any{"bad": map[string]any{"command": filepath.Join(dir, "no-such-server")}, "fix": stdio("a", log)})
	p := newPool(t, dir)
	sets, release := admit(p)
	defer release()
	options := []core.SessionOption{core.WithModel(testkit.NewFakeModel(testkit.Text("done")))}
	for _, set := range sets {
		options = append(options, core.WithToolSet(set))
	}
	ctx, cancel := context.WithTimeout(context.Background(), testkit.HangLimit)
	defer cancel()
	session, err := core.NewSession(ctx, options...)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	result, err := session.Prompt(ctx, models.UserMessage("hi"))
	if err != nil || result.Status != core.RunStatusCompleted {
		t.Fatalf("the Run = %v, %v; want completed", result.Status, err)
	}
	mustEcho(t, named(t, sets, "fix"), "still")
	bad := info(t, p, "bad")
	if bad.State != contract.MCPStateFailed || bad.Error == "" {
		t.Errorf("bad = %+v, want failed with its error", bad)
	}
	checked, err := p.Check(ctx, "bad")
	if err != nil || checked.State != contract.MCPStateFailed || checked.Error == "" {
		t.Errorf("Check(bad) = %+v, %v; want failed with its error", checked, err)
	}
	// The list has the name beside the error, and who lists the tools has not.
	if strings.HasPrefix(checked.Error, "mcp") || !strings.HasPrefix(checked.Error, "connect: ") {
		t.Errorf("the error of the server reads %q, want it without the name", checked.Error)
	}
	if _, err := named(t, sets, "bad").Tools(ctx); err == nil || err.Error() != "mcp bad: "+checked.Error {
		t.Errorf("listing the tools = %v, want the name and %q", err, checked.Error)
	}
}

// A disabled server gives no tools and starts no process, not even when
// checked.
func TestDisabledServerGivesNoTools(t *testing.T) {
	dir, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
	entry := stdio("a", log)
	entry["disabled"] = true
	writeServers(t, dir, map[string]any{"off": entry})
	p := newPool(t, dir)
	if sets := current(p); len(sets) != 0 {
		t.Errorf("a disabled server gave %d ToolSets", len(sets))
	}
	if got := info(t, p, "off"); got.State != contract.MCPStateOff || !got.Disabled {
		t.Errorf("off = %+v, want off", got)
	}
	checked, err := p.Check(context.Background(), "off")
	if err != nil || checked.State != contract.MCPStateOff {
		t.Errorf("Check(off) = %+v, %v; want off", checked, err)
	}
	if got := lines(t, log, "start"); got != 0 {
		t.Errorf("a disabled server started %d times", got)
	}
}

// A server no Run held for the grace period stops, and the next Run starts it
// again; a server a Run holds does not stop.
func TestIdleServerStopsAndStartsAgain(t *testing.T) {
	dir, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
	writeServers(t, dir, map[string]any{"fix": stdio("a", log)})
	p := newPool(t, dir)
	p.grace = 50 * time.Millisecond
	sets, release := admit(p)
	mustEcho(t, named(t, sets, "fix"), "1")
	time.Sleep(4 * p.grace)
	if got := lines(t, log, "exit"); got != 0 {
		t.Fatal("a server a Run holds stopped")
	}
	release()
	testkit.Eventually(t, "the idle stop", func() bool { return lines(t, log, "exit") == 1 })
	if got := info(t, p, "fix"); got.State != contract.MCPStateIdle || len(got.Tools) != 1 {
		t.Errorf("after the idle stop = %+v, want idle with its tools known", got)
	}
	again, release := admit(p)
	defer release()
	mustEcho(t, named(t, again, "fix"), "2")
	if got := lines(t, log, "start"); got != 2 {
		t.Errorf("the server started %d times, want 2", got)
	}
}

// TestDiscoveryKeepsServerDescription checks the first discovery and an idle restart.
func TestDiscoveryKeepsServerDescription(t *testing.T) {
	const description = "Echo any text, with a suffix."
	echoed := models.ToolSpec{ID: "fix.echo", Description: "Echo the text.\nMore words.", InputSchema: json.RawMessage(`{"properties":{"text":{"type":"string"}},"type":"object"}`)}
	wantTokens := contract.EstimateTokens(len(core.ToolDefinition(echoed)))
	for _, discovery := range []string{"Tools", "Check"} {
		t.Run(discovery, func(t *testing.T) {
			var upstream atomic.Pointer[sdk.Server]
			upstream.Store(echoServer(description))
			httpServer := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server {
				return upstream.Load()
			}, nil))
			t.Cleanup(httpServer.Close)
			dir := t.TempDir()
			writeServers(t, dir, map[string]any{"fix": map[string]string{"url": httpServer.URL}})
			p := newPool(t, dir)
			p.grace = 10 * time.Millisecond
			sets, release := admit(p)
			t.Cleanup(release)
			set := named(t, sets, "fix")
			switch discovery {
			case "Tools":
				if _, err := set.Tools(t.Context()); err != nil {
					t.Fatal(err)
				}
			case "Check":
				got, err := p.Check(t.Context(), "fix")
				if err != nil {
					t.Fatal(err)
				}
				if got.Tokens != wantTokens {
					t.Errorf("Check tokens = %d, want %d", got.Tokens, wantTokens)
				}
			}
			if got := info(t, p, "fix").Tokens; got != wantTokens {
				t.Errorf("List tokens = %d, want %d", got, wantTokens)
			}

			if discovery == "Tools" {
				if got := set.Spec().Description; got != description {
					t.Errorf("description after Tools = %q, want %q", got, description)
				}
			}

			release()
			testkit.Eventually(t, "the idle stop", func() bool { return info(t, p, "fix").State == contract.MCPStateIdle })
			if got := set.Spec().Description; got != description {
				t.Errorf("description after the idle stop = %q, want %q", got, description)
			}
			if got := info(t, p, "fix").Tokens; got != wantTokens {
				t.Errorf("List tokens after the idle stop = %d, want %d", got, wantTokens)
			}

			upstream.Store(echoServer("Different instructions after reconnect."))
			again, release := admit(p)
			defer release()
			set = named(t, again, "fix")
			if _, err := set.Tools(t.Context()); err != nil {
				t.Fatal(err)
			}
			if got := set.Spec().Description; got != description {
				t.Errorf("description after reconnect = %q, want %q", got, description)
			}
		})
	}
}
