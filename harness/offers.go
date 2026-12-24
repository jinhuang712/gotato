package harness

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/harness/protocol"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// offeredSource supplies each Session's tools behind call: Gotato's own that a
// person can turn off, the skills, and the tools of MCP servers. A request
// declares none of them, so they come, go and change with no change to what a
// provider has cached; offerPreparer tells the model of them.
type offeredSource struct{ h *Harness }

var _ core.ToolSource = offeredSource{}

func (s offeredSource) Tools(ctx context.Context) ([]models.Tool, error) {
	id := host.SessionIDFromContext(ctx)
	out, err := s.h.internalTools(id)
	if err != nil {
		return nil, err
	}
	if s.h.cfg.SessionTools != nil {
		out = append(out, s.h.cfg.SessionTools(id)...)
	}
	for _, server := range s.h.mcpServersOf(string(id)) {
		out = append(out, server.Tools...)
	}
	return out, ctx.Err()
}

// internalTools are Gotato's own tools behind call for one Session, as they are
// turned on for its Run. The model is told of the same tools as call finds.
func (h *Harness) internalTools(id models.SessionID) ([]models.Tool, error) {
	out := slices.Clone(h.cfg.InternalTools)
	if h.rememberOffered(string(id)) {
		out = append(out, protocol.Remember(h.proposeRemember))
	}
	subagents, err := h.subagentTools(id)
	return append(out, subagents...), err
}

// offerPreparer tells the model, before a request, of the tools behind call it
// was not told of: at the first Turn all of them, at the one after a compaction
// those it closed the notice of, and at any other what came, went or changed.
// It comes after AutoCompactor, whose compaction takes notices out of sight.
type offerPreparer struct{ h *Harness }

var (
	_ core.TurnPreparer      = offerPreparer{}
	_ core.AdvisoryExtension = offerPreparer{}
)

// Advisory implements core.AdvisoryExtension: a letter that cannot be written
// is written at the next Turn, and pick finds every tool meanwhile.
func (offerPreparer) Advisory() bool { return true }

// PrepareTurn sends the letters of what came, went or changed.
func (p offerPreparer) PrepareTurn(ctx context.Context, pending core.PendingTurn) (core.TurnPrepared, error) {
	id := string(pending.SessionID)
	// The Loop read the tools of this Turn before the Run pinned remember and
	// listed its servers, and reads them again when a preparer reports a change.
	prepared := core.TurnPrepared{Changed: p.h.repinRemember(id, pending.RunID)}
	rec := recordOf(pending)
	if rec == nil {
		return prepared, nil
	}
	servers, asked, err := p.h.listPinnedMCP(ctx, id)
	if err != nil {
		return prepared, err
	}
	prepared.Changed = prepared.Changed || asked && len(servers) > 0
	internal, err := p.h.internalTools(pending.SessionID)
	if err != nil {
		return prepared, err
	}
	told := postoffice.ToldOffers(rec.Tail())
	letters := offerLetters(id, told, offersOf(internal), externalOffers(servers, told))
	if len(letters) == 0 {
		return prepared, nil
	}
	prepared.Changed = true
	if err := flushBeforeNotice(ctx, pending); err != nil {
		return prepared, err
	}
	for _, letter := range letters {
		if err := p.h.office.Send(ctx, letter); err != nil {
			return prepared, err
		}
	}
	return prepared, nil
}

func offerLetters(id string, told map[string]string, internal, external []postoffice.Offer) []postoffice.Letter {
	var letters []postoffice.Letter
	if letter, ok := postoffice.ToolsOffered(id, postoffice.InternalOffers, told, internal); ok {
		letters = append(letters, letter)
	}
	if letter, ok := postoffice.ToolsOffered(id, postoffice.ExternalOffers, told, external); ok {
		letters = append(letters, letter)
	}
	return letters
}

// offersOf offers each of tools by its definition.
func offersOf(tools []models.Tool) []postoffice.Offer {
	out := make([]postoffice.Offer, len(tools))
	for i, tool := range tools {
		spec := tool.Spec()
		out[i] = postoffice.Offer{Name: spec.ID, Line: core.ToolDefinition(spec)}
	}
	return out
}

// externalOfferBytes is about how much of a conversation the definitions of MCP
// tools take. A server whose definitions do not fit is told of by
// its name and the count of its tools, and the model finds them with pick.
const externalOfferBytes = 8192 * contract.BytesPerToken

// externalOffers are the offers of the tools of servers. A server keeps the form
// it was told of in, so one that comes later rewrites none that is there, and
// has the room that those leave.
func externalOffers(servers []ToolServer, told map[string]string) []postoffice.Offer {
	var out []postoffice.Offer
	defined := make([][]postoffice.Offer, len(servers))
	room := externalOfferBytes
	for i, server := range servers {
		defined[i] = offersOf(server.Tools)
		if toldByDefinition(told, server.Name) {
			room -= sizeOf(defined[i])
		}
	}
	for i, server := range servers {
		_, grouped := told[server.Name+postoffice.GroupMark]
		switch size := sizeOf(defined[i]); {
		case len(server.Tools) == 0:
		case toldByDefinition(told, server.Name):
			out = append(out, defined[i]...)
		case grouped || size > room:
			out = append(out, groupOffer(server))
		default:
			room -= size
			out = append(out, defined[i]...)
		}
	}
	return out
}

func sizeOf(offers []postoffice.Offer) int {
	size := 0
	for _, offer := range offers {
		size += len(offer.Line)
	}
	return size
}

func toldByDefinition(told map[string]string, server string) bool {
	if _, grouped := told[server+postoffice.GroupMark]; grouped {
		return false
	}
	for name := range told {
		if of, _, ok := contract.MCPToolOf(name); ok && of == server {
			return true
		}
	}
	return false
}

func groupOffer(server ToolServer) postoffice.Offer {
	line := fmt.Sprintf("has %d tools: pick %q lists them, and pick with words of what you need finds one.", len(server.Tools), server.Name)
	if about, _, _ := strings.Cut(strings.TrimSpace(server.Description), "\n"); about != "" {
		line += " " + about
	}
	return postoffice.GroupOffer(server.Name, line)
}
