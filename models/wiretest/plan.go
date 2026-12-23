package wiretest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
)

// bytesPerToken is the fake's estimate of the size of a token.
const bytesPerToken = 4

// plan is the reply the model gives.
type plan struct {
	text      string
	call      *toolCall
	reasoning string
	input     int
	cached    int
	output    int
	id        string
}

type toolCall struct {
	name string
	args string
}

// answer is the model's reply to a request of so many tokens.
func (x *exchange) answer(tokens int) plan {
	reply := plan{input: tokens, cached: min(x.quirks.cached, tokens), id: digest(string(x.record.Body), idBytes)}
	result, answered := x.parsed.lastResult()
	switch {
	case answered:
		reply.text = "tool said: " + result
	case x.prompt == "use-tool" && len(x.parsed.tools) > 0:
		tool := x.parsed.tools[0]
		reply.call = &toolCall{name: tool.name, args: argsFor(tool)}
	default:
		reply.text = "fake: " + x.prompt
	}
	if x.quirks.has(quirkReasoning) {
		reply.reasoning = "thinking about: " + x.prompt
	}
	reply.output = len(reply.text)/bytesPerToken + len(reply.reasoning)/bytesPerToken + 1
	if reply.call != nil {
		reply.output += len(reply.call.args)/bytesPerToken + 1
	}
	return reply
}

// lastResult is the last Tool Result after what the user last wrote.
func (p *parsed) lastResult() (text string, ok bool) {
	for _, step := range p.events[p.lastUser()+1:] {
		if step.toolResult {
			text, ok = step.text, true
		}
	}
	return text, ok
}

// argsFor returns arguments for a call of t: its first string property, by
// name, set to a fixed value, or an empty object when it has none.
func argsFor(t toolDef) string {
	names := stringProperties(t.schema)
	if len(names) == 0 {
		return "{}"
	}
	b, _ := json.Marshal(map[string]string{slices.Min(names): "from-tool"})
	return string(b)
}

// stringProperties lists the names of the properties of a schema whose type is
// string.
func stringProperties(schema map[string]any) []string {
	props, _ := schema["properties"].(map[string]any)
	var names []string
	for name, v := range props {
		if m, ok := v.(map[string]any); ok && m["type"] == "string" {
			names = append(names, name)
		}
	}
	return names
}

// chunks splits s into pieces of about size bytes, at least two when s has
// two or more bytes, so a stream can be cut between them.
func chunks(s string, size int) []string {
	if s == "" {
		return nil
	}
	size = max(1, min(size, (len(s)+1)/2))
	var out []string
	for len(s) > size {
		cut := size
		for cut < len(s) && s[cut]&0xC0 == 0x80 { // keep a UTF-8 rune whole
			cut++
		}
		out = append(out, s[:cut])
		s = s[cut:]
	}
	return append(out, s)
}

// The bytes of a hash that name a reply, and those that sign an artifact.
const (
	idBytes        = 8
	signatureBytes = 12
)

// digest is the first n bytes of the hash of s, in hex.
func digest(s string, n int) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:n])
}
