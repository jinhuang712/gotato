package postoffice

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// NoticeToolsOffered is the kind of the notice that tells a model which tools it
// runs with call, by their definitions. It is appended to the conversation, so a
// tool that comes, goes or changes leaves the request before it as it was.
const NoticeToolsOffered = contract.LetterToolsOffered

// The words of a tools_offered notice.
const (
	// internalToolsText opens the first notice of Gotato's own tools. The example is measured: without one, a model used the web tools in 16 of 24 trials, and in 24 of 24 with it.
	internalToolsText = `These tools are yours beside the ones in your list. Run one with call, for example call {"name": "web_search", "parameters": {"query": "..."}}. Do not do with bash what one of them does.`
	externalToolsText = "These tools come from MCP servers. Run one with call, by its name and with the arguments its definition asks for."
	changedToolsText  = "The tools you run with call changed during this conversation. These are new or have a new definition:"
	goneToolsText     = "Tools you can run with call no longer: "
	nameSeparator     = ", "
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
// line begins with the name.
func GroupOffer(name, line string) Offer { return Offer{Name: name + GroupMark, Line: "- " + line} }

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
	var fresh, lines []string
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
			fresh = append(fresh, offer.Line)
		}
	}
	if len(fresh) == 0 && len(gone) == 0 {
		return Letter{}, false
	}
	if len(fresh) > 0 {
		lines = append(lines, openingOf(scope, known))
		lines = append(lines, fresh...)
	}
	if len(gone) > 0 {
		lines = append(lines, goneToolsText+strings.Join(slices.Sorted(maps.Keys(gone)), nameSeparator))
	}
	return Letter{SessionID: sessionID, Kind: NoticeToolsOffered, Text: strings.Join(lines, "\n")}, true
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
		if tellsOfTools(message) {
			readOffers(told, models.TextOf(message))
		}
	}
	return told
}

// OfferSizes is how many bytes the lines that tell of each offer take of a
// Context, by the offer's name, those of offers that went since too: the lines
// stay where they are. pending are the notices that wait for the next request.
func OfferSizes(messages []models.Message, pending []core.PendingNotice) map[string]int {
	sizes := map[string]int{}
	add := func(text string) {
		for line := range strings.Lines(text) {
			if name := offerOf(strings.TrimRight(line, "\n")); name != "" {
				sizes[name] += len(line)
			}
		}
	}
	for _, message := range messages {
		if tellsOfTools(message) {
			add(models.TextOf(message))
		}
	}
	for _, notice := range pending {
		if notice.Kind == NoticeToolsOffered {
			add(notice.Text)
		}
	}
	return sizes
}

func tellsOfTools(message models.Message) bool {
	return message.Role == models.RoleNotice && message.Notice != nil && message.Notice.Kind == NoticeToolsOffered
}

func readOffers(told map[string]string, text string) {
	for line := range strings.Lines(text) {
		readOffer(told, strings.TrimRight(line, "\n"))
	}
}

// readOffer applies one line of a notice to told.
func readOffer(told map[string]string, line string) {
	if names, gone := strings.CutPrefix(line, goneToolsText); gone {
		// A name may hold the comma that stands between two, so the line is searched for names, not cut.
		maps.DeleteFunc(told, func(name, _ string) bool {
			return strings.Contains(nameSeparator+names+nameSeparator, nameSeparator+name+nameSeparator)
		})
		return
	}
	if name := offerOf(line); name != "" {
		told[name] = line
	}
}

// offerOf is the name of the offer a line of a notice tells of, and empty for
// any other line.
func offerOf(line string) string {
	if group, ok := strings.CutPrefix(line, "- "); ok {
		name, _, _ := strings.Cut(group, " ")
		return name + GroupMark
	}
	var definition struct {
		Name string `json:"name"`
	}
	if strings.HasPrefix(line, "{") && json.Unmarshal([]byte(line), &definition) == nil {
		return definition.Name
	}
	return ""
}
