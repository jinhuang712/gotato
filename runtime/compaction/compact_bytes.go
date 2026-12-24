package compaction

import (
	"encoding/base64"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// A compaction counts tokens and a transcript is bounded in bytes
// (core.Limits.MaxTranscriptBytes), and an image is where the two part: 4 MB
// for a few thousand tokens. The bound ends a Run, so the frame keeps a Context
// from it whatever the Trigger and the Cutter say.
const (
	// dueBytesDivisor makes a compaction due past half of the bound. What a
	// Turn adds, several results of up to 4 MB each, fits in the rest, and a
	// provider's own bound on a request is 20 to 32 MB.
	dueBytesDivisor = 2
	// tailBytesDivisor holds the kept tail to a quarter of the bound when the
	// bytes made the compaction due, or the provider refused the request, so
	// that it frees half of them at least. Any other compaction starts under
	// half of the bound, and its tail is the Cutter's.
	tailBytesDivisor = 4
)

// boundedBy is c for a Session whose transcript is held to limit bytes; 0 is
// the default.
func boundedBy(c Compactor, limit uint64) Compactor {
	c.transcriptBytes = limit
	return c
}

// byteBound is the most bytes the Session's transcript may hold.
// [LIMITATION] a Session built without a host.Runner does not say which bound its own Limits set, so a compaction then goes by the default.
func (c Compactor) byteBound() uint64 {
	if c.transcriptBytes == 0 {
		return core.DefaultLimits().MaxTranscriptBytes
	}
	return c.transcriptBytes
}

// pastBytes reports whether the Context r holds so much of the bound that a
// compaction is due.
func (c Compactor) pastBytes(r reading) bool {
	return bytesWithin(r.messages(), c.byteBound()/dueBytesDivisor) > 0
}

// tailWithinBytes is the lowest index of stretch from which its Messages fit in
// the bytes of a kept tail.
func (c Compactor) tailWithinBytes(stretch []models.Message) int {
	return bytesWithin(stretch, c.byteBound()/tailBytesDivisor)
}

// bytesWithin is the lowest index from which messages fit in most bytes: 0 when
// all do, and their count when not even the last does.
func bytesWithin(messages []models.Message, most uint64) int {
	total, start := uint64(0), len(messages)
	for start > 0 {
		total += transcriptBytes(messages[start-1])
		if total > most {
			break
		}
		start--
	}
	return start
}

// transcriptBytes is about what message takes in a transcript: its text, and
// its binary data in the base64 of JSON.
// [LIMITATION] the names of the fields and the escapes in a text are not counted: a text that fills the bound is past every window before.
func transcriptBytes(message models.Message) uint64 {
	n := partsTranscriptBytes(message.Parts)
	for _, call := range message.ToolCalls {
		n += encodedBytes(call.Arguments) + encodedBytes(call.Signature)
	}
	if result := message.ToolResult; result != nil {
		n += partsTranscriptBytes(result.Content) + uint64(len(result.SafeError))
	}
	return n
}

func partsTranscriptBytes(parts []models.ContentPart) uint64 {
	n := uint64(0)
	for _, part := range parts {
		n += uint64(len(part.Text)) + encodedBytes(part.Data) + encodedBytes(part.Signature)
	}
	return n
}

// encodedBytes is the size of data as JSON writes it.
func encodedBytes(data []byte) uint64 { return uint64(base64.StdEncoding.EncodedLen(len(data))) }
