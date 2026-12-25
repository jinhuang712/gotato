package postoffice

import (
	"maps"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/models"
)

// The words of a tools_offered notice.
const (
	// internalToolsText opens the first notice of Gotato's own tools. The example
	// stays: without one, a model leaves the web tools unused in some Runs.
	internalToolsText = "These tools are yours beside the ones in your list. Run one with call, " +
		`for example call {"name": "web_search", "parameters": {"query": "..."}}. Do not do with bash what one of them does.`
	externalToolsText = "These tools come from MCP servers. Run one with call, by its name and with the arguments its definition asks for."
	changedToolsText  = "The tools you run with call changed during this conversation. These are new or have a new definition:"
	goneToolsText     = "Tools you can run with call no longer: "
)

// Offer is one thing a model reaches with call, as a notice tells of it: a tool
// by its definition, or a group of tools too large to define.
type Offer struct {
	// Name is the tool's name, or the group's followed by ".*".
	Name string
	// Line is what the model reads of it, on one line.
	Line string
}

// GroupOffer is the Offer of a group whose tools the model looks up with pick.
// about goes on from the name.
func GroupOffer(name, about string) Offer {
	return Offer{Name: name + GroupMark, Line: "- " + name + " " + about}
}

// GroupMark ends the Name of a group.
const GroupMark = ".*"

// OfferScope is which offers a letter speaks of. Each has its own letter,
// because Gotato's own tools are known before the servers are asked.
type OfferScope int

const (
	// InternalOffers are Gotato's own tools, whose names hold no dot.
	InternalOffers OfferScope = iota
	// ExternalOffers are the tools of MCP servers, named server.tool.
	ExternalOffers
)

func (s OfferScope) holds(name string) bool {
	return strings.Contains(name, ".") == (s == ExternalOffers)
}

// ToolsOffered builds the letter that brings a model from the offers of scope it
// was told of to those of now. It reports false when nothing differs.
func ToolsOffered(sessionID string, scope OfferScope, told map[string]string, now []Offer) (Letter, bool) {
	var fresh, lines []wording.Text
	gone := map[string]bool{}
	for name := range told {
		if scope.holds(name) {
			gone[name] = true
		}
	}
	known := len(gone) > 0
	for _, offer := range now {
		delete(gone, offer.Name)
		if told[offer.Name] != offer.Line {
			fresh = append(fresh, wording.Tell(wording.Fact{Tool: &wording.Tool{Name: offer.Name}}, offer.Line))
		}
	}
	if len(fresh) == 0 && len(gone) == 0 {
		return Letter{}, false
	}
	if len(fresh) > 0 {
		lines = append(lines, wording.Plain(openingOf(scope, known)))
		lines = append(lines, fresh...)
	}
	if len(gone) > 0 {
		lines = append(lines, goneLine(slices.Sorted(maps.Keys(gone))))
	}
	return Letter{SessionID: sessionID, Kind: LetterToolsOffered, Text: wording.Join("\n", lines...)}, true
}

func goneLine(names []string) wording.Text {
	told := make([]wording.Text, len(names))
	for i, name := range names {
		told[i] = wording.Tell(wording.Fact{Tool: &wording.Tool{Name: name, Gone: true}}, name)
	}
	return wording.Join("", wording.Plain(goneToolsText), wording.Join(", ", told...))
}

func openingOf(scope OfferScope, known bool) string {
	switch {
	case known:
		return changedToolsText
	case scope == ExternalOffers:
		return externalToolsText
	}
	return internalToolsText
}

// ToldOffers reads which offers a model was told of last, by name, from the
// messages of its Context. The conversation is the one record of it, so a
// compaction, a fork and a way back need no other.
func ToldOffers(messages []models.Message) map[string]string {
	told := map[string]string{}
	for _, message := range messages {
		for fact, line := range wording.Facts(message) {
			switch tool := fact.Tool; {
			case tool == nil:
			case tool.Gone:
				delete(told, tool.Name)
			default:
				told[tool.Name] = line
			}
		}
	}
	return told
}

// OfferSizes is how many bytes the lines that tell of each offer take of a
// Context, by the offer's name, those of offers that went since too: the lines
// stay where they are. pending are the notices that wait for the next request.
func OfferSizes(messages []models.Message, pending []core.PendingNotice) map[string]int {
	sizes := map[string]int{}
	add := func(message models.Message) {
		for fact, line := range wording.Facts(message) {
			if fact.Tool != nil && !fact.Tool.Gone {
				sizes[fact.Tool.Name] += len(line)
			}
		}
	}
	for _, message := range messages {
		add(message)
	}
	for _, notice := range pending {
		add(notice.Message)
	}
	return sizes
}
