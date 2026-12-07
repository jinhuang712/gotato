package window

import (
	"testing"

	"github.com/jinhuang712/gotato/core"
)

// The reply of the sample arrives in pieces of streamPiece bytes. A node
// laid out anew is measured once for it, and streamSlack is the share over
// that which the starts of new blocks take. A row sized by its content is
// measured more than twice as often.
const (
	streamPiece = 12
	streamSlack = 1.5
)

// A piece of a reply that arrives is laid out at the list's width, and its
// text is not measured for how wide it would be on one line or broken at
// every word: a row of the stream takes its width from the list.
func TestAStreamingReplyIsNotSizedByItsText(t *testing.T) {
	r := newRig(t)
	rest := r.sampleUntil(lastToolResult)
	pieces := 0
	before := r.tt.Stats()
	for _, e := range rest {
		d, ok := e.(core.TextDelta)
		if !ok {
			if _, ended := e.(core.ReplyEnded); ended {
				break
			}
			r.feed(e)
			before = r.tt.Stats()
			continue
		}
		for len(d.Text) > 0 {
			n := min(len(d.Text), streamPiece)
			piece := d
			piece.Text, d.Text = d.Text[:n], d.Text[n:]
			r.feed(piece)
			pieces++
		}
	}
	after := r.tt.Stats()
	measured, arranged := after.Measured-before.Measured, after.Arranged-before.Arranged
	if pieces == 0 || arranged == 0 {
		t.Fatalf("the sample's reply came in %d pieces and laid out %d nodes", pieces, arranged)
	}
	if float64(measured) > streamSlack*float64(arranged) {
		t.Errorf("%d pieces of a reply measured %d nodes for their content and laid out %d: its row is sized by its text", pieces, measured, arranged)
	}
}
