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
	// servers is what each server listed at the first Turn that had it on, by
	// name, with no tools for one that failed. A Run holds one list of a server,
	// and what changes on it counts at the next.
	servers map[string]mcpServer
}

// listed are the servers that are on and have tools, in the order of the sets.
func (p *mcpRunPin) listed(off []string) []mcpServer {
	var out []mcpServer
	for _, set := range p.sets {
		name := set.Spec().Name
		if server := p.servers[name]; len(server.tools) > 0 && !slices.Contains(off, name) {
			out = append(out, server)
		}
	}
	return out
}

// unlisted are the sets of the servers that are on and were not listed yet. One
// that is off is not asked, so it is not started for this Session.
func (p *mcpRunPin) unlisted(off []string) []models.ToolSet {
	var out []models.ToolSet
	for _, set := range p.sets {
		name := set.Spec().Name
		if _, asked := p.servers[name]; !asked && !slices.Contains(off, name) {
			out = append(out, set)
		}
	}
	return out
}

// setMCPPin gives the Run about to start the servers of sets, and returns their
// release.
func (h *Harness) setMCPPin(id string, sets []models.ToolSet) func() {
	pin := &mcpRunPin{sets: sets, servers: map[string]mcpServer{}}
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

// listPinnedMCP are the servers of the Session's Run that are on for it. It
// lists those it has not yet, all of them at the first call in a Run, and
// reports whether there were any.
func (h *Harness) listPinnedMCP(ctx context.Context, id string) (servers []mcpServer, asked bool, err error) {
	h.mu.Lock()
	pin, off := h.mcpPins[id], h.mcpOffLocked(id)
	h.mu.Unlock()
	if pin == nil {
		return nil, false, nil
	}
	// Only the Run that holds pin writes it, and this is that Run.
	sets := pin.unlisted(off)
	found := listMCP(ctx, sets)
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for i, set := range sets {
		pin.servers[set.Spec().Name] = found[i]
	}
	return pin.listed(h.mcpOffLocked(id)), len(sets) > 0, nil
}

// mcpServersOf are the servers of the Session's Run that are on for it, and none when no Run goes,
// so looking at a Session starts no server. A Run that has not listed its servers
// has none yet: its first Turn does, so no admission waits for one to answer.
func (h *Harness) mcpServersOf(id string) []mcpServer {
	h.mu.Lock()
	defer h.mu.Unlock()
	if pin := h.mcpPins[id]; pin != nil {
		return pin.listed(h.mcpOffLocked(id))
	}
	return nil
}

// listMCP asks every server of sets for its tools at once, and answers in their
// order. One that fails has none, so no broken server fails a Run.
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
	return listed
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
