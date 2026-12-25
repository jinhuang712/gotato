package harness

import (
	"net/http"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/offertest"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// A prompt that is refused reads no server's definition and holds none.
func TestARefusedPromptReadsNoServer(t *testing.T) {
	t.Parallel()
	model, release := blocked(testkit.Text("one"))
	defer release()
	r, provider := mcpRig(t, map[string]*fakeServer{"fix": newFakeServer(echoTool{})}, withModel(model))
	s := r.create(t.TempDir())
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "first"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	testkit.Eventually(t, "the model call", func() bool { return len(model.Requests()) == 1 })
	if got := provider.readCount(); got != 1 {
		t.Errorf("the admission read the servers %d times, want once", got)
	}
	for what, p := range map[string]contract.Prompt{"blank": {Text: " "}, "busy": {Text: "second"}} {
		if status, _ := r.prompt(s.ID, p); status == http.StatusAccepted {
			t.Fatalf("the %s prompt was accepted", what)
		}
	}
	if got, held := provider.readCount(), len(provider.held()); got != 1 || held != 1 {
		t.Errorf("after refused prompts the servers were read %d times and held %d, want once each", got, held)
	}
}

// Whatever state the servers are in, a Run completes, and it has the tools of
// those that work and are on, and of no other.
func TestEveryStateOfTheServersCompletesARun(t *testing.T) {
	t.Parallel()
	on := func() *fakeServer { return newFakeServer(echoTool{}) }
	off := func() *fakeServer {
		server := on()
		server.off = true
		return server
	}
	broken := func() *fakeServer {
		server := on()
		server.broken = true
		return server
	}
	for _, tc := range []struct {
		name    string
		servers map[string]*fakeServer
		want    []string
	}{
		{name: "none"},
		{name: "all off", servers: map[string]*fakeServer{"a": off(), "b": off()}},
		{name: "all broken", servers: map[string]*fakeServer{"a": broken(), "b": broken()}},
		{name: "no tool", servers: map[string]*fakeServer{"a": newFakeServer()}},
		{name: "partly right", servers: map[string]*fakeServer{"a": on(), "b": off(), "c": broken()}, want: []string{"a.echo"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			model := testkit.NewFakeModel(testkit.Text("done"))
			r, _ := mcpRig(t, tc.servers, withModel(model))
			s := r.create(t.TempDir())
			r.completes(s.ID, contract.Prompt{Text: "hi"}, 1)
			request, _ := model.LastRequest()
			if got := offertest.OfServers(request); !slices.Equal(got, tc.want) {
				t.Errorf("the model was given the tools %q of servers, want %q", got, tc.want)
			}
		})
	}
}

// A prompt refused while the first Turn still lists a slow server takes no tool
// from the Run that goes.
func TestARefusedPromptDuringAListingDropsNoTool(t *testing.T) {
	t.Parallel()
	slow := newFakeServer(lookupTool()).gated()
	model := testkit.NewFakeModel(testkit.Text("run 1 ok"))
	r, _ := mcpRig(t, map[string]*fakeServer{"fix": slow}, withModel(model))
	s := r.create(t.TempDir())

	if status, code := r.prompt(s.ID, contract.Prompt{Text: "run 1"}); status != http.StatusAccepted {
		t.Fatalf("run 1 = %d %s", status, code)
	}
	slow.waitAsked(t)
	// Concurrent prompt runs plan()->reread() while Run 1 is open (runs=1, LastRun=nil).
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "busy"}); status != http.StatusConflict || code != string(models.CodeBusy) {
		close(slow.release)
		t.Fatalf("concurrent prompt = %d %s, want 409 busy", status, code)
	}
	close(slow.release)
	testkit.Eventually(t, "run 1 done", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })

	if sent, _ := model.LastRequest(); !slices.Equal(offertest.OfServers(sent), []string{"fix.lookup"}) {
		t.Fatalf("the first Turn tells of the tools %q, want the listed one", offertest.OfServers(sent))
	}
}

// A first Run that is stopped while a server still starts sent nothing and kept
// nothing: the next Run tells of the server, on this Daemon and on another.
func TestAStopDuringTheFirstListingKeepsNothing(t *testing.T) {
	t.Parallel()
	for _, elsewhere := range []string{"the same Daemon", "another Daemon"} {
		t.Run(elsewhere, func(t *testing.T) {
			t.Parallel()
			slow := newFakeServer(lookupTool()).gated()
			provider := newFakeProvider(t, map[string]*fakeServer{"fix": slow})
			dir, model := t.TempDir(), testkit.NewFakeModel(testkit.Text("done"))
			on := func(c *testConfig) { c.DataDir, c.ToolProvider = dir, provider }
			r := newRig(t, model, on)
			s := r.create(t.TempDir())
			if status, code := r.prompt(s.ID, contract.Prompt{Text: "hi"}); status != http.StatusAccepted {
				t.Fatalf("prompt = %d %s", status, code)
			}
			slow.waitAsked(t)
			if status := r.do(http.MethodPost, path(contract.RuntimeRouteAbort, s.ID), nil, nil); status != http.StatusAccepted {
				t.Fatalf("abort = %d", status)
			}
			testkit.Eventually(t, "the stopped Run", func() bool { return r.runsEnded(s.ID, core.RunStatusCanceled) == 1 })
			testkit.Eventually(t, "the Session to be idle", func() bool { return !r.session(s.ID).Running })
			close(slow.release)
			if elsewhere == "another Daemon" {
				if err := r.h.Close(t.Context()); err != nil {
					t.Fatal(err)
				}
				r = newRig(t, model, on)
			}
			r.completes(s.ID, contract.Prompt{Text: "again"}, 1)
			if sent, _ := model.LastRequest(); !slices.Equal(offertest.OfServers(sent), []string{"fix.lookup"}) {
				t.Errorf("the model was told of the tools %q, want the server's", offertest.OfServers(sent))
			}
		})
	}
}
