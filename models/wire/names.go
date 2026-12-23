package wire

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/jinhuang712/gotato/models"
)

// maxFunctionName is the provider limit on function names
// (^[a-zA-Z0-9_-]{1,64}$ for OpenAI-compatible APIs).
const maxFunctionName = 64

// The lengths, in hex characters, of the hash that ends a truncated name and
// of the one that ends a collision fallback.
const (
	truncatedHashChars = 8
	fallbackHashChars  = 16
)

// providerFunctionName returns the provider-facing name for a Tool ID. It is
// the ID itself when the ID is already provider-safe, and otherwise the ID
// with each unsafe character replaced by '_' (demo.echo becomes demo_echo).
//
// Names stay readable on purpose: a Model copies the name it was shown into
// its tool call, and models reproduce readable names far more reliably than
// opaque encodings. A name longer than the limit is truncated and suffixed
// with a short hash of the full ID.
func providerFunctionName(id string) string {
	name := sanitizeFunctionName(id)
	if name == "" {
		return hashedFunctionName(id)
	}
	if len(name) > maxFunctionName {
		return withHash(name, id, truncatedHashChars)
	}
	return name
}

// hashedFunctionName is the collision fallback: a readable prefix plus a hash
// of the full ID, unique per ID.
func hashedFunctionName(id string) string {
	return withHash(cmp.Or(sanitizeFunctionName(id), "tool"), id, fallbackHashChars)
}

// withHash is name, cut to leave room, with chars hex characters of the hash
// of id after it.
func withHash(name, id string, chars int) string {
	sum := sha256.Sum256([]byte(id))
	hash := "_" + hex.EncodeToString(sum[:])[:chars]
	return name[:min(len(name), maxFunctionName-len(hash))] + hash
}

// plainFunctionName reports whether s matches ^[a-zA-Z0-9_-]{1,64}$, the
// function names that chat completions, responses, and messages APIs accept.
func plainFunctionName(s string) bool {
	return s != "" && len(s) <= maxFunctionName && sanitizeFunctionName(s) == s
}

func sanitizeFunctionName(id string) string {
	var b strings.Builder
	for i := range len(id) {
		c := id[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '_', c == '-':
			b.WriteByte(c)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

// toolNames are the names a request's Tools have on the wire, both ways. They
// are settled once for a request, so no later step can fail to name a Tool.
type toolNames struct {
	// sent is the provider name of a Tool ID, and ids the Tool ID of a
	// provider name.
	sent, ids map[string]string
}

// of is the name a Tool of the request is sent by.
func (n toolNames) of(id string) string { return n.sent[id] }

// toolID is the ID of the Tool the model called by name, or name itself when
// the request sent no such Tool.
func (n toolNames) toolID(name string) string {
	if id, ok := n.ids[name]; ok {
		return id
	}
	return name
}

// newToolNames names every Tool ID a request uses, its Tools and the Tool
// Calls in its history. IDs that providers accept claim their own names first,
// so when two IDs sanitize to the same name (a.b and a_b), the rewritten one
// takes the hash and a_b goes out unchanged, whatever order the IDs come in.
func newToolNames(request models.ModelRequest) (toolNames, error) {
	ids := toolIDs(request)
	names := toolNames{sent: make(map[string]string, len(ids)), ids: make(map[string]string, len(ids))}
	for _, id := range ids {
		if plainFunctionName(id) {
			names.sent[id], names.ids[id] = id, id
		}
	}
	for _, id := range ids {
		if err := names.assign(id); err != nil {
			return toolNames{}, err
		}
	}
	return names, nil
}

// toolIDs is every Tool ID of a request, with repeats: those of its Tools, and
// those of the calls in its history, as the model wrote them.
func toolIDs(request models.ModelRequest) []string {
	ids := make([]string, 0, len(request.Tools))
	for _, spec := range request.Tools {
		ids = append(ids, spec.ID)
	}
	for _, message := range request.Messages {
		for _, call := range message.ToolCalls {
			id, _ := call.Written()
			ids = append(ids, id)
		}
	}
	return ids
}

// assign settles the name of id, unless it has one. When the name id sanitizes
// to belongs to another ID, id falls back to a hashed name, so every Tool in a
// request keeps a distinct name.
func (n toolNames) assign(id string) error {
	if _, named := n.sent[id]; named {
		return nil
	}
	name := providerFunctionName(id)
	if _, taken := n.ids[name]; taken {
		name = hashedFunctionName(id)
	}
	if other, taken := n.ids[name]; taken {
		return fmt.Errorf("model: Tool IDs collide after encoding: %q and %q", other, id)
	}
	n.sent[id], n.ids[name] = name, id
	return nil
}
