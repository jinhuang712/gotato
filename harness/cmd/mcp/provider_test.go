package mcp

import (
	"context"
	"testing"

	"github.com/jinhuang712/gotato/harness/cmd/mcp/mcppool"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// ownTool is a tool as a server's connection gives it. It notes the ID it is
// called by.
type ownTool struct {
	spec   models.ToolSpec
	called string
}

func (t *ownTool) Spec() models.ToolSpec { return t.spec }

func (t *ownTool) Execute(_ context.Context, use models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	t.called = use.ToolID
	return models.ToolResult{Status: models.ToolResultStatusOK}, nil
}

// A server's tools are named for it, in the order of their names, and keep
// their effect and whether they run alone. The server is asked by its own name.
func TestAnMCPToolKeepsItsEffectAndOrder(t *testing.T) {
	t.Parallel()
	write := &ownTool{spec: models.ToolSpec{ID: "write", Name: "write", Effect: models.ToolEffectWriteExternal, Sequential: true}}
	read := &ownTool{spec: models.ToolSpec{ID: "read", Name: "Read it", Effect: models.ToolEffectRead}}
	tools := qualified("srv", []models.Tool{write, read})
	if len(tools) != 2 {
		t.Fatalf("two tools became %d", len(tools))
	}
	for i, want := range []models.ToolSpec{
		{ID: "srv.read", Name: "srv.read", Effect: models.ToolEffectRead},
		{ID: "srv.write", Name: "srv.write", Effect: models.ToolEffectWriteExternal, Sequential: true},
	} {
		if got := tools[i].Spec(); got.ID != want.ID || got.Name != want.Name || got.Effect != want.Effect || got.Sequential != want.Sequential {
			t.Errorf("tool %d = %+v, want %+v", i+1, got, want)
		}
	}
	if _, err := tools[1].Execute(t.Context(), models.ToolUse{ToolID: "srv.write"}, nil); err != nil {
		t.Fatal(err)
	}
	if write.called != "write" || read.called != "" {
		t.Errorf("the server was asked for %q and %q, want write alone", write.called, read.called)
	}
	if write.spec.ID != "write" || read.spec.Name != "Read it" {
		t.Error("naming the tools changed the server's own definitions")
	}
}

// oneServer is a Store of one definition that no route changes.
type oneServer struct{ server contract.MCPServer }

func (s oneServer) Load() (map[string]contract.MCPServer, []contract.Problem, error) {
	return map[string]contract.MCPServer{s.server.Name: s.server}, nil, nil
}

func (oneServer) Put(contract.MCPServer) error                  { return nil }
func (oneServer) Change(string, contract.ChangeMCPServer) error { return nil }
func (oneServer) Remove(string) error                           { return nil }

// With no server on, an admission is given a nil pin, which the harness holds
// nothing for; with one on, a pin that names it.
func TestPinIsNilWithNoServerOn(t *testing.T) {
	t.Parallel()
	for _, off := range []bool{true, false} {
		p := New(mcppool.Config{Store: oneServer{contract.MCPServer{Name: "fix", Command: "x", Disabled: off}}})
		t.Cleanup(func() { _ = p.Close() })
		pin, changed := p.Pin()
		if changed {
			t.Error("the first admission found a change")
		}
		if off {
			if pin != nil {
				t.Errorf("a server that is off is pinned: %v", pin.Names())
			}
			continue
		}
		if pin == nil {
			t.Fatal("a server that is on is not pinned")
		}
		if names := pin.Names(); len(names) != 1 || names[0] != "fix" {
			t.Errorf("the pin names %q, want fix", names)
		}
		if got := pin.List(t.Context(), "other"); got.Name != "other" || len(got.Tools) != 0 {
			t.Errorf("a server the pin has not = %+v, want its name alone", got)
		}
		pin.Release()
	}
}
