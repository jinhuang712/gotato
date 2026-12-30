package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"hash"
	"hash/maphash"
	"slices"

	"github.com/jinhuang712/gotato/models"
)

// prefixHashLength is how many hex digits of the digest a prefix hash has.
const prefixHashLength = 16

// prefixHash hashes system + tools + messages[:len-1].
func prefixHash(request models.ModelRequest) string {
	var fresh prefixDigest
	return fresh.of(request)
}

// prefixDigest makes the prefix hashes of the requests of one Run. A request
// mostly holds the one before it and a few Messages more, so the digest goes on
// where that one ended: to encode a long history with its pictures again would
// cost more at every Turn than all else Gotato does for it. The zero value has
// read nothing yet.
type prefixDigest struct {
	// sum has read the head and the Messages that taken lists.
	sum  hash.Cloner
	head uint64
	// taken are the fingerprints of the Messages and not the Messages, whose
	// pictures would stay in memory between two Turns.
	taken []uint64
	seed  maphash.Seed
}

// of is the prefix hash of request, the same whatever the digest read before.
func (d *prefixDigest) of(request models.ModelRequest) string {
	prefix := request.Messages[:max(len(request.Messages)-1, 0)]
	d.keep(request, prefix)
	for _, message := range prefix[len(d.taken):] {
		separator := ","
		if len(d.taken) == 0 {
			separator = "["
		}
		d.write([]byte(separator))
		d.encode(message)
		d.taken = append(d.taken, fingerprint(d.seed, message))
	}
	whole, err := d.sum.Clone()
	if err != nil {
		return ""
	}
	if len(prefix) > 0 {
		// A hash never fails to be written to.
		_, _ = whole.Write([]byte("]"))
	}
	return hex.EncodeToString(whole.Sum(nil))[:prefixHashLength]
}

// keep goes on from what the digest read when request opens with all of it, and
// starts with the head of request when it does not.
func (d *prefixDigest) keep(request models.ModelRequest, prefix []models.Message) {
	if d.sum == nil {
		d.seed = maphash.MakeSeed()
	}
	tools, _ := json.Marshal(request.Tools)
	head := maphash.Comparable(d.seed, [2]string{request.SystemInstructions, string(tools)})
	if d.sum != nil && head == d.head && len(prefix) >= len(d.taken) &&
		slices.EqualFunc(d.taken, prefix[:len(d.taken)], func(taken uint64, m models.Message) bool { return taken == fingerprint(d.seed, m) }) {
		return
	}
	d.head, d.taken = head, d.taken[:0]
	d.sum, _ = sha256.New().(hash.Cloner) // as every hash of the standard library is
	d.write([]byte(request.SystemInstructions))
	d.write([]byte{0})
	d.write(tools)
	d.write([]byte{0})
}

// write adds data, which a hash never fails to take.
func (d *prefixDigest) write(data []byte) { _, _ = d.sum.Write(data) }

// encode adds message as an element of a JSON array.
func (d *prefixDigest) encode(message models.Message) {
	encoded, err := json.Marshal(message)
	if err != nil {
		return
	}
	d.write(encoded)
}

// fingerprint tells a Message of a request from any other: it covers what
// ForModel leaves of one.
func fingerprint(seed maphash.Seed, message models.Message) uint64 {
	var h maphash.Hash
	h.SetSeed(seed)
	// Each list says its length, so the end of one is never the start of the next.
	maphash.WriteComparable(&h, message.Role)
	maphash.WriteComparable(&h, len(message.Parts))
	for _, part := range message.Parts {
		maphash.WriteComparable(&h, [4]string{string(part.Kind), part.Text, part.MIMEType, string(part.Phase)})
		maphash.WriteComparable(&h, [3]int{part.AfterCalls, len(part.Data), len(part.Signature)})
		_, _ = h.Write(part.Data)
		_, _ = h.Write(part.Signature)
	}
	maphash.WriteComparable(&h, len(message.ToolCalls))
	for _, call := range message.ToolCalls {
		maphash.WriteComparable(&h, [2]string{string(call.ID), call.ToolID})
		maphash.WriteComparable(&h, call.Envelope)
		maphash.WriteComparable(&h, [2]int{len(call.Arguments), len(call.Signature)})
		_, _ = h.Write(call.Arguments)
		_, _ = h.Write(call.Signature)
	}
	if result := message.ToolResult; result != nil {
		maphash.WriteComparable(&h, [3]string{string(result.CallID), string(result.Status), result.SafeError})
	}
	return h.Sum64()
}
