package sandbox

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// The limits a description names are the ones the code holds to.
func TestTheDescriptionsNameTheLimits(t *testing.T) {
	t.Parallel()
	const kib = 1024
	// thousands is n with a comma, as a description writes it.
	thousands := func(n int) string { return fmt.Sprintf("%d,%03d", n/1000, n%1000) }
	for text, limits := range map[string][]string{
		readDescription: {thousands(maxResultLines) + " lines", fmt.Sprintf("%d KiB", maxReadBytes/kib)},
		bashDescription: {
			thousands(maxResultLines) + " lines", fmt.Sprintf("over %d KiB", maxOutputBytes/kib),
			fmt.Sprintf("%d seconds by default", defaultTimeout/time.Second), "at most " + thousands(int(maxTimeout/time.Second)),
		},
	} {
		for _, limit := range limits {
			if !strings.Contains(text, limit) {
				t.Errorf("%q does not name %q", text, limit)
			}
		}
	}
}
