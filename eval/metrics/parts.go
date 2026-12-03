package metrics

import (
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/eval/trace"
)

// GroupTokens is, per request, the prompt tokens of the request's parts of
// group: the agent's estimate of them, scaled so that all the parts add up to
// the request's input tokens, which the provider counted. Each tokenizer packs
// bytes at its own rate, so the parts tell how a request divides and the
// provider's count tells its size. A request that tells no parts, or reports
// no input, has none.
func GroupTokens(requests []trace.Request, group string) []*float64 {
	out := make([]*float64, len(requests))
	for i, r := range requests {
		total, in := 0, 0
		for _, part := range r.Parts {
			total += part.Tokens
			if part.Group == group {
				in += part.Tokens
			}
		}
		if total == 0 || r.InputTokens == nil {
			continue
		}
		v := float64(in) * float64(*r.InputTokens) / float64(total)
		out[i] = &v
	}
	return out
}

// LargestPart is the closable part that holds the most of the last request
// that tells its parts, named by its kind and name, and its share of that
// request. It is absent when no request tells its parts.
func LargestPart(requests []trace.Request) (string, *float64) {
	for _, request := range slices.Backward(requests) {
		if len(request.Parts) > 0 {
			return largestClosable(request.Parts)
		}
	}
	return "", nil
}

// largestClosable is the closable part of parts that holds the most, and its
// share of them, or none when no part is closable.
func largestClosable(parts []trace.Part) (string, *float64) {
	total, largest := 0, -1
	for j, part := range parts {
		total += part.Tokens
		if part.Group == trace.GroupClosable && (largest < 0 || part.Tokens > parts[largest].Tokens) {
			largest = j
		}
	}
	if largest < 0 || total == 0 {
		return "", nil
	}
	share := float64(parts[largest].Tokens) / float64(total)
	return strings.TrimSpace(parts[largest].Kind + " " + parts[largest].Name), &share
}
