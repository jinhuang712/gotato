package workspaces

import (
	"os"
	"testing"

	"github.com/jinhuang712/gotato/harness/internal/folder"
)

// TestMain gives the tests temporary folders by their real path, which is the one
// a Session works in. On macOS they are under a link.
func TestMain(m *testing.M) {
	_ = os.Setenv("TMPDIR", folder.Real(os.TempDir()))
	os.Exit(m.Run())
}
