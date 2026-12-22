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
	out := s.h.internalTools()
	if s.h.cfg.SessionTools != nil {
		out = append(out, s.h.cfg.SessionTools(id)...)
	}
	for _, server := range s.h.mcpServersOf(string(id)) {
		out = append(out, server.tools...)
	}
	return out, ctx.Err()
}

// internalTools are Gotato's own tools behind call, as they are turned on now.
func (h *Harness) internalTools() []models.Tool {
	out := slices.Clone(h.cfg.InternalTools)
	if h.rememberEnabled() {
		out = append(out, protocol.Remember(h.proposeRemember))
	}
	return out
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

// PrepareTurn implements core.TurnPreparer.
func (p offerPreparer) PrepareTurn(ctx context.Context, pending core.PendingTurn) (core.TurnPrepared, error) {
	holder, ok := pending.Transcript.(recordHolder)
	if !ok || holder == nil {
		return core.TurnPrepared{}, nil
	}
	id, rec := string(pending.SessionID), holder.Record()
	servers, asked, err := p.h.listPinnedMCP(ctx, id)
	if err != nil {
		return core.TurnPrepared{}, err
	}
	// The Loop read the tools of this Turn before the Run listed its servers, and
	// reads them again when a preparer reports a change.
	prepared := core.TurnPrepared{Changed: asked && len(servers) > 0}
	told := postoffice.ToldOffers(rec.Tail())
	letters := offerLetters(id, told, internalOffers(p.h.internalTools()), externalOffers(servers, told))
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

func internalOffers(tools []models.Tool) []postoffice.Offer {
	out := make([]postoffice.Offer, len(tools))
	for i, tool := range tools {
		spec := tool.Spec()
		out[i] = postoffice.Offer{Name: spec.ID, Line: core.ToolDefinition(spec)}
	}
	return out
}

// externalOfferBytes is about how much of a conversation the definitions of MCP
// tools take, 8K tokens. A server whose definitions do not fit is told of by
// its name and the count of its tools, and the model finds them with pick.
const externalOfferBytes = 32 << 10

// externalOffers are the offers of the tools of servers. A server keeps the form
// it was told of in, so one that comes later rewrites none that is there.
func externalOffers(servers []mcpServer, told map[string]string) []postoffice.Offer {
	var out []postoffice.Offer
	room := externalOfferBytes
	for _, server := range servers {
		if len(server.tools) == 0 {
			continue
		}
		defined, size := internalOffers(server.tools), 0
		for _, offer := range defined {
			size += len(offer.Line)
		}
		if _, grouped := told[server.name+postoffice.GroupMark]; grouped || size > room && !toldOfServer(told, server.name) {
			out = append(out, groupOffer(server))
			continue
		}
		room -= size
		out = append(out, defined...)
	}
	return out
}

func toldOfServer(told map[string]string, server string) bool {
	for name := range told {
		if of, _, ok := contract.MCPToolOf(name); ok && of == server {
			return true
		}
	}
	return false
}

func groupOffer(server mcpServer) postoffice.Offer {
	line := fmt.Sprintf("%s has %d tools: pick %q lists them, and pick with words of what you need finds one.", server.name, len(server.tools), server.name)
	if about, _, _ := strings.Cut(strings.TrimSpace(server.description), "\n"); about != "" {
		line += " " + about
	}
	return postoffice.GroupOffer(server.name, line)
}
