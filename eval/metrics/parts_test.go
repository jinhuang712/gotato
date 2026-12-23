package metrics

import (
	"testing"

	"github.com/jinhuang712/gotato/eval/trace"
	"github.com/jinhuang712/gotato/models"
)

// partsOf is a request whose parts estimate 100 tokens: 20 fixed, 30 in a
// Segment and 50 closable, 40 of them the results of bash.
func partsOf(input uint64) trace.Request {
	return trace.Request{Usage: &models.Usage{InputTokens: input}, Parts: []trace.Part{
		{Group: trace.GroupFixed, Kind: "instruction", Tokens: 20},
		{Group: trace.GroupMergeable, Kind: "segment", Name: "1", Tokens: 30},
		{Group: trace.GroupClosable, Kind: "user", Tokens: 10},
		{Group: trace.GroupClosable, Kind: "tool_result", Name: "bash", Tokens: 40},
	}}
}

// A group's tokens are its share of the parts, of the provider's count of the
// same request; a request with no parts has none.
func TestGroupTokensScaleThePartsToTheProvidersCount(t *testing.T) {
	requests := []trace.Request{partsOf(180), {Usage: &models.Usage{InputTokens: 90}}}
	got := GroupTokens(requests, trace.GroupClosable)
	if got[0] == nil || *got[0] != 90 || got[1] != nil {
		t.Fatalf("closable = %v", got)
	}
	if fixed := GroupTokens(requests, trace.GroupFixed); *fixed[0] != 36 {
		t.Fatalf("fixed = %v, want 36", *fixed[0])
	}
}

// The largest closable part of the last request that tells its parts names
// its kind and Tool, with its share.
func TestLargestPartNamesTheClosablePartThatHoldsTheMost(t *testing.T) {
	name, share := LargestPart([]trace.Request{partsOf(100), {Usage: &models.Usage{InputTokens: 120}}})
	if name != "tool_result bash" || share == nil || *share != 0.4 {
		t.Fatalf("largest = %q %v", name, share)
	}
	if name, share := LargestPart([]trace.Request{{Usage: &models.Usage{InputTokens: 1}}}); name != "" || share != nil {
		t.Fatalf("with no parts: %q %v", name, share)
	}
}
