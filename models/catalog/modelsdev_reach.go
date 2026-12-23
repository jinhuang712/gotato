package catalog

import (
	"cmp"
	"strings"
)

// The packages the source names a provider's protocol by.
const (
	npmAnthropic = "@ai-sdk/anthropic"
	npmOpenAI    = "@ai-sdk/openai"
	npmCompat    = "@ai-sdk/openai-compatible"
	npmGoogle    = "@ai-sdk/google"
)

// ownBases are the base URLs of the providers the source gives no URL for, by
// the wire each is spoken to in.
var ownBases = map[Wire]string{
	WireAnthropicMessages: "https://api.anthropic.com/v1",
	WireResponses:         "https://api.openai.com/v1",
	WireGemini:            "https://generativelanguage.googleapis.com/v1beta",
}

// The shapes a model of the source may name, which pick a wire of their own.
const (
	shapeResponses   = "responses"
	shapeCompletions = "completions"
)

// ownReach is the wire and endpoint a source model of p names of its own,
// from its package, base URL and shape, and false when no wire fits them.
func ownReach(p devProvider, m devModel) (Wire, string, bool) {
	own := m.Provider
	wire, known := providerWire(p.NPM), true
	if own.NPM != "" {
		wire, known = modelWire(own.NPM)
	}
	if !known {
		return "", "", false
	}
	return reach(wire, cmp.Or(own.API, p.API), own.Shape)
}

// providerWire is the wire of a provider's package: Anthropic's package is
// the Anthropic wire, OpenAI's the Responses wire, Google's the Gemini wire,
// and any other, with a base URL, Chat Completions.
func providerWire(npm string) Wire {
	switch npm {
	case npmAnthropic:
		return WireAnthropicMessages
	case npmOpenAI:
		return WireResponses
	case npmGoogle:
		return WireGemini
	default:
		return WireChatCompletions
	}
}

// modelWire is the wire of a model's own package, which names its protocol, and
// false for a package that none of the four wires speaks.
func modelWire(npm string) (Wire, bool) {
	if npm == npmAnthropic || npm == npmOpenAI || npm == npmCompat || npm == npmGoogle {
		return providerWire(npm), true
	}
	return "", false
}

// reach is the endpoint of a wire at a base URL, with a shape picking the
// wire. The providers the source gives no URL for have their own; a base
// URL that needs a variable filled in is not reached.
func reach(wire Wire, api, shape string) (Wire, string, bool) {
	base := cmp.Or(api, ownBases[wire])
	switch shape {
	case shapeResponses:
		wire = WireResponses
	case shapeCompletions:
		wire = WireChatCompletions
	}
	if base == "" || strings.Contains(base, "${") {
		return "", "", false
	}
	return wire, Endpoint(wire, base), true
}

// Endpoint is the URL of a wire at a base URL, as Provider.Endpoint holds it:
// complete, but for WireGemini, whose URL goes on with the model's name.
func Endpoint(wire Wire, base string) string {
	base = strings.TrimRight(base, "/")
	switch wire {
	case WireAnthropicMessages:
		return base + "/messages"
	case WireResponses:
		return base + "/responses"
	case WireGemini:
		return base + "/models"
	default:
		return base + "/chat/completions"
	}
}
