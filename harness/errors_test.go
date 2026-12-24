package harness

import (
	"testing"

	"github.com/jinhuang712/gotato/internal/testkit"
)

// The Message of an error with a code is read by a person or a model, so it
// names no package. The errors of package client are read by the developer of a
// Client, and what the Daemon prints is its log.
func TestTheTextOfACodedErrorNamesNoPackage(t *testing.T) {
	t.Parallel()
	testkit.RequireReadableTexts(t, []string{"."}, "client/errors.go", "daemon/daemon.go")
}
