package harness

import (
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/jinhuang712/gotato/models"
)

// mcpRunPin holds the servers of a Session's Run, and of any follow-on Run
// under the same admission. mu of the Harness guards it.
type mcpRunPin struct {
	held ToolPin
	// servers is what each server listed at the first Turn that had it on, by
	// name, with no tools for one that failed. A Run holds one list of a server,
	// and what changes on it counts at the next.
	servers map[string]ToolServer
}

// listed are the servers that are on and have tools, in the order of the pin.
func (p *mcpRunPin) listed(off []string) []ToolServer {
	var out []ToolServer
	for _, name := range p.held.Names() {
		if server := p.servers[name]; len(server.Tools) > 0 && !slices.Contains(off, name) {
			out = append(out, server)
		}
	}
	return out
}

// unlisted are the servers that are on and were not listed yet. One that is off
// is not asked, so it is not started for this Session.
func (p *mcpRunPin) unlisted(off []string) []string {
	var out []string
	for _, name := range p.held.Names() {
		if _, asked := p.servers[name]; !asked && !slices.Contains(off, name) {
			out = append(out, name)
		}
	}
	return out
}

// setMCPPin gives the Run about to start the servers of held, and returns what
// takes them from the Session again.
func (h *Harness) setMCPPin(id string, held ToolPin) func() {
	pin := &mcpRunPin{held: held, servers: map[string]ToolServer{}}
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
func (h *Harness) listPinnedMCP(ctx context.Context, id string) (servers []ToolServer, asked bool, err error) {
	h.mu.Lock()
	pin := h.mcpPins[id]
	h.mu.Unlock()
	if pin == nil {
		return nil, false, nil
	}
	// Only the Run that holds pin writes it, and this is that Run.
	names := pin.unlisted(h.mcpOff(id))
	found := listMCP(ctx, pin.held, names)
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	// [CONCURRENCY] read again, since a server may be switched off while they are asked, and before mu, which is not held with the cache's.
	off := h.mcpOff(id)
	h.mu.Lock()
	defer h.mu.Unlock()
	for i, name := range names {
		pin.servers[name] = found[i]
	}
	return pin.listed(off), len(names) > 0, nil
}

// mcpServersOf are the servers of the Session's Run that are on for it, and none when no Run goes,
// so looking at a Session starts no server. A Run that has not listed its servers
// has none yet: its first Turn does, so no admission waits for one to answer.
func (h *Harness) mcpServersOf(id string) []ToolServer {
	off := h.mcpOff(id)
	h.mu.Lock()
	defer h.mu.Unlock()
	if pin := h.mcpPins[id]; pin != nil {
		return pin.listed(off)
	}
	return nil
}

// listMCP asks every server of names for its tools at once, and answers in
// their order. One that fails has none, so no broken server fails a Run.
func listMCP(ctx context.Context, held ToolPin, names []string) []ToolServer {
	listed := make([]ToolServer, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Go(func() { listed[i] = held.List(ctx, name) })
	}
	wg.Wait()
	return listed
}

func failedToolResult(msg string) models.ToolResult {
	return models.ToolResult{Status: models.ToolResultStatusFailed, SafeError: strings.TrimSpace(msg)}
}
