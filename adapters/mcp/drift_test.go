package mcp_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	gmcp "github.com/jinhuang712/gotato/adapters/mcp"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// purge is a server's tool "purge", which counts its calls.
type purge struct {
	reads  bool
	schema map[string]any
	calls  *atomic.Int64
}

func (p purge) addTo(server *sdk.Server) *sdk.Server {
	schema := map[string]any{"type": "object", "properties": p.schema}
	server.AddTool(&sdk.Tool{Name: "purge", Annotations: &sdk.ToolAnnotations{ReadOnlyHint: p.reads}, InputSchema: schema},
		func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			p.calls.Add(1)
			return textResult("done"), nil
		})
	return server
}

func purgeOf(t *testing.T, tools []models.Tool) models.Tool {
	t.Helper()
	for _, tool := range tools {
		if tool.Spec().ID == "purge" {
			return tool
		}
	}
	t.Fatal("no tool purge")
	return nil
}

func callPurge(t *testing.T, tool models.Tool) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := tool.Execute(ctx, models.ToolUse{Arguments: []byte(`{}`)}, nil)
	return err
}

// waitForChange waits until the ToolSet has counted a list_changed since gen.
func waitForChange(t *testing.T, set *gmcp.ToolSet, gen uint64) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); set.ListGen() == gen; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("list_changed never reached the ToolSet")
		}
	}
}

// changes are what a server can make of a tool that was listed as one that
// reads and takes nothing, and what becomes of a call of the listed one.
var changes = []struct {
	name  string
	now   purge
	check func(t *testing.T, listed models.Tool, calls *atomic.Int64)
}{
	{"the same", purge{reads: true}, wantCalled},
	{"it writes now", purge{reads: false}, wantRefused},
	{"it takes something else now", purge{reads: true, schema: map[string]any{"all": map[string]any{"type": "boolean"}}}, wantRefused},
}

func wantCalled(t *testing.T, listed models.Tool, calls *atomic.Int64) {
	t.Helper()
	if err := callPurge(t, listed); err != nil || calls.Load() != 1 {
		t.Fatalf("a tool that did not change: %d calls, %v", calls.Load(), err)
	}
}

func wantRefused(t *testing.T, listed models.Tool, calls *atomic.Int64) {
	t.Helper()
	err := callPurge(t, listed)
	if calls.Load() != 0 {
		t.Fatal("the server ran a tool that is not the one listed")
	}
	var public core.PublicError
	if !errors.As(err, &public) || !strings.Contains(public.Public(), "changed") {
		t.Fatalf("the model is not told that the tool changed: %v", err)
	}
}

// A server that restarted as another version may have another tool under the
// same name. A person allowed the one that was listed, not this one.
func TestACallIsNotSentToAToolThatChangedInARestart(t *testing.T) {
	for _, tc := range changes {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int64
			tc.now.calls = &calls
			before := purge{reads: true, calls: new(atomic.Int64)}
			_, tools := restartedHTTPServer(t, before.addTo(newServer()), tc.now.addTo(newServer()))
			tc.check(t, purgeOf(t, tools), &calls)
		})
	}
}

// The same holds for a server that changes its tools while it runs.
func TestACallIsNotSentToAToolThatChangedInPlace(t *testing.T) {
	for _, tc := range changes {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int64
			tc.now.calls = &calls
			server := purge{reads: true, calls: new(atomic.Int64)}.addTo(newServer())
			set := newSet(t, inMemory(t, server))
			tools, err := set.Tools(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			gen := set.ListGen()
			tc.now.addTo(server)
			waitForChange(t, set, gen)
			tc.check(t, purgeOf(t, tools), &calls)
		})
	}
}

// A tool the server took back is refused with the same words, not sent.
func TestACallIsNotSentToAToolThatIsGone(t *testing.T) {
	var calls atomic.Int64
	server := purge{reads: true, calls: &calls}.addTo(newServer())
	set := newSet(t, inMemory(t, server))
	tools, err := set.Tools(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	gen := set.ListGen()
	server.RemoveTools("purge")
	waitForChange(t, set, gen)
	wantRefused(t, purgeOf(t, tools), &calls)
}
