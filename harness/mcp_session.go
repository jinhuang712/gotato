package harness

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/jinhuang712/gotato/models"
)

// mcpServer is one MCP server as a Run holds it: its tools under their
// qualified names, "<server>.<tool>".
type mcpServer struct {
	name, description string
	tools             []models.Tool
}

// mcpRunPin holds the MCP servers of a Session's Run, and of any follow-on Run
// under the same admission. mu of the Harness guards it.
type mcpRunPin struct {
	sets []models.ToolSet
	// servers is what the Run's first Turn listed, and listed says it did: a
	// Run holds one list, and what changes on a server counts at the next.
	servers []mcpServer
	listed  bool
}

// setMCPPin gives the Run about to start the servers of sets, and returns their
// release.
func (h *Harness) setMCPPin(id string, sets []models.ToolSet) func() {
	pin := &mcpRunPin{sets: sets}
	h.mu.Lock()
	h.mcpPins[id] = pin
	h.mu.Unlock()
	return func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.mcpPins[id] == pin {
			delete(h.mcpPins, id)
		}
	}
}

// listPinnedMCP are the servers of the Session's Run. The first call in a Run
// lists them, and reports that it did.
func (h *Harness) listPinnedMCP(ctx context.Context, id string) (servers []mcpServer, first bool, err error) {
	h.mu.Lock()
	pin := h.mcpPins[id]
	if pin == nil || pin.listed {
		defer h.mu.Unlock()
		if pin == nil {
			return nil, false, nil
		}
		return pin.servers, false, nil
	}
	h.mu.Unlock()
	servers = listMCP(ctx, pin.sets)
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	pin.servers, pin.listed = servers, true
	return servers, true, nil
}

// mcpServersOf are the servers of the Session's Run, and none when no Run goes,
// so looking at a Session starts no server. A Run that has not listed its servers
// has none yet: its first Turn does, so no admission waits for one to answer.
func (h *Harness) mcpServersOf(id string) []mcpServer {
	h.mu.Lock()
	defer h.mu.Unlock()
	if pin := h.mcpPins[id]; pin != nil {
		return pin.servers
	}
	return nil
}

// listMCP asks every server of sets for its tools at once. One that fails is
// left out, so no broken server fails a Run.
func listMCP(ctx context.Context, sets []models.ToolSet) []mcpServer {
	listed := make([]mcpServer, len(sets))
	var wg sync.WaitGroup
	for i, set := range sets {
		wg.Go(func() {
			tools, err := set.Tools(ctx)
			if err != nil {
				return
			}
			spec := set.Spec()
			listed[i] = mcpServer{name: spec.Name, description: spec.Description, tools: qualified(spec.Name, tools)}
		})
	}
	wg.Wait()
	return slices.DeleteFunc(listed, func(s mcpServer) bool { return len(s.tools) == 0 })
}

// qualified names tools for the server they are of, in the order of the names.
func qualified(server string, tools []models.Tool) []models.Tool {
	named := make([]mcpTool, len(tools))
	for i, tool := range tools {
		spec := tool.Spec()
		id := server + "." + spec.ID
		named[i] = mcpTool{inner: tool, own: spec.ID, spec: spec}
		named[i].spec.ID, named[i].spec.Name = id, id
	}
	slices.SortFunc(named, func(a, b mcpTool) int { return cmp.Compare(a.spec.ID, b.spec.ID) })
	out := make([]models.Tool, len(named))
	for i, tool := range named {
		out[i] = tool
	}
	return out
}

// mcpTool is a tool of an MCP server under its qualified name.
type mcpTool struct {
	inner models.Tool
	own   string
	spec  models.ToolSpec
}

func (t mcpTool) Spec() models.ToolSpec { return t.spec }

func (t mcpTool) Execute(ctx context.Context, use models.ToolUse, progress models.ToolProgressFunc) (models.ToolResult, error) {
	use.ToolID = t.own
	return t.inner.Execute(ctx, use, progress)
}

func failedToolResult(msg string) models.ToolResult {
	return models.ToolResult{Status: models.ToolResultStatusFailed, SafeError: strings.TrimSpace(msg)}
}
