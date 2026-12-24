package core_test

import (
	"testing"

	"github.com/jinhuang712/gotato/internal/testkit"
)

// A reviewer deletes a guard that does not say what it protects.
func TestEveryGuardSaysWhatItProtects(t *testing.T) {
	t.Parallel()
	testkit.RequireTaggedGuards(t, "../models", ".", "../runtime", "../adapters", "../internal", "../bench", "../eval")
}
