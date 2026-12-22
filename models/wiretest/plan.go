package wiretest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strconv"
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
	outcome   func(string)
	g         *Server
	q         *quirks
}

type toolCall struct {
	name string
	args string
}

func (g *Server) answer(p *parsed, text string, q *quirks, tokens int) *plan {
	pl := &plan{input: tokens, id: shortHash(p.body)}
	if v, ok := q.byName["cached"]; ok {
		pl.cached, _ = strconv.Atoi(v)
		pl.cached = min(pl.cached, tokens)
	}
	last := p.lastUser()
	result, hasResult := "", false
	for i := last + 1; i < len(p.events); i++ {
		if p.events[i].toolResult {
			result, hasResult = p.events[i].text, true
		}
	}
	switch {
	case hasResult:
		pl.text = "tool said: " + result
	case text == "use-tool" && len(p.tools) > 0:
		pl.call = &toolCall{name: p.tools[0].name, args: argsFor(p.tools[0])}
	default:
		pl.text = "fake: " + text
	}
	if q.has("reasoning") {
		pl.reasoning = "thinking about: " + text
	}
	pl.output = len(pl.text)/bytesPerToken + len(pl.reasoning)/bytesPerToken + 1
	if pl.call != nil {
		pl.output += len(pl.call.args)/bytesPerToken + 1
	}
	return pl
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

func shortHash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:16]
}
