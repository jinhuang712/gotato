package contract

// BytesPerToken is the size of a token in an estimate, which is the one that
// core sizes the parts of a request by.
const BytesPerToken = 4

// EstimateTokens is about how many tokens n bytes of text are, where nothing
// counted them.
func EstimateTokens(n int) int {
	// [CONTRACT] it rounds up as core does, so that the size of a Segment stays the same when a request first says it.
	return (n + BytesPerToken - 1) / BytesPerToken
}
