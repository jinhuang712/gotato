package catalog

import (
	"strings"
)

// The packages the source names a provider's protocol by.
const (
	npmAnthropic = "@ai-sdk/anthropic"
	npmOpenAI    = "@ai-sdk/openai"
	npmCompat    = "@ai-sdk/openai-compatible"
	npmGoogle    = "@ai-sdk/google"
)

// The base URLs of the providers the source gives no URL for.
const (
	anthropicBase = "https://api.anthropic.com/v1"
	openAIBase    = "https://api.openai.com/v1"
	googleBase    = "https://generativelanguage.googleapis.com/v1beta"
)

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
	return reach(wire, orValue(own.API, p.API), own.Shape)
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

// modelWire is the wire of a model's own package, and false for a package
// none of the four wires is: a model's own package names its protocol.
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
	base := api
	switch {
	case base != "":
	case wire == WireAnthropicMessages:
		base = anthropicBase
	case wire == WireResponses:
		base = openAIBase
	case wire == WireGemini:
		base = googleBase
	}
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

// Endpoint is the complete URL of a wire at a base URL.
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
