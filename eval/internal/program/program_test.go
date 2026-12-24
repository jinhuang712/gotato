//go:build unix

package program

import (
	"bytes"
	"context"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/internal/testkit"
)

// A program ends with what it started, whether it ended by itself, was
// interrupted or ignored the interrupt, and also when what it started holds its
// output open. Each script prints the process it leaves.
func TestAProgramLeavesNothingRunning(t *testing.T) {
	const grace = 300 * time.Millisecond
	for name, c := range map[string]struct {
		script string
		limit  time.Duration
		failed bool
	}{
		"ends by itself":        {`sleep 30 >/dev/null 2>&1 & echo $!`, time.Minute, false},
		"is interrupted":        {`sleep 30 & echo $!; exec sleep 31`, 500 * time.Millisecond, true},
		"ignores the interrupt": {`trap '' INT; sleep 30 & echo $!; while :; do sleep 1; done`, 500 * time.Millisecond, true},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), c.limit)
			defer cancel()
			p := New(ctx, grace, "/bin/sh", "-c", c.script)
			var out bytes.Buffer
			p.Stdout = &out
			start := time.Now()
			err := p.Run()
			if (err != nil) != c.failed {
				t.Errorf("it ended with %v", err)
			}
			if took := time.Since(start); took > 10*time.Second {
				t.Errorf("it ended after %s", took)
			}
			left, err := strconv.Atoi(strings.TrimSpace(out.String()))
			if err != nil {
				t.Fatal(err)
			}
			testkit.Eventually(t, "the end of what the program started", func() bool { return syscall.Kill(left, 0) != nil })
		})
	}
}

// A program that cannot be started is an error, and has no group to end.
func TestAProgramThatIsMissing(t *testing.T) {
	if err := New(t.Context(), time.Second, "/nowhere/program").Run(); err == nil {
		t.Error("a missing program ran")
	}
}
