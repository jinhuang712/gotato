package text

// BytesPerToken is the size of a token in the bytes/4 heuristic, which sizes
// what no provider counted.
const BytesPerToken = 4

// TokensOf is the bytes/4 heuristic over n bytes, rounded up.
func TokensOf(n int) int {
	return (n + BytesPerToken - 1) / BytesPerToken
}
