package harness

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/models"
)

// errNoMCPServer refuses the switch of a server that no Session has.
var errNoMCPServer = models.ErrorOf(models.CodeNotFound, "harness: no such MCP server")

// joinServers writes the servers that are off for a Session as its metadata
// keeps them, and splitServers reads them. A server's name holds no comma.
func joinServers(names []string) string { return strings.Join(names, ",") }

func splitServers(kept string) []string {
	if kept == "" {
		return nil
	}
	return strings.Split(kept, ",")
}

// mcpOff are the servers that are off for a Session, as cached: the facts of a
// Session stay for as long as its Run goes. No caller holds mu.
func (h *Harness) mcpOff(id string) []string {
	f, _ := h.sessions.get(id)
	return f.mcpOff
}

// sessionMCPServers answers GET RouteSessionMCPServers.
func (h *Harness) sessionMCPServers(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	f, err := h.facts(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h.mcpServersFor(r.Context(), id, f.mcpOff))
}

// setSessionMCPServer answers POST RouteSessionMCPServers.
func (h *Harness) setSessionMCPServer(w http.ResponseWriter, r *http.Request) {
	var request contract.SetSessionMCPServer
	if !decode(w, r, &request) {
		return
	}
	id := r.PathValue("id")
	off, err := h.switchMCPServer(r.Context(), id, request)
	if err != nil {
		writeError(w, err)
		return
	}
	h.hub.send(contract.NoticeSessions)
	h.tellMCP()
	writeJSON(w, http.StatusOK, h.mcpServersFor(r.Context(), id, off))
}

// switchMCPServer turns a server off or on for one Session, and answers with
// those that are off then. It works while a Run goes, whose next Turn has the
// tools of the servers that are on.
func (h *Harness) switchMCPServer(ctx context.Context, id string, request contract.SetSessionMCPServer) ([]string, error) {
	h.settle(ctx, id)
	// [CONCURRENCY] a Run that starts reads the facts under this lock, so it cannot put those from before the switch back.
	defer h.sessionLife.lock(id)()
	f, err := h.factsForMutation(ctx, id)
	if err != nil {
		return nil, err
	}
	was := slices.Contains(f.mcpOff, request.Name)
	switch {
	case was == request.Off:
		return f.mcpOff, nil
	case !was && !h.hasMCPServer(request.Name):
		return nil, errNoMCPServer
	}
	off := slices.DeleteFunc(slices.Clone(f.mcpOff), func(name string) bool { return name == request.Name })
	if request.Off {
		off = append(off, request.Name)
		slices.Sort(off)
	}
	if err := h.writeMetadata(id, map[string]string{contract.SessionMCPOff: joinServers(off)}); err != nil {
		return nil, err
	}
	h.sessions.update(id, func(f *facts) { f.mcpOff = off })
	return off, nil
}

func (h *Harness) hasMCPServer(name string) bool {
	servers := h.mcp()
	return servers != nil && slices.ContainsFunc(servers.Servers(), func(s contract.MCPServerInfo) bool { return s.Name == name })
}

// mcpServersFor is every server as the Session has it.
func (h *Harness) mcpServersFor(ctx context.Context, id string, off []string) contract.SessionMCPServerList {
	list := contract.SessionMCPServerList{Servers: []contract.SessionMCPServer{}}
	servers := h.mcp()
	if servers == nil {
		return list
	}
	infos := servers.Servers()
	if len(infos) == 0 {
		// A Client that shows the servers asks every few seconds: with none, no history and no process is read for it.
		return list
	}
	told, processes := h.toldOfMCP(ctx, id), servers.Processes(ctx)
	for _, info := range infos {
		server := contract.SessionMCPServer{MCPServerInfo: info, Off: slices.Contains(off, info.Name), Told: told[info.Name]}
		if process, ok := processes[info.Name]; ok {
			server.Process = &process
		}
		list.Servers = append(list.Servers, server)
	}
	return list
}

// toldOfMCP is about how many tokens the definitions of each server's tools take
// of the Session's context, by server and tool.
func (h *Harness) toldOfMCP(ctx context.Context, id string) map[string]map[string]int {
	// [LIMITATION] a Record that cannot be read now shows no sizes, which only the person's list of the servers has.
	tail, pending, _ := h.recordTailAndPending(ctx, id)
	out := map[string]map[string]int{}
	for name, bytes := range postoffice.OfferSizes(tail, pending) {
		server, tool, ok := contract.MCPToolOf(name)
		if group, grouped := strings.CutSuffix(name, postoffice.GroupMark); grouped {
			server, tool = group, ""
		} else if !ok {
			continue
		}
		if out[server] == nil {
			out[server] = map[string]int{}
		}
		out[server][tool] = (bytes + bytesPerToken - 1) / bytesPerToken
	}
	return out
}

// bytesPerToken is how an estimate counts tokens before a provider does.
const bytesPerToken = 4
