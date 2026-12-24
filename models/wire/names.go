package wire

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/jinhuang712/gotato/models"
)

// maxNameBytes is the longest plain name. A plain name is what every provider
// takes for a function, and most for the ID of a call: ^[a-zA-Z0-9_-]{1,64}$.
const maxNameBytes = 64

// The lengths, in hex characters, of the hash that ends a truncated name and
// of the one that ends a collision fallback.
const (
	truncatedHashChars = 8
	fallbackHashChars  = 16
)

// plainName returns the plain name of an ID, of a Tool or of a call: the ID
// itself when it is plain, and otherwise the ID with each other character
// replaced by '_' (demo.echo becomes demo_echo).
//
// Names stay readable on purpose: a Model copies the name it was shown into
// its tool call, and models reproduce readable names far more reliably than
// opaque encodings. A name longer than the limit is truncated and suffixed
// with a short hash of the full ID.
func plainName(id string) string {
	name := cleanName(id)
	if name == "" {
		return hashedName(id)
	}
	if len(name) > maxNameBytes {
		return withHash(name, id, truncatedHashChars)
	}
	return name
}

// hashedName is the collision fallback: a readable prefix plus a hash
// of the full ID, unique per ID.
func hashedName(id string) string {
	return withHash(cmp.Or(cleanName(id), "id"), id, fallbackHashChars)
}

// withHash is name, cut to leave room, with chars hex characters of the hash
// of id after it.
func withHash(name, id string, chars int) string {
	sum := sha256.Sum256([]byte(id))
	hash := "_" + hex.EncodeToString(sum[:])[:chars]
	return name[:min(len(name), maxNameBytes-len(hash))] + hash
}

// isPlainName reports whether s is a plain name.
func isPlainName(s string) bool {
	return s != "" && len(s) <= maxNameBytes && cleanName(s) == s
}

func cleanName(id string) string {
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

// wireNames are the names the IDs of a request have on the wire, both ways:
// those of its Tools, or those of its calls. They are settled once for a
// request, so no later step can fail to name one.
type wireNames struct {
	// sent is the name of an ID, and ids the ID of a name.
	sent, ids map[string]string
}

// of is the name an ID of the request is sent by.
func (n wireNames) of(id string) string { return n.sent[id] }

// toolID is the ID of the Tool the model called by name, or name itself when
// the request sent no such Tool.
func (n wireNames) toolID(name string) string {
	if id, ok := n.ids[name]; ok {
		return id
	}
	return name
}

// newWireNames names each of ids, which may repeat. One that takes reports is
// sent as it is. Those claim their own names first, so when two IDs come out as
// one name (a.b and a_b), the rewritten one takes the hash and a_b goes out
// unchanged, whatever order the IDs come in.
func newWireNames(ids []string, takes func(string) bool) (wireNames, error) {
	names := wireNames{sent: make(map[string]string, len(ids)), ids: make(map[string]string, len(ids))}
	for _, id := range ids {
		if takes(id) {
			names.sent[id], names.ids[id] = id, id
		}
	}
	for _, id := range ids {
		if err := names.assign(id); err != nil {
			return wireNames{}, err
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

// assign settles the name of id, unless it has one. When its plain name belongs
// to another ID, id falls back to a hashed name, so every ID of a request keeps
// a name of its own.
func (n wireNames) assign(id string) error {
	if _, named := n.sent[id]; named {
		return nil
	}
	name := plainName(id)
	if _, taken := n.ids[name]; taken {
		name = hashedName(id)
	}
	if other, taken := n.ids[name]; taken {
		return refused("two IDs have one name after encoding: %q and %q", other, id)
	}
	n.sent[id], n.ids[name] = name, id
	return nil
}
