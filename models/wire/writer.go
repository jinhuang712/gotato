package wire

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"slices"

	"github.com/jinhuang712/gotato/models"
)

// writer is the word for who signed an artifact: a model at its endpoint. A
// signature is of use to its writer alone, and any other provider of the same
// wire refuses it, with every later request of the conversation. So a Client
// puts each artifact a reply brings into an envelope with its own word, and
// takes back what came in an envelope of its own before the wire writes the
// request. The bytes inside are the provider's, one for one.
//
// [LIMITATION] the word knows no account, so a person who changes the account at one endpoint and model has the other's artifacts sent; to name it would keep a trace of the key.
type writer string

// writerBytes is how much of the hash a writer is.
const writerBytes = 6

// writerOf is the writer that a model reached over conn is.
//
// [SECURITY] a hash, because an endpoint may hold a key, and a Record keeps the word.
func writerOf(model models.ModelConfig, conn Connection) writer {
	sum := sha256.Sum256([]byte(model.Name + "\n" + conn.Endpoint))
	return writer(hex.EncodeToString(sum[:writerBytes]))
}

// An envelope is envelopeMark, the writer, envelopeEnd and the artifact. No
// provider's artifact begins as one: those are JSON objects and item IDs.
const (
	envelopeMark = "gotato-writer:"
	envelopeEnd  = ";"
)

// sealed is artifact in the envelope of w, and nothing for no artifact.
func (w writer) sealed(artifact []byte) []byte {
	if len(artifact) == 0 {
		return nil
	}
	return slices.Concat([]byte(envelopeMark), []byte(w), []byte(envelopeEnd), artifact)
}

// opened is the artifact that signature holds, and nothing when it is another
// writer's.
//
// [CONTRACT] an older Record holds artifacts with no envelope; each is given as it is, and the wire tells it by its shape.
func (w writer) opened(signature []byte) []byte {
	rest, enveloped := bytes.CutPrefix(signature, []byte(envelopeMark))
	if !enveloped {
		return signature
	}
	by, artifact, _ := bytes.Cut(rest, []byte(envelopeEnd))
	if string(by) != string(w) {
		return nil
	}
	return artifact
}

// seal puts the artifacts that events bring into envelopes of w.
func (w writer) seal(events []models.ModelEvent) {
	for i := range events {
		events[i].ReasoningArtifact = w.sealed(events[i].ReasoningArtifact)
		if call := events[i].ToolCall; call != nil && len(call.Signature) > 0 {
			signed := *call
			signed.Signature = w.sealed(call.Signature)
			events[i].ToolCall = &signed
		}
	}
}

// open is messages with the artifacts of w as its provider wrote them, and
// without those of any other writer. What is left of such a Part is its text. A
// call loses its item ID with the reasoning it came with, since one reply has
// one writer.
func (w writer) open(messages []models.Message) []models.Message {
	out := slices.Clone(messages)
	for i := range out {
		if out[i].Role != models.RoleAssistant {
			continue
		}
		out[i].Parts = slices.Clone(out[i].Parts)
		for j := range out[i].Parts {
			out[i].Parts[j].Signature = w.opened(out[i].Parts[j].Signature)
		}
		out[i].ToolCalls = slices.Clone(out[i].ToolCalls)
		for j := range out[i].ToolCalls {
			out[i].ToolCalls[j].Signature = w.opened(out[i].ToolCalls[j].Signature)
		}
	}
	return out
}
