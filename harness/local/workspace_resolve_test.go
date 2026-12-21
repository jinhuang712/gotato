package local

import (
	"path/filepath"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

func TestLocalWorkspaceResolution(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	got, err := localWorkspace(dir + "/./")
	if err != nil || got != filepath.Clean(dir) {
		t.Fatalf("localWorkspace(%q) = %q, %v, want %q", dir+"/./", got, err, filepath.Clean(dir))
	}
	gotEmpty, err := localWorkspace("")
	if err != nil || gotEmpty != "" {
		t.Fatalf("localWorkspace(\"\") = %q, %v, want empty unbound workspace", gotEmpty, err)
	}
	missing := filepath.Join(dir, "missing")
	if _, err := localWorkspace(missing); !models.IsCode(err, models.CodeInvalidArgument) {
		t.Fatalf("localWorkspace(missing) err = %v, want CodeInvalidArgument", err)
	}
}
